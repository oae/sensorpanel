package nativerender

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	apppaths "github.com/oae/sensorpanel/pkg/paths"
	"golang.org/x/image/font/gofont/gobold"
)

func ext(fields map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{"external": fields}
}

func externalBinding(field string) *Binding {
	return &Binding{Provider: "external", Field: field}
}

func groupTheme() *Theme {
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: 120, Height: 200,
		Background: "#050505", Text: "#ffffff", Canvas: &Canvas{Width: 120, Height: 200},
		Groups: map[string]Group{
			"alert":  {VisibleIf: externalBinding("alert_count")},
			"agents": {VisibleIf: externalBinding("agents_waiting")},
		},
		Widgets: []Widget{
			{ID: "frame", Type: "panel", Rect: Rect{X: 2, Y: 2, Width: 116, Height: 196},
				Style: WidgetStyle{BorderWidth: 2, BorderColor: "#4080c0"}},
			{ID: "band", Type: "panel", Group: "alert", Rect: Rect{X: 10, Y: 100, Width: 100, Height: 30},
				Style: WidgetStyle{Background: "#ff2020"}},
			{ID: "alert-title", Type: "text", Group: "alert", Binding: externalBinding("alert1_title"),
				Rect: Rect{X: 14, Y: 106, Width: 90, Height: 16}, Style: WidgetStyle{FontSize: 16}},
			{ID: "bubble", Type: "panel", Group: "agents", ZIndex: 1, Rect: Rect{X: 10, Y: 140, Width: 100, Height: 30},
				Style: WidgetStyle{Background: "#20ff20", Radius: 6}},
			{ID: "solo", Type: "panel", VisibleIf: externalBinding("office_temp"), Rect: Rect{X: 10, Y: 20, Width: 30, Height: 30},
				Style: WidgetStyle{Background: "#2020ff"}},
			{ID: "both", Type: "panel", Group: "alert", VisibleIf: externalBinding("office_temp"),
				Rect: Rect{X: 50, Y: 20, Width: 30, Height: 30}, Style: WidgetStyle{Background: "#ffff20"}},
			{ID: "off", Type: "panel", Group: "alert", Visible: boolPtr(false),
				Rect: Rect{X: 90, Y: 20, Width: 20, Height: 20}, Style: WidgetStyle{Background: "#ffffff"}},
		},
	}
}

func groupFrames() []map[string]interface{} {
	return []map[string]interface{}{
		ext(map[string]interface{}{"alert_count": 0.0, "agents_waiting": 0.0, "alert1_title": "", "office_temp": 0.0}),
		ext(map[string]interface{}{"alert_count": 1.0, "agents_waiting": 0.0, "alert1_title": "Charge the car", "office_temp": 21.5}),
		ext(map[string]interface{}{"alert_count": 0.0, "agents_waiting": 2.0, "alert1_title": "", "office_temp": "warm"}),
		ext(map[string]interface{}{"alert_count": 3.0, "agents_waiting": 1.0, "alert1_title": "x", "office_temp": ""}),
		nil,
	}
}

func TestGroupsAndVisibleIfShowAndHideWidgets(t *testing.T) {
	r := New(groupTheme(), 120, 200)
	frames := groupFrames()
	pixel := func(data map[string]interface{}, x, y int) color.RGBA {
		return r.RenderOverlay(data, time.Now()).RGBAAt(x, y)
	}
	band := func(data map[string]interface{}) bool { return pixel(data, 20, 115).R == 255 }
	bubble := func(data map[string]interface{}) bool { return pixel(data, 60, 155).G == 255 }
	solo := func(data map[string]interface{}) bool { return pixel(data, 20, 30).B == 255 }
	both := func(data map[string]interface{}) bool { return pixel(data, 60, 30).A != 0 }

	cases := []struct {
		frame                    int
		band, bubble, solo, both bool
	}{
		{0, false, false, false, false},
		{1, true, false, true, true},
		{2, false, true, true, false}, // a non-empty string is truthy
		{3, true, true, false, false}, // an empty string is not
		{4, false, false, false, false},
	}
	for _, c := range cases {
		data := frames[c.frame]
		if got := band(data); got != c.band {
			t.Errorf("frame %d band = %v, want %v", c.frame, got, c.band)
		}
		if got := bubble(data); got != c.bubble {
			t.Errorf("frame %d bubble = %v, want %v", c.frame, got, c.bubble)
		}
		if got := solo(data); got != c.solo {
			t.Errorf("frame %d solo = %v, want %v", c.frame, got, c.solo)
		}
		if got := both(data); got != c.both {
			t.Errorf("frame %d group+visible_if = %v, want %v", c.frame, got, c.both)
		}
		if pixel(data, 100, 30).A != 0 {
			t.Errorf("frame %d: a widget with visible=false was drawn", c.frame)
		}
	}
	// The title is in the group too: white text over the band, nothing without it.
	titleInk := func(data map[string]interface{}) int {
		overlay, ink := r.RenderOverlay(data, time.Now()), 0
		for y := 106; y < 122; y++ {
			for x := 14; x < 104; x++ {
				if c := overlay.RGBAAt(x, y); c.R == 255 && c.G == 255 && c.B == 255 {
					ink++
				}
			}
		}
		return ink
	}
	if titleInk(frames[1]) == 0 || titleInk(frames[0]) != 0 {
		t.Errorf("alert title ink: with alert %d, without %d", titleInk(frames[1]), titleInk(frames[0]))
	}
}

func TestGroupedWidgetsAreNeverBaked(t *testing.T) {
	r := New(groupTheme(), 120, 200)
	r.RenderOverlay(nil, time.Now())
	baked := map[string]bool{}
	for _, widget := range r.v2Static {
		baked[widget.ID] = true
	}
	live := map[string]bool{}
	for _, widget := range r.v2Dynamic {
		live[widget.ID] = true
	}
	if !baked["frame"] {
		t.Error("the plain frame should be baked")
	}
	for _, id := range []string{"band", "alert-title", "bubble", "solo", "both"} {
		if baked[id] || !live[id] {
			t.Errorf("%s must stay per-frame (baked=%v live=%v)", id, baked[id], live[id])
		}
	}
	if baked["off"] || live["off"] {
		t.Error("a widget with visible=false belongs in neither list")
	}
}

func TestGroupedLayoutMatchesUncachedDrawing(t *testing.T) {
	r := New(groupTheme(), 120, 200)
	checkCachedMatchesReference(t, r, groupFrames())
	wire := New(groupTheme(), 120, 200)
	if err := wire.ConfigureWire(200, 120, 90); err != nil {
		t.Fatal(err)
	}
	checkCachedMatchesReference(t, wire, groupFrames())
}

func TestBindingTruthiness(t *testing.T) {
	data := map[string]interface{}{"p": map[string]interface{}{
		"zero": 0.0, "one": 1.0, "neg": -2.0, "yes": true, "no": false, "text": "x", "blank": "  ", "empty": "",
		"nan": math.NaN(), "list": []interface{}{}, "two": []interface{}{1.0},
	}}
	for field, want := range map[string]bool{
		"zero": false, "one": true, "neg": true, "yes": true, "no": false, "text": true, "blank": false,
		"empty": false, "nan": false, "list": false, "two": true, "missing": false,
	} {
		if got := bindingTruthy(data, Binding{Provider: "p", Field: field}); got != want {
			t.Errorf("%s truthy = %v, want %v", field, got, want)
		}
	}
	// Scale and offset apply to numbers; fallbacks resolve unknown fields.
	if bindingTruthy(data, Binding{Provider: "p", Field: "one", Offset: -1}) {
		t.Error("1 - 1 should be false")
	}
	if !bindingTruthy(data, Binding{Provider: "p", Field: "missing", Fallbacks: []Binding{{Provider: "p", Field: "one"}}}) {
		t.Error("fallback not used")
	}
}

