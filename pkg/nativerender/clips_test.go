package nativerender

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oae/sensorpanel/pkg/jpegcodec"
)

// The clip tests use a small loop of their own, whose width ends in a cut MCU
// like the panel's does.
const (
	clipWidth  = 78
	clipHeight = 160
	clipLoop   = 24
)

var clipEpoch = time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC) // shows loop frame 0

// clipFixtures are the clips of the test loop. "odd" is not aligned to MCUs.
var clipFixtures = []ManifestClip{
	{ID: "wave", Frames: 8, Starts: []ClipStart{{Frame: 0, Rect: Rect{32, 16, 46, 64}}, {Frame: 12, Rect: Rect{16, 16, 62, 64}}}},
	{ID: "blink", Frames: 3, Starts: []ClipStart{{Frame: 0, Rect: Rect{16, 32, 32, 16}}, {Frame: 6, Rect: Rect{16, 32, 32, 16}}, {Frame: 12, Rect: Rect{16, 32, 32, 16}}, {Frame: 18, Rect: Rect{16, 32, 32, 16}}}},
	{ID: "vibe", Frames: 16, Starts: []ClipStart{{Frame: 0, Rect: Rect{0, 0, 78, 96}}, {Frame: 12, Rect: Rect{0, 0, 78, 96}}}},
	{ID: "odd", Frames: 5, Starts: []ClipStart{{Frame: 0, Rect: Rect{5, 7, 21, 35}}}},
	{ID: "talk", Frames: clipLoop, Track: true, Starts: []ClipStart{{Frame: 0, Rect: Rect{32, 64, 16, 16}}}},
}

func clipLoopImage(frame int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, clipWidth, clipHeight))
	for y := 0; y < clipHeight; y++ {
		for x := 0; x < clipWidth; x++ {
			texture := uint8(((x+frame*5)^(y-frame*3))&0x1f) * 4
			img.SetRGBA(x, y, color.RGBA{uint8(40 + y), uint8(30 + x*2), 60 + texture, 255})
		}
	}
	return img
}

// clipImage is the loop's picture with a gesture drawn inside rect.
func clipImage(clip ManifestClip, start ClipStart, frame int) *image.RGBA {
	img := clipLoopImage((start.Frame + frame) % clipLoop)
	rect := image.Rect(start.Rect.X, start.Rect.Y, start.Rect.X+start.Rect.Width, start.Rect.Y+start.Rect.Height)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			if (x*3+y*2+frame*7)%23 < 12 {
				img.SetRGBA(x, y, color.RGBA{uint8(255 - frame*5), uint8(len(clip.ID) * 30), uint8(x * 3), 255})
			}
		}
	}
	return img
}

func encodeClipJPEG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 88}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func writeFile(t testing.TB, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeManifest(t testing.TB, dir string, manifest ClipManifest) {
	t.Helper()
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "clips", "clips.json"), data)
}

func testManifest() ClipManifest {
	manifest := ClipManifest{Version: 1, Width: clipWidth, Height: clipHeight, LoopFrames: clipLoop}
	for _, clip := range clipFixtures {
		clip.Starts = append([]ClipStart(nil), clip.Starts...)
		for i := range clip.Starts {
			clip.Starts[i].Dir = fmt.Sprintf("%s/%03d", clip.ID, clip.Starts[i].Frame)
		}
		manifest.Clips = append(manifest.Clips, clip)
	}
	return manifest
}

// clipThemeDir renders the loop and its clips into a directory of the test.
func clipThemeDir(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	for frame := 0; frame < clipLoop; frame++ {
		writeFile(t, filepath.Join(dir, "loop", fmt.Sprintf("frame_%04d.jpg", frame+1)), encodeClipJPEG(t, clipLoopImage(frame)))
	}
	manifest := testManifest()
	for _, clip := range manifest.Clips {
		for _, start := range clip.Starts {
			rect := image.Rect(start.Rect.X, start.Rect.Y, start.Rect.X+start.Rect.Width, start.Rect.Y+start.Rect.Height)
			for frame := 0; frame < clip.Frames; frame++ {
				writeFile(t, filepath.Join(dir, "clips", start.Dir, fmt.Sprintf("frame_%04d.jpg", frame)),
					encodeClipJPEG(t, clipImage(clip, start, frame).SubImage(rect)))
			}
		}
	}
	writeManifest(t, dir, manifest)
	return dir
}

