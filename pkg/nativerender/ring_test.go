package nativerender

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var (
	ringFill  = color.RGBA{255, 0, 0, 255}
	ringTrack = color.RGBA{0, 0, 255, 255}
	ringTick  = color.RGBA{0, 255, 0, 255}
)

// ringTheme is one ring of radius 36 and width 8 around (50, 50): its tick
// reaches 3 px past the stroke on both sides.
func ringTheme(widget Widget) *Theme {
	widget.ID, widget.Type = "ring", "ring"
	widget.Rect = Rect{X: 7, Y: 7, Width: 86, Height: 86}
	widget.Style.Color, widget.Style.TrackColor, widget.Style.MarkerColor = "#ff0000", "#0000ff", "#00ff00"
	widget.Style.RingWidth, widget.Style.MarkerWidth, widget.Style.MarkerOverhang = 8, 4, 3
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", BlendMode: "accurate", Width: 100, Height: 100,
		Text: "#ffffff", Canvas: &Canvas{Width: 100, Height: 100}, Widgets: []Widget{widget},
	}
}

func drawRing(t *testing.T, r *Renderer, fields map[string]interface{}) *image.RGBA {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	r.drawV2Widget(img, ext(fields), time.Now(), r.theme.Widgets[0])
	return img
}

// ringAt is the pixel at an angle (degrees clockwise from 12 o'clock) and a
// distance from the ring's centre.
func ringAt(img *image.RGBA, degrees, distance float64) color.RGBA {
	angle := degrees * math.Pi / 180
	return img.RGBAAt(int(50+distance*math.Sin(angle)), int(50-distance*math.Cos(angle)))
}

func TestRingFillsClockwiseFromTheTopOverItsTrack(t *testing.T) {
	theme := ringTheme(Widget{Binding: &Binding{Provider: "external", Field: "left", Max: 100}})
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	r := New(theme, 100, 100)
	img := drawRing(t, r, map[string]interface{}{"left": 25.0})
	for degrees, want := range map[float64]color.RGBA{45: ringFill, 80: ringFill, 110: ringTrack, 180: ringTrack, 300: ringTrack} {
		if got := ringAt(img, degrees, 36); got != want {
			t.Errorf("at %v degrees: %v, want %v", degrees, got, want)
		}
	}
	// Nothing inside the ring, outside it, or in the rect's corners.
	for _, distance := range []float64{0, 29, 43} {
		if got := ringAt(img, 45, distance); got.A != 0 {
			t.Errorf("at distance %v: %v, want nothing", distance, got)
		}
	}
	// Round ends: the fill starts half a stroke before 12 o'clock.
	if got := ringAt(img, -4, 36); got != ringFill {
		t.Errorf("start cap: %v", got)
	}
	// The edges are antialiased rather than cut.
	partly := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 && img.Pix[i] != 255 {
			partly++
		}
	}
	if partly < 100 {
		t.Errorf("%d partly covered pixels, want the ring's two edges", partly)
	}

	if got := ringAt(drawRing(t, r, map[string]interface{}{"left": 100.0}), 359, 36); got != ringFill {
		t.Errorf("a full ring: %v", got)
	}
	empty := drawRing(t, r, map[string]interface{}{"left": 0.0})
	if got := ringAt(empty, 1, 36); got != ringTrack {
		t.Errorf("an empty ring: %v", got)
	}
}

func TestRingWithoutAValueIsItsTrack(t *testing.T) {
	r := New(ringTheme(Widget{
		Binding:       &Binding{Provider: "external", Field: "left", Max: 100},
		MarkerBinding: &Binding{Provider: "external", Field: "pace"},
	}), 100, 100)
	img := drawRing(t, r, nil)
	for degrees := 0.0; degrees < 360; degrees += 30 {
		if got := ringAt(img, degrees, 36); got != ringTrack {
			t.Errorf("at %v degrees: %v, want the track", degrees, got)
		}
	}
	if got := ringAt(img, 90, 42); got.A != 0 {
		t.Errorf("a tick without a value: %v", got)
	}
}

func TestRingMarkerIsATickAcrossTheStroke(t *testing.T) {
	theme := ringTheme(Widget{
		Binding:       &Binding{Provider: "external", Field: "left", Max: 100},
		MarkerBinding: &Binding{Provider: "external", Field: "pace"},
	})
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	img := drawRing(t, New(theme, 100, 100), map[string]interface{}{"left": 80.0, "pace": 25.0})
	// 25 % is 3 o'clock: over the fill, and 3 px past the stroke on both sides.
	for _, distance := range []float64{31, 36, 41} {
		if got := ringAt(img, 90, distance); got != ringTick {
			t.Errorf("tick at distance %v: %v", distance, got)
		}
	}
	if got := ringAt(img, 90, 27); got.A != 0 {
		t.Errorf("tick reaches too far in: %v", got)
	}
	if got := ringAt(img, 96, 36); got != ringFill {
		t.Errorf("beside the tick: %v", got)
	}
}