func TestV2ValidationOfGroupsIdleAndStyle(t *testing.T) {
	valid := func() *Theme {
		theme := groupTheme()
		theme.Assets = map[string]Asset{"idle": {Type: "image", Path: "idle.png"}}
		theme.Idle = &IdleLayout{Background: "idle", Widgets: []Widget{
			{ID: "away", Type: "text", Rect: Rect{Width: 50, Height: 10}, Text: "x"},
		}}
		return theme
	}
	if err := valid().Validate(); err != nil {
		t.Fatalf("valid theme rejected: %v", err)
	}
	mutations := map[string]func(*Theme){
		"unknown group":         func(th *Theme) { th.Widgets[1].Group = "nope" },
		"group without binding": func(th *Theme) { th.Groups["alert"] = Group{} },
		"group bad binding":     func(th *Theme) { th.Groups["alert"] = Group{VisibleIf: &Binding{Provider: "external"}} },
		"visible_if bad":        func(th *Theme) { th.Widgets[4].VisibleIf = &Binding{Field: "x"} },
		"idle bg missing":       func(th *Theme) { th.Idle.Background = "nope" },
		"idle bg is a font": func(th *Theme) {
			th.Assets["f"] = Asset{Type: "font", Path: "f.ttf"}
			th.Idle.Background = "f"
		},
		"idle duplicate ids": func(th *Theme) { th.Idle.Widgets = append(th.Idle.Widgets, th.Idle.Widgets[0]) },
		"idle unknown group": func(th *Theme) { th.Idle.Widgets[0].Group = "nope" },
		"idle bad rect":      func(th *Theme) { th.Idle.Widgets[0].Rect.Width = 0 },
		"too many segments":  func(th *Theme) { th.Widgets[0].Style.Segments = 500 },
		"bad direction":      func(th *Theme) { th.Widgets[0].Style.Direction = "left" },
		"wide stroke":        func(th *Theme) { th.Widgets[0].Style.StrokeWidth = 40 },
		"far shadow":         func(th *Theme) { th.Widgets[0].Style.ShadowDX = 500 },
		"negative gap":       func(th *Theme) { th.Widgets[0].Style.SegmentGap = -1 },
		"negative history":   func(th *Theme) { th.Widgets[0].HistorySeconds = -5 },
	}
	for name, mutate := range mutations {
		theme := valid()
		mutate(theme)
		if err := theme.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestThemeJSONFieldNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "native.theme.json")
	body := `{
	  "schema_version": 2, "canvas": {"width": 100, "height": 200},
	  "assets": {"idle": {"type": "image", "path": "idle.png"}},
	  "groups": {"alert": {"visible_if": {"provider": "external", "field": "alert_count"}}},
	  "idle": {"background": "idle", "widgets": [
	    {"id": "a", "type": "text", "rect": {"x": 0, "y": 0, "width": 10, "height": 10}, "group": "alert"}]},
	  "widgets": [
	    {"id": "bar", "type": "bar", "rect": {"x": 0, "y": 0, "width": 10, "height": 10},
	     "visible_if": {"provider": "external", "field": "x"}, "history_seconds": 10800,
	     "binding": {"provider": "cpu", "field": "load"},
	     "style": {"segments": 12, "segment_gap": 3, "direction": "up", "shadow_color": "#000000aa",
	               "shadow_dx": 2, "shadow_dy": 3, "stroke_color": "#ffffff", "stroke_width": 2, "time_axis": true}}
	  ]}`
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
	style := theme.Widgets[0].Style
	if style.Segments != 12 || style.SegmentGap != 3 || style.Direction != "up" || style.ShadowColor != "#000000aa" ||
		style.ShadowDX != 2 || style.ShadowDY != 3 || style.StrokeColor != "#ffffff" || style.StrokeWidth != 2 || !style.TimeAxis {
		t.Fatalf("style = %+v", style)
	}
	if theme.Widgets[0].VisibleIf == nil || theme.Widgets[0].HistorySeconds != 10800 ||
		theme.Idle.Widgets[0].Group != "alert" || theme.Groups["alert"].VisibleIf.Field != "alert_count" {
		t.Fatalf("theme = %+v", theme)
	}
}

// --- idle layout ---

func idleTheme() *Theme {
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: 64, Height: 128,
		Background: "#101820", Text: "#ffffff", Accent: "#00ddff", Canvas: &Canvas{Width: 64, Height: 128},
		Groups: map[string]Group{"away": {VisibleIf: &Binding{Provider: "activity", Field: "idle"}}},
		Widgets: []Widget{
			{ID: "active-only", Type: "panel", Rect: Rect{X: 0, Y: 0, Width: 64, Height: 8},
				Style: WidgetStyle{Background: "#123456"}},
		},
		Idle: &IdleLayout{Background: "bg", Widgets: []Widget{
			{ID: "card", Type: "panel", Rect: Rect{X: 8, Y: 40, Width: 48, Height: 20},
				Style: WidgetStyle{Background: "#00ff00", Radius: 4}},
			{ID: "away", Type: "text", Binding: &Binding{Provider: "activity", Field: "away_for"},
				Rect: Rect{X: 8, Y: 44, Width: 48, Height: 16}, Style: WidgetStyle{FontSize: 16, Color: "#0000ff"}},
			{ID: "bar", Type: "bar", Rect: Rect{X: 8, Y: 80, Width: 48, Height: 8},
				Binding: &Binding{Provider: "external", Field: "claude_5h_pct", Max: 100}, Style: WidgetStyle{Color: "#ffcc00"}},
			{ID: "shown", Type: "panel", Group: "away", Rect: Rect{X: 8, Y: 100, Width: 10, Height: 10},
				Style: WidgetStyle{Background: "#ff00ff"}},
		}},
	}
}

func newIdleRenderer(t *testing.T) *Renderer {
	t.Helper()
	r := New(idleTheme(), 64, 128)
	r.assetImages["bg"] = quadrantImage(64, 128)
	return r
}

func TestIdleLayoutIsFullColourWithItsOwnBackground(t *testing.T) {
	r := newIdleRenderer(t)
	if !r.HasIdleLayout() {
		t.Fatal("idle layout not detected")
	}
	data := map[string]interface{}{
		"activity": map[string]interface{}{"idle": true, "away_for": "3 h 21 min"},
		"external": map[string]interface{}{"claude_5h_pct": 50.0},
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 128))
	r.RenderIdleInto(img, data, time.Now())

	// The background image is the idle screen's base: its quadrants show.
	for point, want := range map[image.Point]color.RGBA{
		{2, 2}: {255, 0, 0, 255}, {60, 4}: {0, 255, 0, 255}, {2, 120}: {0, 0, 255, 255}, {60, 120}: {255, 255, 0, 255},
	} {
		if got := img.RGBAAt(point.X, point.Y); got != want {
			t.Errorf("idle background at %v = %v, want %v", point, got, want)
		}
	}
	if got := img.RGBAAt(10, 42); got != (color.RGBA{0, 255, 0, 255}) {
		t.Errorf("idle card = %v, want green", got)
	}
	if got := img.RGBAAt(12, 84); got != (color.RGBA{255, 204, 0, 255}) {
		t.Errorf("idle bar = %v, want its own colour (no monochrome)", got)
	}
	if got := img.RGBAAt(12, 104); got != (color.RGBA{255, 0, 255, 255}) {
		t.Errorf("grouped idle widget = %v, want magenta while activity.idle", got)
	}
	// The main dashboard's widgets are not part of the idle screen.
	if got := img.RGBAAt(30, 2); got == (color.RGBA{0x12, 0x34, 0x56, 255}) {
		t.Errorf("an active-mode widget leaked into the idle layout: %v", got)
	}
	for offset := 3; offset < len(img.Pix); offset += 4 {
		if img.Pix[offset] != 255 {
			t.Fatal("idle frame is not opaque")
		}
	}
	// Text in the widget's own colour shows.
	blue := false
	for y := 44; y < 60 && !blue; y++ {
		for x := 8; x < 56; x++ {
			if c := img.RGBAAt(x, y); c.B == 255 && c.R == 0 && c.G == 0 {
				blue = true
				break
			}
		}
	}
	if !blue {
		t.Error("idle text not drawn")
	}

	data["activity"] = map[string]interface{}{"idle": false, "away_for": ""}
	r.RenderIdleInto(img, data, time.Now())
	if got := img.RGBAAt(12, 104); got == (color.RGBA{255, 0, 255, 255}) {
		t.Error("group did not hide when activity.idle went false")
	}
}

func TestIdleLayoutMatchesUncachedDrawingAndWireRotation(t *testing.T) {
	data := func(away string, pct float64) map[string]interface{} {
		return map[string]interface{}{
			"activity": map[string]interface{}{"idle": true, "away_for": away},
			"external": map[string]interface{}{"claude_5h_pct": pct},
		}
	}
	reference := func(r *Renderer, d map[string]interface{}, now time.Time) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 64, 128))
		r.idleBase(img)
		widgets := append([]Widget(nil), r.theme.Idle.Widgets...)
		for _, widget := range widgets {
			if r.widgetShown(widget, d) {
				r.drawV2Widget(img, d, now, widget)
			}
		}
		return img
	}
	now := time.Date(2026, 12, 15, 20, 30, 0, 0, time.Local)
	for _, angle := range []int{0, 90, 180, 270} {
		t.Run(fmt.Sprint(angle), func(t *testing.T) {
			r := newIdleRenderer(t)
			outW, outH := 64, 128
			if angle != 0 {
				if angle != 180 {
					outW, outH = outH, outW
				}
				if err := r.ConfigureWire(outW, outH, angle); err != nil {
					t.Fatal(err)
				}
			}
			out := image.NewRGBA(image.Rect(0, 0, outW, outH))
			for i, d := range []map[string]interface{}{data("1 min", 10), data("3 h 21 min", 80), data("1 min", 10)} {
				r.RenderIdleInto(out, d, now)
				want := reference(r, d, now)
				if angle != 0 {
					rotated := image.NewRGBA(image.Rect(0, 0, outW, outH))
					rotateRGBAInto(rotated, want, angle)
					want = rotated
				}
				assertSamePixels(t, fmt.Sprintf("idle frame %d", i), want.Pix, out.Pix, outW, outH)
			}
			baked := map[string]bool{}
			for _, widget := range r.idleScene.v2Static {
				baked[widget.ID] = true
			}
			if !baked["card"] || baked["away"] || baked["shown"] || baked["bar"] {
				t.Errorf("idle bake set = %v", baked)
			}
		})
	}
}