func external(field string) Binding { return Binding{Provider: "external", Field: field} }

func clipTriggers() *Clips {
	return &Clips{
		Manifest: "clips/clips.json",
		Idle: []IdleClips{
			{IntervalSeconds: []float64{0.5, 1}, Clips: []IdleClip{{Clip: "blink"}}},
			{IntervalSeconds: []float64{2, 3}, Clips: []IdleClip{{Clip: "odd", Weight: 2}, {Clip: "vibe"}}},
		},
		Reaction: &ReactionClips{Clip: external("react"), Sequence: external("react_seq")},
		Tracks:   []TrackClip{{Clip: "talk", While: external("talking")}},
		Wake:     &WakeClip{Clip: "wave"},
	}
}

func clipTheme() *Theme {
	number := external("n")
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: clipWidth, Height: clipHeight, Background: "#050a18",
		Text: "#ffffff", BlendMode: "accurate", Canvas: &Canvas{Width: clipWidth, Height: clipHeight},
		Performance: &Performance{TargetFPS: 24, JPEGQuality: 80},
		BackgroundSequence: &BackgroundSequence{Path: "loop", Pattern: "frame_%04d.jpg", Frames: clipLoop,
			FPS: 24, Opacity: 1, Cache: "memory"},
		Widgets: []Widget{
			// Both lie partly over the clips.
			{ID: "card", Type: "panel", Rect: Rect{X: 8, Y: 40, Width: 40, Height: 30}, Style: WidgetStyle{Background: "#2040ff80"}},
			{ID: "n", Type: "value", Rect: Rect{X: 10, Y: 60, Width: 60, Height: 20}, Binding: &number, Style: WidgetStyle{FontSize: 16}},
		},
		Clips: clipTriggers(),
	}
}