func TestRingSegmentsAreEqualArcsFilledOnTheirOwn(t *testing.T) {
	segment := func(field string) Binding { return Binding{Provider: "external", Field: field, Max: 100} }
	theme := ringTheme(Widget{SegmentBindings: []Binding{segment("a1"), segment("a2"), segment("a3"), segment("a4")}})
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	r := New(theme, 100, 100)
	// Three accounts: arcs of 120 degrees, the fourth takes no room.
	img := drawRing(t, r, map[string]interface{}{"a1": 100.0, "a2": 50.0, "a3": 0.0})
	for degrees, want := range map[float64]color.RGBA{
		20: ringFill, 100: ringFill, // the first arc, full
		140: ringFill, 220: ringTrack, // the second, half
		260: ringTrack, 340: ringTrack, // the third, empty
	} {
		if got := ringAt(img, degrees, 36); got != want {
			t.Errorf("at %v degrees: %v, want %v", degrees, got, want)
		}
	}
	for _, degrees := range []float64{0, 120, 240} {
		if got := ringAt(img, degrees, 36); got.A != 0 {
			t.Errorf("no gap at %v degrees: %v", degrees, got)
		}
	}
	// Two accounts: halves.
	img = drawRing(t, r, map[string]interface{}{"a1": 100.0, "a4": 0.0})
	if left, right := ringAt(img, 270, 36), ringAt(img, 90, 36); right != ringFill || left != ringTrack {
		t.Errorf("two segments: right %v, left %v", right, left)
	}
	// None: the plain track.
	if got := ringAt(drawRing(t, r, nil), 0, 36); got != ringTrack {
		t.Errorf("no segments: %v", got)
	}
}

func TestRingPicturesAreKeptUntilAValueChanges(t *testing.T) {
	r := New(ringTheme(Widget{Binding: &Binding{Provider: "external", Field: "left", Max: 100}}), 100, 100)
	first := drawRing(t, r, map[string]interface{}{"left": 40.0})
	again := drawRing(t, r, map[string]interface{}{"left": 40.04}) // the same on screen
	if len(r.ringPictures) != 1 {
		t.Fatalf("%d pictures after two frames with the same value", len(r.ringPictures))
	}
	assertSamePixels(t, "cached ring", first.Pix, again.Pix, 100, 100)
	drawRing(t, r, map[string]interface{}{"left": 41.0})
	if len(r.ringPictures) != 2 {
		t.Fatalf("%d pictures after a new value", len(r.ringPictures))
	}
	for i := 0; i < 3*ringCacheSize; i++ {
		drawRing(t, r, map[string]interface{}{"left": float64(i % 100)})
	}
	if len(r.ringPictures) > ringCacheSize {
		t.Fatalf("%d pictures kept, more than %d", len(r.ringPictures), ringCacheSize)
	}
	r.invalidateV2Caches()
	if len(r.ringPictures) != 0 {
		t.Fatal("pictures survive an invalidation")
	}
}

func TestRingMatchesUncachedDrawingInBothBlendModes(t *testing.T) {
	frames := []map[string]interface{}{
		ext(map[string]interface{}{"left": 15.0, "pace": 37.0}),
		ext(map[string]interface{}{"left": 68.0, "pace": 37.0}),
		nil,
		ext(map[string]interface{}{"left": 68.0}),
	}
	for _, mode := range []string{"accurate", "legacy"} {
		theme := ringTheme(Widget{
			Binding:       &Binding{Provider: "external", Field: "left", Max: 100},
			MarkerBinding: &Binding{Provider: "external", Field: "pace"},
			Opacity:       0.6,
		})
		theme.BlendMode = mode
		checkCachedMatchesReference(t, New(theme, 100, 100), frames)
		wire := New(theme, 100, 100)
		if err := wire.ConfigureWire(100, 100, 90); err != nil {
			t.Fatal(err)
		}
		checkCachedMatchesReference(t, wire, frames)
	}
}