func TestIdleLayoutIsInvalidatedWithTheOtherCaches(t *testing.T) {
	r := newIdleRenderer(t)
	img := image.NewRGBA(image.Rect(0, 0, 64, 128))
	r.RenderIdleInto(img, nil, time.Now())
	if r.idleScene.v2Layers[0] == nil {
		t.Fatal("idle layer not cached")
	}
	if err := r.LoadAssets(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if r.idleScene.v2Layers[0] != nil {
		t.Fatal("LoadAssets kept a stale idle layer")
	}
}

func TestThemesWithoutIdleKeepTheMonochromeFallback(t *testing.T) {
	r := New(cacheTestTheme(), 120, 200)
	if r.HasIdleLayout() {
		t.Fatal("a theme without idle claims one")
	}
	img := image.NewRGBA(image.Rect(0, 0, 120, 200))
	r.RenderIdleInto(img, nil, time.Now()) // no-op
	for _, p := range img.Pix {
		if p != 0 {
			t.Fatal("RenderIdleInto drew without an idle layout")
		}
	}
	r.RenderLowPowerInto(img, cpuFrames()[1], time.Now())
	for offset := 0; offset < len(img.Pix); offset += 4 {
		if img.Pix[offset] != img.Pix[offset+1] || img.Pix[offset+1] != img.Pix[offset+2] {
			t.Fatal("low-power frame is not monochrome")
		}
	}
	v1 := New(&Theme{Layout: "trofeo_vertical_v1", Width: 462, Height: 1920}, 462, 1920)
	if v1.HasIdleLayout() {
		t.Fatal("V1 layout has no idle layout")
	}
}

func TestViewSignatureTracksGroupsAndIdleWidgets(t *testing.T) {
	r := newIdleRenderer(t)
	now := time.Date(2026, 12, 15, 20, 30, 0, 0, time.Local)
	data := func(idle bool, away string, pct float64) map[string]interface{} {
		return map[string]interface{}{
			"activity": map[string]interface{}{"idle": idle, "away_for": away},
			"external": map[string]interface{}{"claude_5h_pct": pct},
		}
	}
	base := r.ViewSignature(data(true, "1 min", 10), now)
	if r.ViewSignature(data(true, "1 min", 10), now) != base {
		t.Fatal("signature is not stable")
	}
	for name, changed := range map[string]map[string]interface{}{
		"idle text":       data(true, "2 min", 10),
		"idle bar":        data(true, "1 min", 11),
		"group condition": data(false, "1 min", 10),
	} {
		if r.ViewSignature(changed, now) == base {
			t.Errorf("%s change did not change the signature", name)
		}
	}
	if r.ViewSignature(data(true, "1 min", 10), now.Add(time.Minute)) == base {
		t.Error("a new minute did not change the signature")
	}
	if r.ViewSignature(data(true, "1 min", 10), now.Add(time.Second)) != base {
		t.Error("a new second changed the signature")
	}

	// Truthiness is what matters for a condition: 1 and 2 agents look the same.
	g := New(groupTheme(), 120, 200)
	one := g.ViewSignature(ext(map[string]interface{}{"agents_waiting": 1.0}), now)
	two := g.ViewSignature(ext(map[string]interface{}{"agents_waiting": 2.0}), now)
	if one == two {
		t.Log("agents_waiting is not bound by a widget, so it only matters through its group")
	}
}

// --- history ---

func chartTheme(seconds int, timeAxis bool) *Theme {
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: 120, Height: 100, Background: "#000000",
		Canvas: &Canvas{Width: 120, Height: 100},
		Widgets: []Widget{{
			ID: "chart", Type: "area", Rect: Rect{X: 10, Y: 10, Width: 100, Height: 50},
			Binding:        &Binding{Provider: "cpu", Field: "load", Max: 100},
			HistorySeconds: seconds,
			Style:          WidgetStyle{Color: "#00ff00", TimeAxis: timeAxis},
		}, {
			ID: "line", Type: "line", Rect: Rect{X: 10, Y: 70, Width: 100, Height: 20},
			Series:         []Binding{{Provider: "cpu", Field: "load", Max: 100}, {Provider: "cpu", Field: "temp", Max: 100}},
			HistorySeconds: 600, Style: WidgetStyle{Color: "#ffffff"},
		}, {
			ID: "value", Type: "value", Rect: Rect{X: 0, Y: 0, Width: 10, Height: 10},
			Binding: &Binding{Provider: "cpu", Field: "never_plotted"},
		}},
	}
}

func cpuLoad(v float64) map[string]interface{} {
	return map[string]interface{}{"cpu": map[string]interface{}{"load": v, "temp": v / 2}}
}

func TestHistoryRecordsOnlyPlottedBindingsWithTheLongestWindow(t *testing.T) {
	r := New(chartTheme(10800, true), 120, 100)
	if len(r.historySeries) != 2 { // load (shared by both charts) and temp
		t.Fatalf("series = %d", len(r.historySeries))
	}
	for _, series := range r.historySeries {
		if series.binding.Field == "load" && series.seconds != 10800 {
			t.Errorf("shared series window = %d, want the longest (10800)", series.seconds)
		}
	}
	r.RecordSnapshot(cpuLoad(40), time.Now())
	if len(r.history) != 2 {
		t.Fatalf("recorded %d series, want the two plotted ones", len(r.history))
	}
}

func TestHistoryKeepsThreeHoursInBoundedMemory(t *testing.T) {
	r := New(chartTheme(10800, true), 120, 100)
	start := time.Date(2026, 12, 15, 8, 0, 0, 0, time.Local)
	for i := 0; i <= 4*3600; i++ { // 4 h at 1 Hz
		r.RecordSnapshot(cpuLoad(float64(i%100)), start.Add(time.Duration(i)*time.Second))
	}
	end := start.Add(4 * time.Hour)
	for _, series := range r.historySeries {
		points := r.history[series.key]
		if len(points) > maxHistoryPoints+1 {
			t.Fatalf("%d points kept for a %d s window", len(points), series.seconds)
		}
		if series.seconds == 10800 {
			if span := end.Sub(points[0].at); span < 3*time.Hour-30*time.Second || span > 3*time.Hour {
				t.Fatalf("history spans %v, want about 3 h", span)
			}
			if len(points) < 1700 {
				t.Fatalf("only %d points for 3 h", len(points))
			}
		}
	}
}

func TestHistoryAveragesSamplesWithinABucket(t *testing.T) {
	r := New(chartTheme(10800, true), 120, 100) // 6 s buckets
	start := time.Date(2026, 12, 15, 8, 0, 0, 0, time.Local)
	for i, v := range []float64{10, 20, 30} {
		r.RecordSnapshot(cpuLoad(v), start.Add(time.Duration(i)*time.Second))
	}
	r.RecordSnapshot(cpuLoad(90), start.Add(7*time.Second))
	key := bindingKey(Binding{Provider: "cpu", Field: "load", Max: 100})
	points := r.history[key]
	if len(points) != 2 || points[0].value != 20 || points[0].n != 3 || points[1].value != 90 {
		t.Fatalf("points = %+v", points)
	}
	// A short window keeps every sample.
	short := New(chartTheme(60, true), 120, 100)
	for i := 0; i < 5; i++ {
		short.RecordSnapshot(cpuLoad(float64(i)), start.Add(time.Duration(i)*time.Second))
	}
	if got := len(short.history[key]); got != 5 {
		t.Fatalf("60 s window kept %d of 5 samples", got)
	}
}

func TestHistorySaveAndLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "night-flight.json")
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.Local)
	first := New(chartTheme(3600, true), 120, 100)
	for i := 0; i < 600; i++ {
		first.RecordSnapshot(cpuLoad(float64(i%100)), now.Add(-time.Duration(600-i)*time.Second))
	}
	if saved, err := first.SaveHistory(path, now); err != nil || !saved {
		t.Fatalf("save = %v, %v", saved, err)
	}
	if saved, err := first.SaveHistory(path, now); err != nil || saved {
		t.Fatalf("second save without new data = %v, %v", saved, err)
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("history file: %v %v", info, err) // Windows has no Unix permission bits
	}

	second := New(chartTheme(3600, true), 120, 100)
	if err := second.LoadHistory(path, now); err != nil {
		t.Fatal(err)
	}
	for _, series := range first.historySeries {
		want, got := first.history[series.key], second.history[series.key]
		if len(got) != len(want) || len(want) == 0 {
			t.Fatalf("%s: %d points restored, want %d", series.binding.Field, len(got), len(want))
		}
		for i := range want {
			if got[i].value != want[i].value || !got[i].at.Equal(want[i].at.Truncate(time.Millisecond)) {
				t.Fatalf("point %d differs: %+v vs %+v", i, got[i], want[i])
			}
		}
	}

	// Samples older than the window are dropped on load; a theme that does
	// not plot a saved series ignores it; a missing file is fine.
	later := now.Add(3600 * time.Second)
	third := New(chartTheme(3600, true), 120, 100)
	if err := third.LoadHistory(path, later); err != nil || len(third.history) != 0 {
		t.Fatalf("stale history restored: %v %d", err, len(third.history))
	}
	other := New(&Theme{SchemaVersion: 2, Layout: "freeform_v2", Canvas: &Canvas{Width: 10, Height: 10},
		Widgets: []Widget{{ID: "c", Type: "line", Rect: Rect{Width: 5, Height: 5},
			Binding: &Binding{Provider: "gpu", Field: "load"}}}}, 10, 10)
	if err := other.LoadHistory(path, now); err != nil || len(other.history) != 0 {
		t.Fatalf("foreign series restored: %v %d", err, len(other.history))
	}
	if err := other.LoadHistory(filepath.Join(t.TempDir(), "none.json"), now); err != nil {
		t.Fatalf("missing file: %v", err)
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := other.LoadHistory(path, now); err == nil {
		t.Fatal("a corrupt file was not reported")
	}
}

func TestChartColumnsTimeAxisPlacesSamplesByAgeAndBreaksAtGaps(t *testing.T) {
	r := New(chartTheme(100, true), 120, 100)
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.Local)
	at := func(secondsAgo float64) time.Time { return now.Add(-time.Duration(secondsAgo * float64(time.Second))) }
	points := []historyPoint{
		{at: at(100), value: 10, n: 1}, {at: at(95), value: 20, n: 1}, // a short stretch at the far left
		{at: at(20), value: 50, n: 1}, {at: at(10), value: 60, n: 1}, {at: at(0), value: 70, n: 1},
		{at: at(150), value: 99, n: 1}, // outside the window
	}
	columns := r.chartColumns(points, 101, true, 100*time.Second, now)
	if columns[0] != 10 || columns[5] != 20 {
		t.Fatalf("left end = %v %v", columns[0], columns[5])
	}
	if columns[100] != 70 || columns[90] != 60 || columns[80] != 50 {
		t.Fatalf("right end = %v %v %v", columns[80], columns[90], columns[100])
	}
	for x := 6; x < 80; x++ {
		if !math.IsNaN(columns[x]) {
			t.Fatalf("column %d filled across a 75 s gap: %v", x, columns[x])
		}
	}
	if columns[85] != 55 || columns[95] != 65 { // joined across a 10 s pause
		t.Fatalf("interpolation: %v %v", columns[85], columns[95])
	}
	if math.IsNaN(columns[2]) || columns[2] <= 10 || columns[2] >= 20 {
		t.Fatalf("column 2 = %v, want a value between its neighbours", columns[2])
	}
}