func newClipRenderer(t testing.TB, theme *Theme, dir string, wireAngle int) *Renderer {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	r := New(theme, clipWidth, clipHeight)
	t.Cleanup(func() { _ = r.Close() })
	if wireAngle >= 0 {
		width, height := clipWidth, clipHeight
		if wireAngle%180 != 0 {
			width, height = height, width
		}
		if err := r.ConfigureWire(width, height, wireAngle); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.LoadBackgroundSequence(dir); err != nil {
		t.Fatal(err)
	}
	if err := r.LoadClips(dir); err != nil {
		t.Fatal(err)
	}
	if err := r.LoadAssets(dir); err != nil {
		t.Fatal(err)
	}
	return r
}

func decodeWhole(t testing.TB, data []byte, r *Renderer) *image.RGBA {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
	if err := r.clips.decoder.DecodeSized(data, img); err != nil {
		t.Fatal(err)
	}
	return img
}

// A crop laid over the loop frame gives exactly the pixels of the whole clip
// frame stored as one JPEG: no seam, and the right place in either
// orientation.
func TestClipPictureEqualsTheWholeFrame(t *testing.T) {
	dir := clipThemeDir(t)
	for _, angle := range []int{-1, 90} {
		t.Run(fmt.Sprint(angle), func(t *testing.T) {
			r := newClipRenderer(t, clipTheme(), dir, angle)
			for _, clip := range clipFixtures {
				if clip.ID == "odd" {
					continue // only MCU-aligned crops are free of seams
				}
				for _, start := range clip.Starts {
					for frame := 0; frame < clip.Frames; frame++ {
						picture, err := r.ClipPicture(ClipFrame{clip.ID, start.Frame, frame})
						if err != nil {
							t.Fatal(err)
						}
						got := r.RenderBackground(r.LoopFrameTime(clipEpoch, start.Frame+frame))
						r.DrawClip(got, picture)
						data := encodeClipJPEG(t, clipImage(clip, start, frame))
						if angle >= 0 {
							if data, err = jpegcodec.RotateJPEG(data, angle); err != nil {
								t.Fatal(err)
							}
						}
						if want := decodeWhole(t, data, r); !bytes.Equal(got.Pix, want.Pix) {
							t.Fatalf("%s start %d frame %d differs from the whole frame", clip.ID, start.Frame, frame)
						}
					}
				}
			}
		})
	}
}

// rotateRect agrees with rotateRGBAInto for every right angle.
func TestRotateRect(t *testing.T) {
	rect := image.Rect(3, 5, 9, 17)
	src := image.NewRGBA(image.Rect(0, 0, 20, 30))
	fillRect(src, rect, color.RGBA{255, 255, 255, 255})
	for _, angle := range []int{0, 90, 180, 270} {
		size := image.Rect(0, 0, 20, 30)
		if angle%180 != 0 {
			size = image.Rect(0, 0, 30, 20)
		}
		turned, want := image.NewRGBA(size), image.NewRGBA(size)
		rotateRGBAInto(turned, src, angle)
		fillRect(want, rotateRect(rect, 20, 30, angle), color.RGBA{255, 255, 255, 255})
		if !bytes.Equal(turned.Pix, want.Pix) {
			t.Fatalf("%d degrees: wrong rectangle %v", angle, rotateRect(rect, 20, 30, angle))
		}
	}
}

// A dimmed loop dims its clips too.
func TestClipFollowsBackgroundOpacity(t *testing.T) {
	theme := clipTheme()
	theme.BackgroundSequence.Opacity = 0.5
	r := newClipRenderer(t, theme, clipThemeDir(t), -1)
	picture, err := r.ClipPicture(ClipFrame{"wave", 0, 0})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(picture.img.Pix); i += 4 {
		if picture.img.Pix[i] > 128 {
			t.Fatal("the clip is brighter than the dimmed loop can be")
		}
	}
}

func TestLoopFrameTime(t *testing.T) {
	r := newClipRenderer(t, clipTheme(), clipThemeDir(t), -1)
	for offset := 0; offset < 2000; offset += 37 {
		now := clipEpoch.Add(time.Duration(offset) * time.Millisecond)
		for frame := 0; frame < 2*clipLoop; frame++ {
			at := r.LoopFrameTime(now, frame)
			if r.backgroundIndex(at) != frame%clipLoop || at.Before(now) || at.Sub(now) > time.Second {
				t.Fatalf("%v, frame %d: got %v showing %d", now, frame, at, r.backgroundIndex(at))
			}
		}
	}
}

// Every frame the cache makes, with clips coming and going by themselves, is
// the plain path's JPEG byte for byte, and no clip leaves traces in the loop
// frames that later passes reuse.
func TestFrameCacheWithClips(t *testing.T) {
	dir := clipThemeDir(t)
	for _, backend := range frameCacheBackends() {
		t.Run(backend, func(t *testing.T) {
			r := newClipRenderer(t, clipTheme(), dir, 90)
			if r.backgroundDecoder == nil {
				t.Skip("the renderer has no background decoder in this build")
			}
			cache, err := r.NewFrameCache(80, backend)
			if err != nil {
				t.Fatal(err)
			}
			defer cache.Close()
			plain, err := jpegcodec.NewEncoder(jpegcodec.Config{Width: r.OutputWidth(), Height: r.OutputHeight(), Quality: 80, Backend: backend})
			if err != nil {
				t.Fatal(err)
			}
			defer plain.Close()
			rng := rand.New(rand.NewSource(3))
			player := r.NewClipPlayer(rand.New(rand.NewSource(4)))
			overlay := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
			canvas := image.NewRGBA(overlay.Rect)
			values := map[string]interface{}{"react_seq": 0, "react": "", "talking": false, "n": 0}
			data := map[string]interface{}{"external": values}
			now, played, without := clipEpoch, map[string]int{}, 0
			for frame := 0; frame < 3000; frame++ {
				if frame%24 == 0 {
					values["n"] = frame / 72 // the overlay changes under the clips
					r.RenderOutputOverlayInto(overlay, data, now)
					if err := cache.SetOverlay(overlay, now); err != nil {
						t.Fatal(err)
					}
				}
				if rng.Intn(60) == 0 {
					values["talking"] = !values["talking"].(bool)
				}
				if rng.Intn(80) == 0 {
					values["react_seq"] = frame
					values["react"] = []string{"wave", "vibe", "odd", "nonsense"}[rng.Intn(4)]
				}
				var picture *ClipPicture
				if clip, ok := player.Next(now, data, true); ok {
					if (clip.Start+clip.Frame)%clipLoop != r.backgroundIndex(now) {
						t.Fatalf("frame %d: %+v over loop frame %d", frame, clip, r.backgroundIndex(now))
					}
					if picture, err = r.ClipPicture(clip); err != nil {
						t.Fatal(err)
					}
					played[clip.Clip]++
				} else {
					without++
				}
				got, err := cache.EncodeClip(now, picture)
				if err != nil {
					t.Fatal(err)
				}
				r.RenderBackgroundInto(canvas, now)
				r.DrawClip(canvas, picture)
				r.Composite(canvas, overlay)
				want, err := plain.Encode(canvas)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("frame %d, clips so far %v: cached JPEG differs from the plain one", frame, played)
				}
				step := 1
				if choice := rng.Intn(20); choice < 2 {
					step = choice * 2 // the same frame again, or a skipped one
				}
				now = now.Add(time.Duration(step) * time.Second / 24)
			}
			for _, clip := range clipFixtures {
				if played[clip.ID] == 0 {
					t.Errorf("%s never played: %v", clip.ID, played)
				}
			}
			stats := cache.Stats()
			if without == 0 || stats.FullFrames*4 > stats.Frames {
				t.Errorf("the mix does not test splicing: %d frames without a clip, %+v", without, stats)
			}
		})
	}
}

