package nativerender

import (
	"image"
	"image/color"
	"strings"
	"testing"
	"time"
)

func sleepTheme() *Theme {
	theme := chartTheme(100, true)
	theme.Widgets = append(theme.Widgets, Widget{
		ID: "strip", Type: "panel", Rect: Rect{X: 0, Y: 90, Width: 120, Height: 10},
		Style: WidgetStyle{Background: "#ff0000"},
	})
	theme.BackgroundSequence = &BackgroundSequence{Path: "assets/background", Frames: 2}
	theme.Clips = &Clips{Manifest: "assets/clips/clips.json"}
	theme.Idle = &IdleLayout{}
	theme.Sleep = &SleepScene{
		BackgroundSequence: &BackgroundSequence{Path: "assets/sleep"},
		Hide:               []string{"strip"},
		Tint:               &Tint{Dark: "#000000", Light: "#ffffff"},
	}
	theme.Variants = &Variants{Default: "a", Options: map[string]Variant{
		"a": {Label: "A"},
		"b": {Label: "B", SleepSequencePath: "assets/variants/b/sleep"},
	}}
	theme.Sleep.normalize()
	return theme
}

func TestSleepThemeIsTheDashboardOverTheSleepLoop(t *testing.T) {
	theme := sleepTheme()
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	sleep, err := theme.SleepTheme()
	if err != nil {
		t.Fatal(err)
	}
	seq := sleep.BackgroundSequence
	if seq.Path != "assets/sleep" || seq.Pattern != "frame_%04d.jpg" || seq.FPS != 6 || seq.Opacity != 1 || seq.Cache != "memory" {
		t.Fatalf("sleep loop %+v, want assets/sleep with the sleep defaults", *seq)
	}
	var ids []string
	for _, w := range sleep.Widgets {
		ids = append(ids, w.ID)
	}
	if got := strings.Join(ids, ","); got != "chart,line,value" {
		t.Fatalf("sleep widgets %s, want the dashboard's without the hidden strip", got)
	}
	if sleep.Clips != nil || sleep.Idle != nil || sleep.Sleep != nil || sleep.Variants != nil {
		t.Fatal("the sleep theme should have no clips, idle layout, sleep scene or variants")
	}
	if len(theme.Widgets) != 4 || theme.BackgroundSequence.Path != "assets/background" {
		t.Fatal("SleepTheme changed the theme itself")
	}

	if _, err := theme.ApplyVariant("b"); err != nil {
		t.Fatal(err)
	}
	if got := theme.Sleep.BackgroundSequence.Path; got != "assets/variants/b/sleep" {
		t.Fatalf("variant b sleep loop %q", got)
	}
}

func TestSleepValidation(t *testing.T) {
	for name, change := range map[string]func(*Theme){
		"unknown hidden widget": func(th *Theme) { th.Sleep.Hide = []string{"nope"} },
		"no loop":               func(th *Theme) { th.Sleep.BackgroundSequence = nil },
		"unsafe loop path":      func(th *Theme) { th.Sleep.BackgroundSequence.Path = "../x" },
		"bad tint colour":       func(th *Theme) { th.Sleep.Tint.Light = "white" },
		"bad tint gamma":        func(th *Theme) { th.Sleep.Tint.Gamma = 9 },
		"unsafe variant path": func(th *Theme) {
			th.Variants.Options["b"] = Variant{SleepSequencePath: "/etc"}
		},
		"variant sleep without a sleep scene": func(th *Theme) { th.Sleep = nil },
	} {
		theme := sleepTheme()
		change(theme)
		if err := theme.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestTintMapsLumaBetweenTwoColours(t *testing.T) {
	table := newTintTable(&Tint{Dark: "#102030", Light: "#f0e0d0", Gamma: 1})
	img := image.NewRGBA(image.Rect(0, 0, 4, 1))
	img.SetRGBA(0, 0, color.RGBA{0, 0, 0, 255})
	img.SetRGBA(1, 0, color.RGBA{255, 255, 255, 255})
	img.SetRGBA(2, 0, color.RGBA{255, 0, 0, 255}) // luma 76
	img.SetRGBA(3, 0, color.RGBA{0, 0, 0, 0})
	table.apply(img)
	want := []color.RGBA{{0x10, 0x20, 0x30, 255}, {0xf0, 0xe0, 0xd0, 255}, {83, 89, 96, 255}, {}}
	for x, w := range want {
		if got := img.RGBAAt(x, 0); got != w {
			t.Errorf("pixel %d: %v, want %v", x, got, w)
		}
	}
	// A half-transparent pixel keeps its alpha and is tinted as its colour.
	half := image.NewRGBA(image.Rect(0, 0, 1, 1))
	half.Pix = []uint8{128, 128, 128, 128} // premultiplied white at 50 %
	table.apply(half)
	if got := half.RGBAAt(0, 0); got != (color.RGBA{0x78, 0x70, 0x68, 128}) {
		t.Errorf("half-transparent white: %v", got)
	}
}

func TestSleepRendererTintsAndSharesHistory(t *testing.T) {
	theme := sleepTheme()
	theme.BackgroundSequence, theme.Variants = nil, nil
	r := New(theme, 120, 100)
	sleep, err := r.NewSleepRenderer()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 22, 0, 0, 0, time.Local)
	for i := 0; i <= 100; i++ {
		sleep.RecordSnapshot(cpuLoad(50), now.Add(-time.Duration(100-i)*time.Second))
	}
	if len(r.history) == 0 {
		t.Fatal("samples recorded by the sleep renderer did not reach the dashboard's history")
	}
	awake, asleep := r.RenderOverlay(cpuLoad(50), now), sleep.RenderOverlay(cpuLoad(50), now)
	line := awake.RGBAAt(60, 35)
	if line.G == 0 || line.R != 0 {
		t.Fatalf("awake chart line %v, want green", line)
	}
	got := asleep.RGBAAt(60, 35)
	if got.R != got.G || got.G != got.B || got.A != line.A {
		t.Fatalf("sleeping chart line %v, want the grey of %v", got, line)
	}
	if asleep.RGBAAt(60, 95).A != 0 {
		t.Fatal("the hidden strip is drawn while asleep")
	}
}