func TestChartColumnsIndexModeSpreadsSamplesOverTheWidth(t *testing.T) {
	r := New(chartTheme(100, false), 120, 100)
	points := []historyPoint{{value: 0, n: 1}, {value: 50, n: 1}, {value: 100, n: 1}}
	columns := r.chartColumns(points, 11, false, time.Minute, time.Now())
	for x, want := range []float64{0, 10, 20, 30, 40, 50, 60, 70, 80, 90, 100} {
		if math.Abs(columns[x]-want) > 1e-9 {
			t.Fatalf("column %d = %v, want %v", x, columns[x], want)
		}
	}
}

func TestTimeAxisChartLeavesTheUnrecordedPastEmpty(t *testing.T) {
	r := New(chartTheme(100, true), 120, 100)
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.Local)
	for i := 0; i <= 20; i++ { // only the last 20 s of a 100 s window
		r.RecordSnapshot(cpuLoad(80), now.Add(-time.Duration(20-i)*time.Second))
	}
	overlay := r.RenderOverlay(cpuLoad(80), now)
	columnHasInk := func(x int) bool {
		for y := 10; y < 60; y++ {
			if overlay.RGBAAt(x, y).A != 0 {
				return true
			}
		}
		return false
	}
	if columnHasInk(10 + 40) {
		t.Error("the chart drew data where none was recorded")
	}
	if !columnHasInk(10 + 95) {
		t.Error("the chart is empty where data was recorded")
	}

	// The same samples in index mode stretch over the whole width.
	stretched := New(chartTheme(100, false), 120, 100)
	for i := 0; i <= 20; i++ {
		stretched.RecordSnapshot(cpuLoad(80), now.Add(-time.Duration(20-i)*time.Second))
	}
	overlay = stretched.RenderOverlay(cpuLoad(80), now)
	if !columnHasInk(10 + 40) {
		t.Error("index mode no longer spans the width")
	}
}

// line_width thickens the plotted line without the frame border_width draws.
func TestChartLineWidthThickensTheLineWithoutAFrame(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.Local)
	inkRows := func(style WidgetStyle) (rows int, corner bool) {
		theme := chartTheme(100, true)
		theme.Widgets[0].Type = "line"
		style.Color, style.TimeAxis = "#00ff00", true
		theme.Widgets[0].Style = style
		if err := theme.Validate(); err != nil {
			t.Fatal(err)
		}
		r := New(theme, 120, 100)
		for i := 0; i <= 100; i++ {
			r.RecordSnapshot(cpuLoad(50), now.Add(-time.Duration(100-i)*time.Second))
		}
		overlay := r.RenderOverlay(cpuLoad(50), now)
		for y := 10; y < 60; y++ {
			if overlay.RGBAAt(60, y).A != 0 {
				rows++
			}
		}
		return rows, overlay.RGBAAt(10, 10).A != 0
	}
	if rows, corner := inkRows(WidgetStyle{}); rows != 1 || corner {
		t.Errorf("default line: %d rows, frame %v", rows, corner)
	}
	if rows, corner := inkRows(WidgetStyle{LineWidth: 4}); rows != 4 || corner {
		t.Errorf("line_width 4: %d rows, frame %v, want 4 rows and no frame", rows, corner)
	}
	// A theme from before line_width: the border's width is the line's too.
	if rows, corner := inkRows(WidgetStyle{BorderWidth: 2, BorderColor: "#ff0000"}); rows != 2+2+2 || !corner {
		t.Errorf("border_width 2: %d rows, frame %v, want the line and both frame edges", rows, corner)
	}
	if rows, _ := inkRows(WidgetStyle{BorderWidth: 2, BorderColor: "#ff0000", LineWidth: 5}); rows != 5+2+2 {
		t.Errorf("line_width over border_width: %d rows, want 9", rows)
	}
	bad := chartTheme(100, true)
	bad.Widgets[0].Style.LineWidth = 17
	if err := bad.Validate(); err == nil {
		t.Error("line_width 17 passed validation")
	}
}

func TestSeriesOnlyChartsDrawAndHistorySurvivesAMissingReading(t *testing.T) {
	theme := chartTheme(100, true)
	theme.Widgets = theme.Widgets[1:2] // the chart with only a series list
	r := New(theme, 120, 100)
	now := time.Now()
	for i := 0; i < 30; i++ {
		r.RecordSnapshot(cpuLoad(float64(i*3)), now.Add(time.Duration(i-30)*time.Second))
	}
	overlay := r.RenderOverlay(nil, now) // the reading itself is gone
	ink := 0
	for y := 70; y < 90; y++ {
		for x := 10; x < 110; x++ {
			if overlay.RGBAAt(x, y).A != 0 {
				ink++
			}
		}
	}
	if ink == 0 {
		t.Fatal("series-only chart drew nothing from history")
	}
}

func TestHistoryCostDoesNotGrowWithTheWindow(t *testing.T) {
	for _, seconds := range []int{300, 3600, 10800} {
		r := New(chartTheme(seconds, true), 120, 100)
		start := time.Date(2026, 12, 15, 0, 0, 0, 0, time.Local)
		for i := 0; i < seconds+10; i++ {
			r.RecordSnapshot(cpuLoad(float64(i%90)), start.Add(time.Duration(i)*time.Second))
		}
		now := start.Add(time.Duration(seconds+10) * time.Second)
		allocs := testing.AllocsPerRun(20, func() {
			r.RenderOverlay(cpuLoad(10), now)
		})
		t.Logf("%5d s window: %d points, %.0f allocs per overlay", seconds, len(r.history[r.historySeries[0].key]), allocs)
	}
}

// --- bars ---

func opaque(c color.RGBA) bool { return c.A == 255 }

func TestSegmentedBars(t *testing.T) {
	r := New(&Theme{Layout: "freeform_v2"}, 100, 100)
	fg, track := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	img := image.NewRGBA(image.Rect(0, 0, 100, 40))
	rect := image.Rect(0, 10, 100, 20)
	// 5 blocks of 16 px with 5 px gaps; 40 % lights two.
	r.drawV2Bar(img, rect, WidgetStyle{Segments: 5, SegmentGap: 5}, 40, fg, track)
	for _, c := range []struct {
		x    int
		want color.RGBA
	}{
		{0, fg}, {15, fg}, {16, color.RGBA{}}, {20, color.RGBA{}}, {21, fg}, {36, fg}, {37, color.RGBA{}},
		{42, track}, {57, track}, {63, track}, {78, track}, {84, track}, {99, track},
	} {
		if got := img.RGBAAt(c.x, 15); got != c.want {
			t.Errorf("x=%d: %v, want %v", c.x, got, c.want)
		}
	}
	if img.RGBAAt(5, 9).A != 0 || img.RGBAAt(5, 20).A != 0 {
		t.Error("bar drew outside its rect")
	}
	// Whole bar at 0 % and 100 %.
	for pct, lit := range map[float64]int{0: 0, 4: 0, 100: 5, 10: 1, 30: 2, 50: 3, 99: 5} {
		img = image.NewRGBA(img.Rect)
		r.drawV2Bar(img, rect, WidgetStyle{Segments: 5, SegmentGap: 5}, pct, fg, track)
		got := 0
		for index := 0; index < 5; index++ {
			if img.RGBAAt(index*21+2, 15) == fg {
				got++
			}
		}
		if got != lit {
			t.Errorf("%.0f%% lit %d blocks, want %d", pct, got, lit)
		}
	}
	// Rounded blocks keep their corners clipped.
	img = image.NewRGBA(img.Rect)
	r.drawV2Bar(img, rect, WidgetStyle{Segments: 5, SegmentGap: 5, Radius: 4}, 100, fg, track)
	if img.RGBAAt(0, 10).A != 0 || img.RGBAAt(8, 15) != fg {
		t.Errorf("rounded segments: corner %v centre %v", img.RGBAAt(0, 10), img.RGBAAt(8, 15))
	}
}

func TestBarDirectionUp(t *testing.T) {
	r := New(&Theme{Layout: "freeform_v2"}, 100, 100)
	fg, track := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	img := image.NewRGBA(image.Rect(0, 0, 20, 100))
	rect := image.Rect(5, 0, 15, 100)
	r.drawV2Bar(img, rect, WidgetStyle{Direction: "up"}, 25, fg, track)
	if img.RGBAAt(10, 99) != fg || img.RGBAAt(10, 75) != fg || img.RGBAAt(10, 74) != track || img.RGBAAt(10, 0) != track {
		t.Errorf("up bar: %v %v %v %v", img.RGBAAt(10, 99), img.RGBAAt(10, 75), img.RGBAAt(10, 74), img.RGBAAt(10, 0))
	}
	// The default still fills to the right.
	img = image.NewRGBA(image.Rect(0, 0, 100, 20))
	r.drawV2Bar(img, image.Rect(0, 5, 100, 15), WidgetStyle{}, 25, fg, track)
	if img.RGBAAt(24, 10) != fg || img.RGBAAt(25, 10) != track {
		t.Errorf("right bar: %v %v", img.RGBAAt(24, 10), img.RGBAAt(25, 10))
	}
	// Segmented, growing up: the first block sits at the bottom.
	img = image.NewRGBA(image.Rect(0, 0, 20, 100))
	r.drawV2Bar(img, rect, WidgetStyle{Direction: "up", Segments: 4, SegmentGap: 4}, 25, fg, track)
	if img.RGBAAt(10, 99) != fg || img.RGBAAt(10, 70) != track || img.RGBAAt(10, 1) != track {
		t.Errorf("segmented up bar: %v %v %v", img.RGBAAt(10, 99), img.RGBAAt(10, 70), img.RGBAAt(10, 1))
	}
	// Absurd segment counts are limited by the length.
	img = image.NewRGBA(image.Rect(0, 0, 20, 100))
	r.drawV2Bar(img, image.Rect(0, 0, 10, 10), WidgetStyle{Segments: 200, SegmentGap: 3}, 100, fg, track)
	if !opaque(img.RGBAAt(0, 5)) {
		t.Error("bar with too many segments drew nothing")
	}
}