func TestLoadClips(t *testing.T) {
	load := func(t *testing.T, change func(dir string, theme *Theme)) (*Renderer, error) {
		dir, theme := clipThemeDir(t), clipTheme()
		if change != nil {
			change(dir, theme)
		}
		r := New(theme, clipWidth, clipHeight)
		t.Cleanup(func() { _ = r.Close() })
		if err := r.LoadBackgroundSequence(dir); err != nil {
			t.Fatal(err)
		}
		return r, r.LoadClips(dir)
	}
	r, err := load(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if starts, frames, ok := r.ClipStarts("wave"); !ok || frames != 8 || fmt.Sprint(starts) != "[0 12]" {
		t.Fatalf("wave: %v %d %t", starts, frames, ok)
	}
	for _, bad := range []ClipFrame{{"none", 0, 0}, {"wave", 5, 0}, {"wave", 0, 8}, {"wave", 0, -1}} {
		if _, err := r.ClipPicture(bad); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}

	// Clips that were not rendered are not an error.
	r, err = load(t, func(dir string, _ *Theme) { _ = os.RemoveAll(filepath.Join(dir, "clips")) })
	if err != nil || r.NewClipPlayer(rand.New(rand.NewSource(1))) != nil {
		t.Fatalf("without a manifest: %v", err)
	}
	if _, ok := r.NewClipPlayer(nil).Next(clipEpoch, nil, true); ok {
		t.Fatal("a nil player plays")
	}
	for name, change := range map[string]func(string, *Theme){
		"missing picture": func(dir string, _ *Theme) {
			_ = os.Remove(filepath.Join(dir, "clips", "wave", "012", "frame_0003.jpg"))
		},
		"not JSON": func(dir string, _ *Theme) { writeFile(t, filepath.Join(dir, "clips", "clips.json"), []byte("{")) },
		"other loop": func(dir string, _ *Theme) {
			writeManifest(t, dir, ClipManifest{Version: 1, Width: clipWidth, Height: clipHeight, LoopFrames: 12})
		},
	} {
		r, err := load(t, change)
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if r.NewClipPlayer(rand.New(rand.NewSource(1))) != nil {
			t.Errorf("%s: clips are loaded anyway", name)
		}
	}
}

func TestClipManifestValidate(t *testing.T) {
	valid := testManifest()
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for want, change := range map[string]func(*ClipManifest){
		"version":          func(m *ClipManifest) { m.Version = 2 },
		"required":         func(m *ClipManifest) { m.LoopFrames = 0 },
		"clip id":          func(m *ClipManifest) { m.Clips[0].ID = "../x" },
		"duplicate":        func(m *ClipManifest) { m.Clips[1].ID = "wave" },
		"0 frames":         func(m *ClipManifest) { m.Clips[0].Frames = 0 },
		"no starts":        func(m *ClipManifest) { m.Clips[0].Starts = nil },
		"one start":        func(m *ClipManifest) { m.Clips[4].Frames = 12 },
		"repeated start":   func(m *ClipManifest) { m.Clips[0].Starts[1].Frame = 0 },
		"invalid":          func(m *ClipManifest) { m.Clips[0].Starts[0].Frame = clipLoop },
		"unsafe directory": func(m *ClipManifest) { m.Clips[0].Starts[0].Dir = "../other" },
		"outside":          func(m *ClipManifest) { m.Clips[0].Starts[0].Rect.Width = 47 },
		"outside the":      func(m *ClipManifest) { m.Clips[0].Starts[0].Rect.Height = 0 },
	} {
		manifest := testManifest()
		change(&manifest)
		if err := manifest.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error with %q, got %v", want, err)
		}
	}
}

