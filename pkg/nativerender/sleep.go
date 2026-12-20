package nativerender

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
)

// SleepScene is what a theme shows while the panel is idle, in place of the
// idle layout: its normal widgets over another background loop (for example
// the character asleep), with every colour mapped through Tint. The loop
// plays like the active one, so the screen keeps its layout and can still
// move a little.
type SleepScene struct {
	// BackgroundSequence is the loop under the widgets. Its frames should
	// already be tinted; Tint only changes the widgets. Unset fields default
	// to frame_%04d.jpg, 6 FPS, opacity 1 and the memory cache.
	BackgroundSequence *BackgroundSequence `json:"background_sequence"`
	// Hide lists widgets (by id) not drawn while asleep, such as ones whose
	// place the sleep art uses.
	Hide []string `json:"hide,omitempty"`
	// Tint maps the widgets' colours to shades between two colours.
	Tint *Tint `json:"tint,omitempty"`
}

// Tint maps a colour to Dark + (Light-Dark) * luma^Gamma, with luma (the
// ITU-R 601 weights, as Pillow's "L" mode) from 0 to 1: a monochrome picture
// in the shades between two colours.
type Tint struct {
	Dark  string  `json:"dark"`
	Light string  `json:"light"`
	Gamma float64 `json:"gamma,omitempty"` // default 1
}

// tintTable is a Tint's result for every luma 0-255.
type tintTable [256][3]uint8

func newTintTable(tint *Tint) *tintTable {
	if tint == nil {
		return nil
	}
	dark, light := parseColor(tint.Dark), parseColor(tint.Light)
	gamma := tint.Gamma
	if gamma <= 0 {
		gamma = 1
	}
	var table tintTable
	for l := range table {
		f := math.Pow(float64(l)/255, gamma)
		mix := func(a, b uint8) uint8 {
			return uint8(math.Round(float64(a) + (float64(b)-float64(a))*f))
		}
		table[l] = [3]uint8{mix(dark.R, light.R), mix(dark.G, light.G), mix(dark.B, light.B)}
	}
	return &table
}

// luma601 is Pillow's convert("L") of one colour.
func luma601(r, g, b uint8) uint8 {
	return uint8((uint32(r)*299 + uint32(g)*587 + uint32(b)*114 + 500) / 1000)
}

// apply tints a premultiplied image in place; transparent pixels stay.
func (t *tintTable) apply(img *image.RGBA) {
	pix := img.Pix
	for i := 0; i+3 < len(pix); i += 4 {
		a := pix[i+3]
		if a == 0 {
			continue
		}
		r, g, b := pix[i], pix[i+1], pix[i+2]
		if a != 255 { // to straight alpha, tint, back to premultiplied
			r, g, b = unpremultiply(r, a), unpremultiply(g, a), unpremultiply(b, a)
			out := t[luma601(r, g, b)]
			pix[i] = uint8((uint32(out[0])*uint32(a) + 127) / 255)
			pix[i+1] = uint8((uint32(out[1])*uint32(a) + 127) / 255)
			pix[i+2] = uint8((uint32(out[2])*uint32(a) + 127) / 255)
			continue
		}
		out := t[luma601(r, g, b)]
		pix[i], pix[i+1], pix[i+2] = out[0], out[1], out[2]
	}
}

func unpremultiply(c, a uint8) uint8 {
	return uint8(min(255, (uint32(c)*255+uint32(a)/2)/uint32(a)))
}

// HasSleep reports whether the theme has a sleep scene.
func (t *Theme) HasSleep() bool {
	return t.Sleep != nil && t.Sleep.BackgroundSequence != nil
}

// SleepTheme is the theme the sleep scene is drawn with: this one with the
// sleep loop as its background, without the hidden widgets, clips, the idle
// layout and variants (apply the variant first).
func (t *Theme) SleepTheme() (*Theme, error) {
	if !t.HasSleep() {
		return nil, fmt.Errorf("theme has no sleep scene")
	}
	sleep := *t
	seq := *t.Sleep.BackgroundSequence
	sleep.BackgroundSequence = &seq
	sleep.Widgets = slices.DeleteFunc(slices.Clone(t.Widgets), func(w Widget) bool {
		return slices.Contains(t.Sleep.Hide, w.ID)
	})
	sleep.Sleep, sleep.Idle, sleep.Clips, sleep.Variants = nil, nil, nil, nil
	return &sleep, nil
}

// NewSleepRenderer returns the renderer of the sleep scene of r's theme. It
// draws the same chart history as r (samples go to r), and its widgets are
// tinted. Load its background sequence and assets like r's.
func (r *Renderer) NewSleepRenderer() (*Renderer, error) {
	theme, err := r.theme.SleepTheme()
	if err != nil {
		return nil, err
	}
	sleep := New(theme, r.width, r.height)
	sleep.tint = newTintTable(r.theme.Sleep.Tint)
	sleep.history = r.history
	sleep.historyOwner = r
	return sleep, nil
}

func (s *SleepScene) normalize() {
	if s == nil || s.BackgroundSequence == nil {
		return
	}
	seq := s.BackgroundSequence
	if seq.Pattern == "" {
		seq.Pattern = "frame_%04d.jpg"
	}
	if seq.FPS <= 0 {
		seq.FPS = 6
	}
	if seq.Opacity <= 0 {
		seq.Opacity = 1
	}
	if seq.Cache == "" {
		seq.Cache = "memory"
	}
}

func (t *Theme) validateSleep() error {
	s := t.Sleep
	if s == nil {
		return nil
	}
	if s.BackgroundSequence == nil || s.BackgroundSequence.Path == "" {
		return fmt.Errorf("sleep needs a background_sequence with a path")
	}
	if unsafeRelPath(s.BackgroundSequence.Path) || unsafeRelPath(s.BackgroundSequence.Pattern) {
		return fmt.Errorf("sleep background sequence has an unsafe path")
	}
	if s.BackgroundSequence.FPS > 60 {
		return fmt.Errorf("sleep background sequence fps must be at most 60")
	}
	for _, id := range s.Hide {
		if !slices.ContainsFunc(t.Widgets, func(w Widget) bool { return w.ID == id }) {
			return fmt.Errorf("sleep hides widget %q, which the theme does not have", id)
		}
	}
	if s.Tint != nil {
		for _, c := range []string{s.Tint.Dark, s.Tint.Light} {
			if !validColor(c) {
				return fmt.Errorf("sleep tint colour %q is not #rrggbb", c)
			}
		}
		if s.Tint.Gamma < 0 || s.Tint.Gamma > 5 || math.IsNaN(s.Tint.Gamma) {
			return fmt.Errorf("sleep tint gamma must be 0-5")
		}
	}
	return nil
}

func validColor(c string) bool {
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	_, err := strconv.ParseUint(c[1:], 16, 32)
	return err == nil
}

// HasSleep reports whether the renderer's theme has a sleep scene.
func (r *Renderer) HasSleep() bool { return r.theme.HasSleep() }