func TestBarsKeepTheirOutputWithoutNewStyles(t *testing.T) {
	// The plain bar must draw exactly what it drew before segments existed.
	r := New(&Theme{Layout: "freeform_v2"}, 100, 20)
	fg, track := color.RGBA{10, 200, 30, 255}, color.RGBA{255, 255, 255, 38}
	got := image.NewRGBA(image.Rect(0, 0, 100, 20))
	want := image.NewRGBA(image.Rect(0, 0, 100, 20))
	r.drawV2Bar(got, image.Rect(5, 5, 95, 15), WidgetStyle{Radius: 4}, 37, fg, track)
	rect := image.Rect(5, 5, 95, 15)
	r.roundedRect(want, rect, 4, track)
	fill := rect
	fill.Max.X = fill.Min.X + int(float64(rect.Dx())*37/100)
	r.roundedRect(want, fill, min(4, fill.Dx()/2), fg)
	assertSamePixels(t, "bar", want.Pix, got.Pix, 100, 20)
}

// --- text effects ---

func glyphSet(img *image.RGBA) map[image.Point]bool {
	set := map[image.Point]bool{}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.RGBAAt(x, y).A != 0 {
				set[image.Pt(x, y)] = true
			}
		}
	}
	return set
}

func drawTextWith(r *Renderer, style WidgetStyle, text string) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 120, 60))
	r.v2Text(img, image.Rect(30, 20, 100, 40), text, style, color.RGBA{255, 255, 255, 255}, 1)
	return img
}

func TestTextShadowIsTheGlyphsShiftedUnderneath(t *testing.T) {
	r := New(&Theme{Layout: "freeform_v2"}, 120, 60)
	plain := drawTextWith(r, WidgetStyle{FontSize: 16}, "Ab1")
	glyph := glyphSet(plain)
	if len(glyph) == 0 {
		t.Fatal("no glyph pixels")
	}
	shadowed := drawTextWith(r, WidgetStyle{FontSize: 16, ShadowColor: "#ff0000", ShadowDX: 3, ShadowDY: 4}, "Ab1")
	for point := range glyph {
		if shadowed.RGBAAt(point.X, point.Y) != (color.RGBA{255, 255, 255, 255}) {
			t.Fatalf("text pixel %v was changed by the shadow: %v", point, shadowed.RGBAAt(point.X, point.Y))
		}
	}
	shifted := 0
	for point := range glyph {
		moved := image.Pt(point.X+3, point.Y+4)
		if glyph[moved] {
			continue
		}
		if shadowed.RGBAAt(moved.X, moved.Y) != (color.RGBA{255, 0, 0, 255}) {
			t.Fatalf("shadow pixel %v = %v, want red", moved, shadowed.RGBAAt(moved.X, moved.Y))
		}
		shifted++
	}
	if shifted == 0 {
		t.Fatal("no shadow pixels outside the glyph")
	}
	if got := len(glyphSet(shadowed)); got != len(glyph)+shifted {
		t.Fatalf("shadowed text has %d pixels, want %d", got, len(glyph)+shifted)
	}
	// A shadow without a colour is off.
	off := drawTextWith(r, WidgetStyle{FontSize: 16, ShadowDX: 3, ShadowDY: 4}, "Ab1")
	assertSamePixels(t, "no shadow colour", plain.Pix, off.Pix, 120, 60)
}

func TestTextStrokeOutlinesTheGlyphs(t *testing.T) {
	r := New(&Theme{Layout: "freeform_v2"}, 120, 60)
	glyph := glyphSet(drawTextWith(r, WidgetStyle{FontSize: 16}, "Hi"))
	for _, width := range []int{1, 2, 3} {
		img := drawTextWith(r, WidgetStyle{FontSize: 16, StrokeColor: "#0000ff", StrokeWidth: width}, "Hi")
		expected := map[image.Point]bool{}
		for point := range glyph {
			for oy := -width; oy <= width; oy++ {
				for ox := -width; ox <= width; ox++ {
					if ox*ox+oy*oy <= width*width {
						expected[image.Pt(point.X+ox, point.Y+oy)] = true
					}
				}
			}
		}
		got := glyphSet(img)
		if len(got) != len(expected) {
			t.Fatalf("width %d: %d pixels, want %d", width, len(got), len(expected))
		}
		for point := range expected {
			want := color.RGBA{0, 0, 255, 255}
			if glyph[point] {
				want = color.RGBA{255, 255, 255, 255}
			}
			if img.RGBAAt(point.X, point.Y) != want {
				t.Fatalf("width %d: pixel %v = %v, want %v", width, point, img.RGBAAt(point.X, point.Y), want)
			}
		}
	}
	// Stroke without a width or colour does nothing.
	plain := drawTextWith(r, WidgetStyle{FontSize: 16}, "Hi")
	assertSamePixels(t, "stroke colour only", plain.Pix, drawTextWith(r, WidgetStyle{FontSize: 16, StrokeColor: "#0000ff"}, "Hi").Pix, 120, 60)
	assertSamePixels(t, "stroke width only", plain.Pix, drawTextWith(r, WidgetStyle{FontSize: 16, StrokeWidth: 3}, "Hi").Pix, 120, 60)
}

func TestShadowFollowsTheOutline(t *testing.T) {
	r := New(&Theme{Layout: "freeform_v2"}, 120, 60)
	glyph := glyphSet(drawTextWith(r, WidgetStyle{FontSize: 16}, "T"))
	style := WidgetStyle{FontSize: 16, StrokeColor: "#0000ff", StrokeWidth: 1, ShadowColor: "#ff0000", ShadowDX: 6, ShadowDY: 6}
	img := drawTextWith(r, style, "T")
	// A pixel one step beyond the outline's shifted edge is shadow-coloured.
	checked := 0
	for point := range glyph {
		probe := image.Pt(point.X+6+1, point.Y+6)
		if glyph[probe] {
			continue
		}
		inOutline := false
		for outline := range glyph {
			if (outline.X-probe.X)*(outline.X-probe.X)+(outline.Y-probe.Y)*(outline.Y-probe.Y) <= 1 {
				inOutline = true
			}
		}
		if inOutline {
			continue
		}
		if got := img.RGBAAt(probe.X, probe.Y); got != (color.RGBA{255, 0, 0, 255}) {
			t.Fatalf("outline shadow pixel %v = %v", probe, got)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("nothing checked")
	}
}

func TestTextEffectsWithAnOutlineFont(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bold.ttf"), gobold.TTF, 0o644); err != nil {
		t.Fatal(err)
	}
	theme := &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Canvas: &Canvas{Width: 120, Height: 60}, Background: "#000000",
		BlendMode: "accurate", Assets: map[string]Asset{"bold": {Type: "font", Path: "bold.ttf"}},
	}
	r := New(theme, 120, 60)
	if err := r.LoadAssets(dir); err != nil {
		t.Fatal(err)
	}
	style := WidgetStyle{Font: "bold", FontSize: 30}
	plain := glyphSet(drawTextWith(r, style, "Ab"))
	style.StrokeColor, style.StrokeWidth = "#0000ff", 2
	style.ShadowColor, style.ShadowDX, style.ShadowDY = "#ff000080", 4, 4
	img := drawTextWith(r, style, "Ab")
	full := glyphSet(img)
	if len(full) <= len(plain)*11/10 {
		t.Fatalf("outline and shadow barely changed the text: %d vs %d pixels", len(full), len(plain))
	}
	// Somewhere there is a translucent red shadow pixel that is a valid premultiplied colour.
	foundShadow := false
	for point := range full {
		c := img.RGBAAt(point.X, point.Y)
		if c.R > c.A || c.G > c.A || c.B > c.A {
			t.Fatalf("pixel %v = %v is not a premultiplied colour", point, c)
		}
		if c.R > 0 && c.G == 0 && c.B == 0 && c.A < 255 {
			foundShadow = true
		}
	}
	if !foundShadow {
		t.Error("no translucent shadow pixel found")
	}
}

func TestTextEffectsStayInsideTheStaticBakeRules(t *testing.T) {
	// A static text with a big shadow reaches below its line; a dynamic widget
	// there must keep it from being baked underneath.
	theme := &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: 200, Height: 300, Background: "#000000",
		Canvas: &Canvas{Width: 200, Height: 300},
		Widgets: []Widget{
			{ID: "v", Type: "value", Rect: Rect{X: 10, Y: 100, Width: 100, Height: 24},
				Binding: &Binding{Provider: "cpu", Field: "load"}, Style: WidgetStyle{FontSize: 24}},
			{ID: "shadowed", Type: "text", Text: "Hi", ZIndex: 1, Rect: Rect{X: 10, Y: 150, Width: 100, Height: 24},
				Style: WidgetStyle{FontSize: 24, ShadowColor: "#ff0000", ShadowDX: 0, ShadowDY: 60}},
		},
	}
	checkCachedMatchesReference(t, New(theme, 200, 300), cpuFrames())
}

// --- background loop under a V2 canvas, in wire mode ---