func TestClipsValidate(t *testing.T) {
	for name, change := range map[string]func(*Theme){
		"no loop":          func(th *Theme) { th.BackgroundSequence = nil },
		"no manifest":      func(th *Theme) { th.Clips.Manifest = "" },
		"unsafe manifest":  func(th *Theme) { th.Clips.Manifest = "../clips.json" },
		"one interval":     func(th *Theme) { th.Clips.Idle[0].IntervalSeconds = []float64{3} },
		"interval order":   func(th *Theme) { th.Clips.Idle[0].IntervalSeconds = []float64{3, 2} },
		"zero interval":    func(th *Theme) { th.Clips.Idle[0].IntervalSeconds = []float64{0, 2} },
		"empty pool":       func(th *Theme) { th.Clips.Idle[0].Clips = nil },
		"unnamed clip":     func(th *Theme) { th.Clips.Idle[0].Clips[0].Clip = "" },
		"weight":           func(th *Theme) { th.Clips.Idle[0].Clips[0].Weight = -1 },
		"hours":            func(th *Theme) { th.Clips.Idle[0].Clips[0].Hours = "22-6" },
		"hours range":      func(th *Theme) { th.Clips.Idle[0].Clips[0].Hours = "22:00-25:00" },
		"hours empty":      func(th *Theme) { th.Clips.Idle[0].Clips[0].Hours = "22:00-22:00" },
		"reaction":         func(th *Theme) { th.Clips.Reaction.Sequence.Field = "" },
		"track binding":    func(th *Theme) { th.Clips.Tracks[0].While.Provider = "" },
		"track clip":       func(th *Theme) { th.Clips.Tracks[0].Clip = "" },
		"wake clip":        func(th *Theme) { th.Clips.Wake.Clip = "" },
		"wake idle":        func(th *Theme) { th.Clips.Wake.MinIdleSeconds = -1 },
		"variant manifest": func(th *Theme) { th.Variants = clipVariants("/etc/clips.json") },
		"variant of none":  func(th *Theme) { th.Clips = nil; th.Variants = clipVariants("other.json") },
	} {
		theme := clipTheme()
		if err := theme.Validate(); err != nil {
			t.Fatal(err)
		}
		change(theme)
		if theme.Validate() == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func clipVariants(manifest string) *Variants {
	return &Variants{Default: "a", Options: map[string]Variant{
		"a": {}, "b": {BackgroundSequencePath: "b/loop", ClipsManifest: manifest}, "c": {BackgroundSequencePath: "c/loop"},
	}}
}

func TestVariantChoosesItsClips(t *testing.T) {
	for id, want := range map[string]string{"a": "clips/clips.json", "b": "b/clips.json", "c": ""} {
		theme := clipTheme()
		original := theme.Clips
		theme.Variants = clipVariants("b/clips.json")
		if _, err := theme.ApplyVariant(id); err != nil {
			t.Fatal(err)
		}
		got := ""
		if theme.Clips != nil {
			got = theme.Clips.Manifest
			if len(theme.Clips.Idle) != 2 {
				t.Errorf("%s lost the shared triggers", id)
			}
		}
		if got != want {
			t.Errorf("variant %s plays %q, want %q", id, got, want)
		}
		if original.Manifest != "clips/clips.json" {
			t.Error("the theme's own clips were changed")
		}
	}
}

func TestClipBindingsAreSensorReadings(t *testing.T) {
	theme := clipTheme()
	theme.Clips.Tracks[0].While = Binding{Provider: "cpu", Field: "load"}
	if readings := New(theme, clipWidth, clipHeight).SensorReadings(); !readings["cpu.load"] || !readings["external.react_seq"] {
		t.Fatalf("readings: %v", readings)
	}
}