func TestRingValidationAndSignature(t *testing.T) {
	segment := Binding{Provider: "external", Field: "a1"}
	for name, mutate := range map[string]func(*Theme){
		"segments on a bar":  func(th *Theme) { th.Widgets[0].Type = "bar" },
		"five segments":      func(th *Theme) { th.Widgets[0].SegmentBindings = []Binding{segment, segment, segment, segment, segment} },
		"bad segment":        func(th *Theme) { th.Widgets[0].SegmentBindings = []Binding{{Provider: "external"}} },
		"ring_width too big": func(th *Theme) { th.Widgets[0].Style.RingWidth = 500 },
	} {
		theme := ringTheme(Widget{SegmentBindings: []Binding{segment}})
		mutate(theme)
		if err := theme.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	r := New(ringTheme(Widget{SegmentBindings: []Binding{segment}}), 100, 100)
	now := time.Date(2026, 12, 20, 18, 0, 0, 0, time.Local)
	if r.ViewSignature(ext(map[string]interface{}{"a1": 90.0}), now) == r.ViewSignature(ext(map[string]interface{}{"a1": 91.0}), now) {
		t.Error("a segment's value is not part of the view signature")
	}
	if !r.SensorReadings()["external.a1"] {
		t.Error("a segment's binding is not among the readings the theme shows")
	}
}

func TestRingJSONFieldNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "native.theme.json")
	body := `{"schema_version": 2, "canvas": {"width": 100, "height": 100}, "widgets": [
	  {"id": "r", "type": "ring", "rect": {"x": 0, "y": 0, "width": 80, "height": 80},
	   "binding": {"provider": "external", "field": "pool", "max": 100},
	   "marker_binding": {"provider": "external", "field": "pace"},
	   "segment_bindings": [{"provider": "external", "field": "a1"}, {"provider": "external", "field": "a2"}],
	   "style": {"ring_width": 6, "radius": 30, "segment_gap": 4, "marker_width": 3, "marker_overhang": 2}},
	  {"id": "t", "type": "text", "rect": {"x": 0, "y": 0, "width": 80, "height": 20},
	   "binding": {"provider": "external", "field": "pool", "missing": ""},
	   "visible_if": {"provider": "external", "field": "state", "equals": "ok"}}]}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	theme, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	ring, text := theme.Widgets[0], theme.Widgets[1]
	if len(ring.SegmentBindings) != 2 || ring.SegmentBindings[1].Field != "a2" || ring.MarkerBinding == nil ||
		ring.Style.RingWidth != 6 || ring.Style.Radius != 30 || ring.Style.SegmentGap != 4 {
		t.Fatalf("ring = %+v", ring)
	}
	if text.VisibleIf.Equals != "ok" || text.Binding.Missing == nil || *text.Binding.Missing != "" {
		t.Fatalf("text = %+v", text)
	}
}

func TestConditionEquals(t *testing.T) {
	data := map[string]interface{}{"p": map[string]interface{}{
		"state": "working", "yes": true, "no": false, "three": 3.0, "half": 2.5, "text3": "3",
		"empty": "", "list": []interface{}{1.0}, "nothing": nil,
	}}
	for _, c := range []struct {
		field, equals string
		want          bool
	}{
		{"state", "working", true}, {"state", "ok", false}, {"state", "Working", false}, {"state", "work", false},
		{"yes", "true", true}, {"yes", "false", false}, {"no", "false", true}, {"no", "true", false},
		{"three", "3", true}, {"three", "3.0", false}, {"half", "2.5", true}, {"text3", "3", true},
		{"empty", "x", false}, {"list", "1", false}, {"nothing", "x", false}, {"missing", "working", false},
	} {
		if got := bindingTruthy(data, Binding{Provider: "p", Field: c.field, Equals: c.equals}); got != c.want {
			t.Errorf("%s equals %q = %v, want %v", c.field, c.equals, got, c.want)
		}
	}
	// A falsy value still matches its own text: equals is not truthiness.
	if !bindingTruthy(data, Binding{Provider: "p", Field: "no", Equals: "false"}) {
		t.Error(`false does not equal "false"`)
	}
}

func TestVisibleIfEqualsPicksOneOfSeveralWidgets(t *testing.T) {
	state := func(equals string) *Binding {
		return &Binding{Provider: "external", Field: "banner_state", Equals: equals}
	}
	theme := &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: 40, Height: 20, Canvas: &Canvas{Width: 40, Height: 20},
		Groups: map[string]Group{"busy": {VisibleIf: state("working")}},
		Widgets: []Widget{
			{ID: "ok", Type: "panel", VisibleIf: state("ok"), Rect: Rect{X: 0, Y: 0, Width: 10, Height: 10}, Style: WidgetStyle{Background: "#00ff00"}},
			{ID: "problem", Type: "panel", VisibleIf: state("problem"), Rect: Rect{X: 10, Y: 0, Width: 10, Height: 10}, Style: WidgetStyle{Background: "#ff0000"}},
			{ID: "working", Type: "panel", Group: "busy", Rect: Rect{X: 20, Y: 0, Width: 10, Height: 10}, Style: WidgetStyle{Background: "#ffff00"}},
		},
	}
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	r := New(theme, 40, 20)
	now := time.Date(2026, 12, 20, 18, 0, 0, 0, time.Local)
	shown := func(fields map[string]interface{}) [3]bool {
		img := r.RenderOverlay(ext(fields), now)
		return [3]bool{img.RGBAAt(5, 5).A != 0, img.RGBAAt(15, 5).A != 0, img.RGBAAt(25, 5).A != 0}
	}
	for value, want := range map[string][3]bool{
		"ok": {true, false, false}, "problem": {false, true, false}, "working": {false, false, true}, "other": {},
	} {
		if got := shown(map[string]interface{}{"banner_state": value}); got != want {
			t.Errorf("banner_state %q shows %v, want %v", value, got, want)
		}
	}
	if got := shown(nil); got != ([3]bool{}) {
		t.Errorf("without a value: %v", got)
	}
	// The overlay is redrawn when the state changes to another non-empty text.
	if r.ViewSignature(ext(map[string]interface{}{"banner_state": "ok"}), now) ==
		r.ViewSignature(ext(map[string]interface{}{"banner_state": "problem"}), now) {
		t.Error("the view signature does not follow an equals condition")
	}
}

func TestMissingReplacesTheDashOfABindingWithoutAValue(t *testing.T) {
	r := New(&Theme{SchemaVersion: 2, Layout: "freeform_v2", Width: 200, Height: 40, Text: "#ffffff",
		Canvas: &Canvas{Width: 200, Height: 40}}, 200, 40)
	nothing, word := "", "n/a"
	ink := func(widget Widget, data map[string]interface{}) int {
		img := image.NewRGBA(image.Rect(0, 0, 200, 40))
		widget.ID, widget.Rect, widget.Style = "w", Rect{Width: 200, Height: 20}, WidgetStyle{FontSize: 16}
		r.drawV2Widget(img, data, time.Now(), widget)
		return len(glyphSet(img))
	}
	binding := func(missing *string) *Binding {
		return &Binding{Provider: "external", Field: "tok", Format: "%.0f tok/s", Missing: missing}
	}
	for _, kind := range []string{"text", "value"} {
		dash := ink(Widget{Type: kind, Binding: binding(nil)}, nil)
		if dash == 0 {
			t.Fatalf("%s: no dash for a missing reading", kind)
		}
		if got := ink(Widget{Type: kind, Binding: binding(&nothing)}, nil); got != 0 {
			t.Errorf("%s: missing \"\" drew %d pixels", kind, got)
		}
		if got := ink(Widget{Type: kind, Binding: binding(&word)}, nil); got == 0 || got == dash {
			t.Errorf("%s: missing %q drew %d pixels, the dash %d", kind, word, got, dash)
		}
		// A value that is there, zero included, is shown.
		if got := ink(Widget{Type: kind, Binding: binding(&nothing)}, ext(map[string]interface{}{"tok": 0.0})); got == 0 {
			t.Errorf("%s: zero drew nothing", kind)
		}
	}
	template := Widget{Type: "text", Text: "{n}", Bindings: map[string]Binding{"n": *binding(&nothing)}}
	if got := ink(template, nil); got != 0 {
		t.Errorf("template: missing \"\" drew %d pixels", got)
	}
}

func BenchmarkRing(b *testing.B) {
	segment := func(field string) Binding { return Binding{Provider: "external", Field: field, Max: 100} }
	theme := ringTheme(Widget{
		Binding:         &Binding{Provider: "external", Field: "left", Max: 100},
		MarkerBinding:   &Binding{Provider: "external", Field: "pace"},
		SegmentBindings: []Binding{segment("a1"), segment("a2"), segment("a3")},
	})
	r := New(theme, 100, 100)
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	data := ext(map[string]interface{}{"left": 68.0, "pace": 37.0, "a1": 90.0, "a2": 100.0, "a3": 100.0})
	now := time.Now()
	b.Run("kept", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			r.drawV2Widget(img, data, now, theme.Widgets[0])
		}
	})
	b.Run("drawn", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			clear(r.ringPictures)
			r.drawV2Widget(img, data, now, theme.Widgets[0])
		}
	})
}