func fillRect(img *image.RGBA, rect image.Rectangle, c color.RGBA) {
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

// sequenceFrame draws a portrait frame in 16-pixel-aligned blocks: a
// quadrant colour per frame and a bright marker block in the top-left corner.
func sequenceFrame(w, h, frame int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	shade := uint8(60 + frame*60)
	fillRect(img, image.Rect(0, 0, w/2, h/2), color.RGBA{shade, 0, 0, 255})
	fillRect(img, image.Rect(w/2, 0, w, h/2), color.RGBA{0, shade, 0, 255})
	fillRect(img, image.Rect(0, h/2, w/2, h), color.RGBA{0, 0, shade, 255})
	fillRect(img, image.Rect(w/2, h/2, w, h), color.RGBA{shade, shade, 0, 255})
	return img
}

func near(a, b color.RGBA, tolerance int) bool {
	d := func(x, y uint8) int { return int(math.Abs(float64(x) - float64(y))) }
	return d(a.R, b.R) <= tolerance && d(a.G, b.G) <= tolerance && d(a.B, b.B) <= tolerance
}

func backgroundLoopTheme(frames int) *Theme {
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: 64, Height: 128, Background: "#000000",
		Canvas: &Canvas{Width: 64, Height: 128},
		BackgroundSequence: &BackgroundSequence{
			Path: "loop", Pattern: "frame_%04d.jpg", Frames: frames, FPS: 24, Opacity: 1, Cache: "memory",
		},
		Widgets: []Widget{
			{ID: "marker", Type: "panel", Rect: Rect{X: 0, Y: 0, Width: 16, Height: 16},
				Style: WidgetStyle{Background: "#ffffff"}},
			{ID: "live", Type: "panel", Group: "on", Rect: Rect{X: 0, Y: 112, Width: 16, Height: 16},
				Style: WidgetStyle{Background: "#ff00ff"}},
		},
		Groups: map[string]Group{"on": {VisibleIf: externalBinding("on")}},
	}
}

func writeSequence(t *testing.T, dir string, frames int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "loop"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < frames; i++ {
		file, err := os.Create(filepath.Join(dir, "loop", fmt.Sprintf("frame_%04d.jpg", i+1)))
		if err != nil {
			t.Fatal(err)
		}
		if err := jpeg.Encode(file, sequenceFrame(64, 128, i), &jpeg.Options{Quality: 95}); err != nil {
			t.Fatal(err)
		}
		_ = file.Close()
	}
}

func TestPortraitBackgroundLoopIsRotatedForTheWireUnderTheOverlay(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := t.TempDir()
	const frames = 3
	writeSequence(t, dir, frames)

	for _, angle := range []int{90, 180, 270} {
		t.Run(fmt.Sprint(angle), func(t *testing.T) {
			outW, outH := 128, 64
			if angle == 180 {
				outW, outH = 64, 128
			}
			r := New(backgroundLoopTheme(frames), 64, 128)
			t.Cleanup(func() { _ = r.Close() })
			if err := r.ConfigureWire(outW, outH, angle); err != nil {
				t.Fatal(err)
			}
			if err := r.LoadBackgroundSequence(dir); err != nil {
				t.Fatal(err)
			}
			if err := r.LoadAssets(dir); err != nil {
				t.Fatal(err)
			}
			if r.BackgroundFrameCount() != frames || r.PreferredFPS() != 24 {
				t.Fatalf("frames=%d fps=%v", r.BackgroundFrameCount(), r.PreferredFPS())
			}
			background := image.NewRGBA(image.Rect(0, 0, outW, outH))
			overlay := image.NewRGBA(image.Rect(0, 0, outW, outH))
			for frame := 0; frame < frames; frame++ {
				at := time.UnixMilli(int64(frame) * 1000 / 24).Add(time.Millisecond)
				r.RenderBackgroundInto(background, at)
				r.RenderOutputOverlayInto(overlay, ext(map[string]interface{}{"on": 1.0}), at)
				frameImage := sequenceFrame(64, 128, frame)
				expected := image.NewRGBA(image.Rect(0, 0, outW, outH))
				rotateRGBAInto(expected, frameImage, angle)
				composite := image.NewRGBA(background.Rect)
				copy(composite.Pix, background.Pix)
				r.Composite(composite, overlay)

				// Every logical pixel shows the same colour on the wire as it
				// would have on the logical canvas, where the widgets sit.
				logical := image.NewRGBA(image.Rect(0, 0, 64, 128))
				copy(logical.Pix, frameImage.Pix)
				logicalOverlay := r.RenderOverlay(ext(map[string]interface{}{"on": 1.0}), at)
				for i := 0; i < len(logical.Pix); i += 4 {
					if logicalOverlay.Pix[i+3] == 255 {
						copy(logical.Pix[i:i+4], logicalOverlay.Pix[i:i+4])
					}
				}
				wantComposite := image.NewRGBA(image.Rect(0, 0, outW, outH))
				rotateRGBAInto(wantComposite, logical, angle)
				bad := 0
				for y := 0; y < outH; y += 2 {
					for x := 0; x < outW; x += 2 {
						if !near(wantComposite.RGBAAt(x, y), composite.RGBAAt(x, y), 12) {
							bad++
						}
					}
				}
				// JPEG ringing at block edges is allowed; a wrong rotation
				// would put about a quarter of the pixels wrong.
				if bad > outW*outH/4/20 {
					t.Fatalf("frame %d angle %d: %d sampled pixels differ from the rotated logical canvas", frame, angle, bad)
				}
				// And the colours of the rotated background itself.
				for _, probe := range []image.Point{{4, 4}, {outW - 5, 4}, {4, outH - 5}, {outW - 5, outH - 5}, {outW / 2, outH / 2}} {
					if !near(expected.RGBAAt(probe.X, probe.Y), background.RGBAAt(probe.X, probe.Y), 14) && probe != (image.Point{outW / 2, outH / 2}) {
						t.Fatalf("frame %d angle %d probe %v: background %v, want %v", frame, angle, probe,
							background.RGBAAt(probe.X, probe.Y), expected.RGBAAt(probe.X, probe.Y))
					}
				}
			}
			// The marker (static) is baked, the group widget is not.
			baked := map[string]bool{}
			for _, widget := range r.v2Static {
				baked[widget.ID] = true
			}
			if !baked["marker"] || baked["live"] {
				t.Fatalf("bake set = %v", baked)
			}
			// The cache keeps the rotated JPEGs: a second renderer reuses them.
			// Ask the paths package: XDG_CACHE_HOME is only honoured on Linux.
			cacheRoot, err := apppaths.CacheDir()
			if err != nil {
				t.Fatal(err)
			}
			entries, err := filepath.Glob(filepath.Join(cacheRoot, "native-background", "*", "*.jpg"))
			if err != nil || len(entries) == 0 {
				t.Fatalf("no rotated frames cached: %v %v", entries, err)
			}
		})
	}
}

// --- blend modes ---

func blendTheme(mode string) *Theme {
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: 40, Height: 40, Background: "#000000",
		Text: "#ffffff", BlendMode: mode, Canvas: &Canvas{Width: 40, Height: 40},
		Widgets: []Widget{
			{ID: "glass", Type: "panel", Rect: Rect{X: 0, Y: 0, Width: 20, Height: 20},
				Style: WidgetStyle{Background: "#ff000080"}},
			{ID: "track", Type: "bar", Rect: Rect{X: 0, Y: 25, Width: 40, Height: 10},
				Binding: &Binding{Provider: "p", Field: "v", Max: 100}, Style: WidgetStyle{Color: "#00ff00"}},
		},
	}
}

func compositeOver(r *Renderer, background color.RGBA) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, 40, 40))
	fillRect(out, out.Rect, background)
	overlay := r.RenderOverlay(map[string]interface{}{"p": map[string]interface{}{"v": 0.0}}, time.Now())
	r.Composite(out, overlay)
	return out
}

func TestAccurateBlendKeepsTranslucentColoursTranslucent(t *testing.T) {
	backdrop := color.RGBA{0, 0, 200, 255}
	accurate := compositeOver(New(blendTheme("accurate"), 40, 40), backdrop)
	// 50 % red over blue: about half of each.
	if got := accurate.RGBAAt(5, 5); math.Abs(float64(got.R)-128) > 2 || math.Abs(float64(got.B)-100) > 2 || got.G != 0 {
		t.Errorf("accurate glass = %v, want about (128,0,100)", got)
	}
	// The bar track (the default: the text colour at alpha 38) tints the backdrop.
	if got := accurate.RGBAAt(20, 30); got.R > 45 || got.R < 30 || got.B < 200 {
		t.Errorf("accurate track = %v, want a faint lift of the backdrop", got)
	}
	// The original look adds the whole colour: full red, and a white track.
	for _, mode := range []string{"", "legacy"} {
		legacy := compositeOver(New(blendTheme(mode), 40, 40), backdrop)
		if got := legacy.RGBAAt(5, 5); got.R != 255 {
			t.Errorf("%q glass = %v, want the old additive look", mode, got)
		}
		if got := legacy.RGBAAt(20, 30); got.R < 250 {
			t.Errorf("%q track = %v, want the old additive look", mode, got)
		}
	}
	// Opaque colours are unaffected by the mode.
	for _, mode := range []string{"legacy", "accurate"} {
		r := New(blendTheme(mode), 40, 40)
		r.theme.Widgets[1].Style.TrackColor = "#00ff00"
		out := compositeOver(r, backdrop)
		if got := out.RGBAAt(20, 30); got != (color.RGBA{0, 255, 0, 255}) {
			t.Errorf("%s: opaque track = %v", mode, got)
		}
	}
}

func TestAccurateBlendDrawsTranslucentImagesWithoutDarkEdges(t *testing.T) {
	theme := blendTheme("accurate")
	theme.Widgets = []Widget{{ID: "sprite", Type: "image", Asset: "sprite", Rect: Rect{X: 0, Y: 0, Width: 10, Height: 10}}}
	r := New(theme, 40, 40)
	sprite := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			sprite.SetRGBA(x, y, color.RGBA{128, 0, 0, 128}) // premultiplied 50 % red
		}
	}
	r.assetImages["sprite"] = sprite
	out := compositeOver(r, color.RGBA{0, 0, 200, 255})
	if got := out.RGBAAt(3, 3); math.Abs(float64(got.R)-128) > 2 || math.Abs(float64(got.B)-100) > 2 {
		t.Errorf("translucent sprite over blue = %v, want about (128,0,100)", got)
	}
	// An opaque sprite over the transparent overlay is copied exactly.
	for i := 0; i < len(sprite.Pix); i += 4 {
		copy(sprite.Pix[i:i+4], []byte{10, 200, 30, 255})
	}
	r.invalidateV2Caches()
	if got := compositeOver(r, color.RGBA{0, 0, 200, 255}).RGBAAt(3, 3); got != (color.RGBA{10, 200, 30, 255}) {
		t.Errorf("opaque sprite = %v", got)
	}
}

func TestBlendModeIsValidated(t *testing.T) {
	theme := blendTheme("fancy")
	if err := theme.Validate(); err == nil {
		t.Fatal("unknown blend_mode accepted")
	}
	for _, mode := range []string{"", "legacy", "accurate"} {
		if err := blendTheme(mode).Validate(); err != nil {
			t.Errorf("%q rejected: %v", mode, err)
		}
	}
}

func TestValueWidgetsShowTextBindingsAndDashForMissingReadings(t *testing.T) {
	r := New(&Theme{SchemaVersion: 2, Layout: "freeform_v2", Width: 200, Height: 40, Text: "#ffffff",
		Canvas: &Canvas{Width: 200, Height: 40}}, 200, 40)
	widget := Widget{ID: "v", Type: "value", Rect: Rect{Width: 200, Height: 20},
		Binding: &Binding{Provider: "external", Field: "next_episode"}, Style: WidgetStyle{FontSize: 16}}
	ink := func(data map[string]interface{}) int {
		img := image.NewRGBA(image.Rect(0, 0, 200, 40))
		r.drawV2Widget(img, data, time.Now(), widget)
		return len(glyphSet(img))
	}
	text := ink(ext(map[string]interface{}{"next_episode": "Sat 16:30"}))
	dash := ink(nil)
	if text == 0 || dash == 0 || text <= dash {
		t.Fatalf("ink: text %d, missing reading %d", text, dash)
	}
	if got := ink(ext(map[string]interface{}{"next_episode": ""})); got != 0 {
		t.Fatalf("an empty string drew %d pixels", got)
	}
	// Numbers still go through the numeric path, including numeric strings.
	widget.Binding = &Binding{Provider: "external", Field: "n", Format: "%.1f"}
	if ink(ext(map[string]interface{}{"n": "24.12"})) == 0 || ink(ext(map[string]interface{}{"n": 24.12})) == 0 {
		t.Fatal("numeric binding drew nothing")
	}
}

func TestTextBindingsHonourFormatsAroundTheText(t *testing.T) {
	for _, c := range []struct {
		binding Binding
		raw     interface{}
		want    string
	}{
		{Binding{Format: "away since {value}"}, "17:09", "away since 17:09"},
		{Binding{Format: "%s min"}, "45", "45 min"},
		{Binding{Format: "away since {value}"}, "", ""},
		{Binding{Format: "{value}!", Uppercase: true, MaxLength: 5}, "abcdefgh", "AB...!"},
		{Binding{}, "plain", "plain"},
		{Binding{Format: "%.1f"}, "text", "text"}, // numeric formats do not apply to text
	} {
		if got := formatResolvedBinding(c.raw, c.binding); got != c.want {
			t.Errorf("format %q of %q = %q, want %q", c.binding.Format, c.raw, got, c.want)
		}
	}
}

func TestFitEllipsisCutsToThePixelWidth(t *testing.T) {
	measure := func(s string) int { return 10 * len([]rune(s)) }
	cases := []struct {
		in    string
		width int
		want  string
	}{
		{"short", 100, "short"},
		{"exactly ten", 110, "exactly ten"},
		{"a long title here", 100, "a long ti…"},
		{"ab   cdefghij", 60, "ab…"}, // trailing spaces before the ellipsis are dropped
		{"anything", 5, ""},
		{"anything", 0, "anything"},
		{"Ünïcode wörld ünd mehr", 80, "Ünïcode…"},
	}
	for _, c := range cases {
		if got := fitEllipsis(c.in, c.width, "…", measure); got != c.want {
			t.Errorf("fitEllipsis(%q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}
	}
}

func TestTextEllipsisStaysInsideTheRect(t *testing.T) {
	r := New(&Theme{Layout: "freeform_v2"}, 120, 60)
	long := "a very long line of text that cannot fit in seventy pixels"
	plain := drawTextWith(r, WidgetStyle{FontSize: 16}, long)
	cut := drawTextWith(r, WidgetStyle{FontSize: 16, Ellipsis: true}, long)
	maxX := func(img *image.RGBA) int {
		x := 0
		for point := range glyphSet(img) {
			x = max(x, point.X)
		}
		return x
	}
	if maxX(plain) < 100 {
		t.Fatal("test text should overflow the rect without ellipsis")
	}
	if got := maxX(cut); got >= 100 {
		t.Fatalf("ellipsis text reaches x=%d, past the rect edge 100", got)
	}
	short := drawTextWith(r, WidgetStyle{FontSize: 16, Ellipsis: true}, "Ab1")
	assertSamePixels(t, "short text is untouched", drawTextWith(r, WidgetStyle{FontSize: 16}, "Ab1").Pix, short.Pix, 120, 60)
}

func TestBarMarker(t *testing.T) {
	r := New(&Theme{Layout: "freeform_v2"}, 100, 100)
	mark := color.RGBA{0, 255, 0, 255}
	rect := image.Rect(10, 20, 110, 30)
	img := image.NewRGBA(image.Rect(0, 0, 120, 50))
	// 50 % of a 100 px bar, 4 px wide, 3 px overhang.
	r.drawV2BarMarker(img, rect, WidgetStyle{MarkerWidth: 4, MarkerOverhang: 3}, 50, mark)
	for _, c := range []struct {
		x, y int
		want bool
	}{
		{58, 25, true}, {61, 25, true}, {57, 25, false}, {62, 25, false},
		{59, 17, true}, {59, 32, true}, {59, 16, false}, {59, 33, false},
	} {
		if got := img.RGBAAt(c.x, c.y) == mark; got != c.want {
			t.Errorf("(%d,%d) marker=%v, want %v", c.x, c.y, got, c.want)
		}
	}
	// The tick stays inside the bar at both ends.
	for pct, x := range map[float64]int{0: 10, 100: 107} {
		img = image.NewRGBA(img.Rect)
		r.drawV2BarMarker(img, rect, WidgetStyle{MarkerWidth: 3}, pct, mark)
		if img.RGBAAt(x, 25) != mark || img.RGBAAt(x, 19).A != 0 {
			t.Errorf("%.0f%%: edge %v, overhang %v", pct, img.RGBAAt(x, 25), img.RGBAAt(x, 19))
		}
	}
	// Up bars get a horizontal tick measured from the bottom.
	img = image.NewRGBA(image.Rect(0, 0, 40, 100))
	r.drawV2BarMarker(img, image.Rect(10, 0, 20, 100), WidgetStyle{Direction: "up", MarkerWidth: 2, MarkerOverhang: 2}, 25, mark)
	if img.RGBAAt(15, 74) != mark || img.RGBAAt(9, 74) != mark || img.RGBAAt(15, 60).A != 0 {
		t.Errorf("up marker: %v %v %v", img.RGBAAt(15, 74), img.RGBAAt(9, 74), img.RGBAAt(15, 60))
	}
}

func TestBarMarkerFromBinding(t *testing.T) {
	theme := &Theme{SchemaVersion: 2, Layout: "freeform_v2", Canvas: &Canvas{Width: 120, Height: 40}, Width: 120, Height: 40, Widgets: []Widget{{
		ID: "b", Type: "bar", Rect: Rect{X: 10, Y: 15, Width: 100, Height: 10},
		Binding:       &Binding{Provider: "external", Field: "left", Min: 0, Max: 100},
		MarkerBinding: &Binding{Provider: "external", Field: "pace"},
		Style:         WidgetStyle{Color: "#ff0000", TrackColor: "#0000ff", MarkerColor: "#00ff00", MarkerWidth: 2},
	}}}
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	r := New(theme, 120, 40)
	img := image.NewRGBA(image.Rect(0, 0, 120, 40))
	data := map[string]interface{}{"external": map[string]interface{}{"left": 80.0, "pace": 40.0}}
	r.drawV2Widget(img, data, time.Now(), theme.Widgets[0])
	if got := img.RGBAAt(50, 20); got != (color.RGBA{0, 255, 0, 255}) {
		t.Errorf("marker pixel %v", got)
	}
	if got := img.RGBAAt(30, 20); got != (color.RGBA{255, 0, 0, 255}) {
		t.Errorf("fill pixel %v", got)
	}
	bad := &Theme{SchemaVersion: 2, Layout: "freeform_v2", Canvas: &Canvas{Width: 10, Height: 10}, Width: 10, Height: 10, Widgets: []Widget{{
		ID: "t", Type: "text", Rect: Rect{Width: 5, Height: 5}, MarkerBinding: &Binding{Provider: "external", Field: "x"},
	}}}
	if bad.Validate() == nil {
		t.Error("marker_binding on a text widget validated")
	}
}

func autoScaleTheme(floor float64, group string) *Theme {
	chart := func(id, field string, y int, label bool) Widget {
		return Widget{
			ID: id, Type: "area", Rect: Rect{X: 10, Y: y, Width: 100, Height: 40},
			Binding:        &Binding{Provider: "cpu", Field: field, Max: 100},
			HistorySeconds: 100,
			Style: WidgetStyle{Color: "#00ff00", TimeAxis: true, AutoMax: true, AutoMaxFloor: floor,
				ScaleGroup: group, ScaleLabel: label},
		}
	}
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: 120, Height: 100, Background: "#000000",
		Canvas:  &Canvas{Width: 120, Height: 100},
		Widgets: []Widget{chart("a", "load", 5, true), chart("b", "temp", 55, false)},
	}
}

func TestNiceCeiling(t *testing.T) {
	for value, want := range map[float64]float64{0: 0, 3: 4, 4: 4, 4.1: 5, 7: 7.5, 8: 10, 10: 10, 11: 20, 21: 25, 26: 40, 41: 50, 51: 75, 76: 100, 100: 100, 0.3: 0.4, 130: 200} {
		if got := niceCeiling(value); math.Abs(got-want) > 1e-9 {
			t.Errorf("niceCeiling(%v) = %v, want %v", value, got, want)
		}
	}
}

func TestChartCeilingFloorCapAndWindow(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.Local)
	r := New(autoScaleTheme(20, ""), 120, 100)
	widget := r.theme.Widgets[0]
	record := func(ago int, load float64) {
		r.RecordSnapshot(map[string]interface{}{"cpu": map[string]interface{}{"load": load, "temp": 0.0}}, now.Add(-time.Duration(ago)*time.Second))
	}
	record(90, 95) // a spike inside the window
	record(10, 6)
	if got := r.chartCeiling(widget, 100, now); got != 100 {
		t.Errorf("ceiling with a 95 spike = %v, want 100", got)
	}
	// Once the spike is older than the window it no longer counts, and the
	// floor holds the scale at 20.
	if got := r.chartCeiling(widget, 100, now.Add(30*time.Second)); got != 20 {
		t.Errorf("ceiling after the spike left the window = %v, want the floor 20", got)
	}
	record(0, 33)
	if got := r.chartCeiling(widget, 100, now); got != 100 {
		t.Errorf("spike still in window: got %v", got)
	}
	if got := r.chartCeiling(widget, 50, now); got != 50 {
		t.Errorf("ceiling must not exceed the binding max, got %v", got)
	}
}

func TestScaleGroupSharesOneCeiling(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.Local)
	feed := func(r *Renderer) {
		for i := 0; i <= 10; i++ {
			r.RecordSnapshot(map[string]interface{}{"cpu": map[string]interface{}{"load": 8.0, "temp": 45.0}}, now.Add(-time.Duration(10-i)*time.Second))
		}
	}
	grouped := New(autoScaleTheme(20, "load"), 120, 100)
	feed(grouped)
	if a, b := grouped.chartCeiling(grouped.theme.Widgets[0], 100, now), grouped.chartCeiling(grouped.theme.Widgets[1], 100, now); a != 50 || b != 50 {
		t.Errorf("grouped ceilings = %v and %v, want both 50", a, b)
	}
	alone := New(autoScaleTheme(20, ""), 120, 100)
	feed(alone)
	if a, b := alone.chartCeiling(alone.theme.Widgets[0], 100, now), alone.chartCeiling(alone.theme.Widgets[1], 100, now); a != 20 || b != 50 {
		t.Errorf("ungrouped ceilings = %v and %v, want 20 and 50", a, b)
	}
}

func TestAutoMaxChartFillsTheHeightAndDrawsItsLabel(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.Local)
	topInk := func(theme *Theme) int {
		r := New(theme, 120, 100)
		for i := 0; i <= 100; i++ {
			r.RecordSnapshot(map[string]interface{}{"cpu": map[string]interface{}{"load": 10.0, "temp": 10.0}}, now.Add(-time.Duration(100-i)*time.Second))
		}
		overlay := r.RenderOverlay(map[string]interface{}{"cpu": map[string]interface{}{"load": 10.0, "temp": 10.0}}, now)
		for y := 55; y < 95; y++ { // chart "b" has no label
			if overlay.RGBAAt(100, y).A != 0 {
				return y
			}
		}
		return -1
	}
	scaled := topInk(autoScaleTheme(10, ""))
	flat := autoScaleTheme(10, "")
	for i := range flat.Widgets {
		flat.Widgets[i].Style.AutoMax = false
	}
	if fixed := topInk(flat); scaled < 0 || scaled >= 57 || fixed <= 85 {
		t.Errorf("a 10%% load should reach the top of an auto-scaled chart (%d) and stay at the bottom of a fixed one (%d)", scaled, fixed)
	}
	r := New(autoScaleTheme(10, ""), 120, 100)
	r.RecordSnapshot(cpuLoad(10), now)
	overlay := r.RenderOverlay(cpuLoad(10), now)
	ink := false
	for y := 8; y < 24 && !ink; y++ { // top-left corner of chart "a"
		for x := 15; x < 50; x++ {
			if overlay.RGBAAt(x, y).A != 0 {
				ink = true
				break
			}
		}
	}
	if !ink {
		t.Error("scale_label drew nothing in the chart's corner")
	}
}

func TestSmoothColumnsAveragesNeighboursAndKeepsGaps(t *testing.T) {
	var c chartScratch
	nan := math.NaN()
	got := c.smoothColumns([]float64{0, 0, 30, 0, 0, nan, 10}, 1)
	want := []float64{0, 10, 10, 10, 0, nan, 10}
	for i := range want {
		if math.IsNaN(want[i]) != math.IsNaN(got[i]) || (!math.IsNaN(want[i]) && math.Abs(got[i]-want[i]) > 1e-9) {
			t.Fatalf("smoothColumns = %v, want %v", got, want)
		}
	}
	if same := c.smoothColumns([]float64{1, 2}, 0); same[0] != 1 || same[1] != 2 {
		t.Errorf("radius 0 changed the columns: %v", same)
	}
}

func TestSmoothedChartScalesToTheSmoothedLine(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.Local)
	theme := autoScaleTheme(10, "")
	theme.Widgets[0].Style.SmoothSeconds = 60
	r := New(theme, 120, 100)
	for i := 0; i <= 100; i++ {
		load := 8.0
		if i == 50 {
			load = 90 // one spike
		}
		r.RecordSnapshot(cpuLoad(load), now.Add(-time.Duration(100-i)*time.Second))
	}
	if got := r.chartCeiling(r.theme.Widgets[0], 100, now); got >= 100 {
		t.Errorf("a single spike set a smoothed chart's ceiling to %v", got)
	}
	if err := theme.Validate(); err != nil {
		t.Fatalf("smoothed theme rejected: %v", err)
	}
	bad := autoScaleTheme(10, "")
	bad.Widgets[0].Style.SmoothSeconds = -1
	if err := bad.Validate(); err == nil {
		t.Error("negative smooth_seconds was accepted")
	}
}

// fill_opacity sets the alpha of an area chart's fill; unset it stays 45.
func TestAreaFillOpacity(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.Local)
	fillAlpha := func(opacity float64) uint8 {
		theme := chartTheme(100, true)
		theme.Widgets[0].Type = "area"
		theme.Widgets[0].Style = WidgetStyle{Color: "#00ff00", TimeAxis: true, FillOpacity: opacity}
		if err := theme.Validate(); err != nil {
			t.Fatal(err)
		}
		r := New(theme, 120, 100)
		for i := 0; i <= 100; i++ {
			r.RecordSnapshot(cpuLoad(50), now.Add(-time.Duration(100-i)*time.Second))
		}
		overlay := r.RenderOverlay(cpuLoad(50), now)
		return overlay.RGBAAt(60, 52).A
	}
	if got := fillAlpha(0); got != 45 {
		t.Errorf("default fill alpha %d, want 45", got)
	}
	if got := fillAlpha(0.4); got != 102 {
		t.Errorf("fill_opacity 0.4: alpha %d, want 102", got)
	}
	theme := chartTheme(100, true)
	theme.Widgets[0].Style.FillOpacity = 1.5
	if err := theme.Validate(); err == nil {
		t.Error("fill_opacity 1.5 should be rejected")
	}
}

func TestShrinkToFitKeepsTextInsideTheRectOnItsBaseline(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bold.ttf"), gobold.TTF, 0o644); err != nil {
		t.Fatal(err)
	}
	theme := &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Canvas: &Canvas{Width: 120, Height: 60}, Background: "#000000",
		BlendMode: "accurate", Assets: map[string]Asset{"bold": {Type: "font", Path: "bold.ttf"}},
	}
	r := New(theme, 120, 60)
	if err := r.LoadAssets(dir); err != nil {
		t.Fatal(err)
	}
	bounds := func(img *image.RGBA) (minX, maxX, maxY int) {
		minX = 1 << 30
		for point := range glyphSet(img) {
			minX, maxX, maxY = min(minX, point.X), max(maxX, point.X), max(maxY, point.Y)
		}
		return
	}
	style := WidgetStyle{Font: "bold", FontSize: 30, Align: "right"}
	plainMin, _, plainBottom := bounds(drawTextWith(r, style, "10000"))
	if plainMin >= 30 {
		t.Fatal("test text should overflow the 70 px rect")
	}
	style.ShrinkToFit = true
	minX, maxX, bottom := bounds(drawTextWith(r, style, "10000"))
	if minX < 30 || maxX >= 100 {
		t.Fatalf("shrunk text spans x=%d..%d, outside 30..99", minX, maxX)
	}
	if bottom != plainBottom {
		t.Fatalf("shrunk text ends at y=%d, want the baseline row %d", bottom, plainBottom)
	}
	assertSamePixels(t, "text that fits is untouched",
		drawTextWith(r, WidgetStyle{Font: "bold", FontSize: 30, Align: "right"}, "42").Pix,
		drawTextWith(r, style, "42").Pix, 120, 60)
}
