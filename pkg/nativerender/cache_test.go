package nativerender

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"
)

// quadrantImage is asymmetric under every rotation: each quadrant has its
// own colour and the top-left one is also offset in brightness.
func quadrantImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	colors := [4]color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 0, 255}}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			q := 0
			if x >= w/2 {
				q++
			}
			if y >= h/2 {
				q += 2
			}
			img.SetRGBA(x, y, colors[q])
		}
	}
	img.SetRGBA(0, 0, color.RGBA{255, 255, 255, 255})
	return img
}

func TestWireWallpaperIsRotatedLikeWidgets(t *testing.T) {
	const width, height = 20, 40
	newTheme := func() *Theme {
		return &Theme{
			SchemaVersion: 2, Layout: "freeform_v2", Width: width, Height: height,
			Background: "#102030", Canvas: &Canvas{Width: width, Height: height, Background: "wp"},
		}
	}
	logical := New(newTheme(), width, height)
	logical.assetImages["wp"] = quadrantImage(width, height)
	want := logical.RenderBackground(time.Now())

	for _, angle := range []int{0, 90, 180, 270} {
		t.Run(fmt.Sprint(angle), func(t *testing.T) {
			wire := New(newTheme(), width, height)
			wire.assetImages["wp"] = quadrantImage(width, height)
			outW, outH := width, height
			if angle == 90 || angle == 270 {
				outW, outH = height, width
			}
			if err := wire.ConfigureWire(outW, outH, angle); err != nil {
				t.Fatal(err)
			}
			expected := image.NewRGBA(image.Rect(0, 0, outW, outH))
			rotateRGBAInto(expected, want, angle)
			// Twice: the second call is served from the cache.
			for pass := 0; pass < 2; pass++ {
				got := wire.RenderBackground(time.Now())
				assertSamePixels(t, fmt.Sprintf("wallpaper pass %d", pass), expected.Pix, got.Pix, outW, outH)
			}
		})
	}
}

// cacheTestTheme mixes static and dynamic widgets so that the bake rules are
// exercised: translucent panels, a static widget above a dynamic one, text
// overflowing its rect, rotated widgets and an explicit z order.
func cacheTestTheme() *Theme {
	value := func(field string) *Binding { return &Binding{Provider: "cpu", Field: field, Max: 100} }
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: 120, Height: 200,
		Background: "#050505", Text: "#ffffff", Accent: "#00ddff", Accent2: "#ff00cc", Accent3: "#aaff00",
		Muted: "#888888", Panel: "#202830cc", PanelLine: "#4080c0",
		Canvas: &Canvas{Width: 120, Height: 200},
		Widgets: []Widget{
			{ID: "card", Type: "panel", Rect: Rect{X: 4, Y: 4, Width: 112, Height: 192},
				Style: WidgetStyle{Background: "#3050a080", Radius: 8, BorderWidth: 2, BorderColor: "#ffffff60"}},
			{ID: "load", Type: "value", Rect: Rect{X: 10, Y: 20, Width: 40, Height: 20}, Binding: value("load"),
				Style: WidgetStyle{FontSize: 24, Align: "right", Color: "#ffcc00"}},
			// Static, above the dynamic value and covered by its overflow band.
			{ID: "label", Type: "text", Text: "STATIC", Rect: Rect{X: 10, Y: 34, Width: 60, Height: 10},
				Style: WidgetStyle{FontSize: 16}},
			{ID: "bar", Type: "bar", Rect: Rect{X: 20, Y: 70, Width: 80, Height: 16}, Binding: value("load"),
				Style: WidgetStyle{Radius: 6, Color: "#00ddff"}},
			// Static panel overlapping the dynamic bar.
			{ID: "overlap", Type: "panel", Rect: Rect{X: 60, Y: 76, Width: 40, Height: 30},
				Style: WidgetStyle{Background: "#ff00cc90", Radius: 4}},
			// Static and far from everything above: bakeable.
			{ID: "far", Type: "panel", Rect: Rect{X: 10, Y: 150, Width: 60, Height: 20},
				Style: WidgetStyle{Background: "#00ffaa70", BorderWidth: 1}},
			{ID: "spin", Type: "panel", Rotation: 90, Rect: Rect{X: 70, Y: 140, Width: 30, Height: 12},
				Style: WidgetStyle{Background: "#ffffff70"}},
			{ID: "chart", Type: "area", Rect: Rect{X: 10, Y: 110, Width: 100, Height: 30}, Binding: value("load"),
				Style: WidgetStyle{BorderWidth: 3, Color: "#aaff00"}},
			{ID: "clock", Type: "clock", Text: "04:05", Rect: Rect{X: 10, Y: 178, Width: 100, Height: 14},
				Style: WidgetStyle{FontSize: 16, Align: "center"}},
			{ID: "high", Type: "panel", ZIndex: 1, Rect: Rect{X: 30, Y: 10, Width: 50, Height: 200},
				Style: WidgetStyle{Background: "#00000040"}},
			{ID: "hidden", Type: "panel", Visible: boolPtr(false), Rect: Rect{X: 0, Y: 0, Width: 120, Height: 200},
				Style: WidgetStyle{Background: "#ff0000"}},
			{ID: "turned", Type: "value", Rotation: 270, Rect: Rect{X: 80, Y: 100, Width: 30, Height: 60},
				Binding: value("load"), Style: WidgetStyle{FontSize: 16}},
		},
	}
}

func boolPtr(v bool) *bool { return &v }

// referenceV2 draws every visible widget in order onto a fresh canvas, with no
// cache involved.
func referenceV2(r *Renderer, data map[string]interface{}, now time.Time, lowPower bool) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, r.width, r.height))
	paint := func() {
		if lowPower {
			draw.Draw(img, img.Bounds(), image.Black, image.Point{}, draw.Src)
		}
		for _, widget := range r.sortedWidgetsForTest() {
			if widget.Visible != nil && !*widget.Visible {
				continue
			}
			r.drawV2Widget(img, data, now, widget)
		}
	}
	if lowPower {
		r.withMonochrome(paint)
	} else {
		paint()
	}
	return img
}

// sortedWidgetsForTest returns the widgets in painting order, independently of
// any render cache.
func (r *Renderer) sortedWidgetsForTest() []Widget {
	widgets := append([]Widget(nil), r.theme.Widgets...)
	for i := 1; i < len(widgets); i++ { // stable insertion sort by z
		for j := i; j > 0 && widgets[j].ZIndex < widgets[j-1].ZIndex; j-- {
			widgets[j], widgets[j-1] = widgets[j-1], widgets[j]
		}
	}
	return widgets
}

func garbageRGBA(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = uint8(i*7 + 3)
	}
	return img
}

// checkCachedMatchesReference renders several frames with changing data,
// interleaving active and low-power calls, into reused dirty buffers.
func checkCachedMatchesReference(t *testing.T, r *Renderer, frames []map[string]interface{}) {
	t.Helper()
	w, h := r.OutputWidth(), r.OutputHeight()
	active, idle := garbageRGBA(w, h), garbageRGBA(w, h)
	base := time.Date(2026, 7, 29, 18, 11, 0, 0, time.Local)
	modes := []bool{false, true, false, false, true, true, false}
	for i, lowPower := range modes {
		data := frames[i%len(frames)]
		now := base.Add(time.Duration(i) * time.Minute)
		r.RecordSnapshot(data, now)
		want := referenceV2(r, data, now, lowPower)
		if r.WireOutput() {
			rotated := image.NewRGBA(image.Rect(0, 0, w, h))
			rotateRGBAInto(rotated, want, r.wireAngle)
			want = rotated
		}
		got := active
		if lowPower {
			got = idle
			r.RenderLowPowerInto(got, data, now)
		} else {
			r.RenderOutputOverlayInto(got, data, now)
		}
		assertSamePixels(t, fmt.Sprintf("frame %d lowPower=%v", i, lowPower), want.Pix, got.Pix, w, h)
	}
}

func cpuFrames() []map[string]interface{} {
	cpu := func(load float64) map[string]interface{} {
		return map[string]interface{}{"cpu": map[string]interface{}{"load": load}}
	}
	return []map[string]interface{}{cpu(3), cpu(47.5), cpu(100), nil, cpu(1234.5), cpu(62)}
}

func TestStaticLayerMatchesUncachedDrawing(t *testing.T) {
	r := New(cacheTestTheme(), 120, 200)
	checkCachedMatchesReference(t, r, cpuFrames())

	ids := func(widgets []Widget) map[string]bool {
		out := map[string]bool{}
		for _, widget := range widgets {
			out[widget.ID] = true
		}
		return out
	}
	baked, live := ids(r.v2Static), ids(r.v2Dynamic)
	for _, id := range []string{"card", "far", "spin"} {
		if !baked[id] {
			t.Errorf("%s should be baked into the static layer", id)
		}
	}
	for _, id := range []string{"load", "label", "bar", "overlap", "chart", "clock", "turned", "high"} {
		if !live[id] {
			t.Errorf("%s must stay in the per-frame list", id)
		}
	}
	if baked["hidden"] || live["hidden"] {
		t.Error("hidden widgets must be in neither list")
	}
}

func TestStaticLayerMatchesUncachedDrawingInWireMode(t *testing.T) {
	for _, angle := range []int{90, 180, 270} {
		t.Run(fmt.Sprint(angle), func(t *testing.T) {
			r := New(cacheTestTheme(), 120, 200)
			w, h := 120, 200
			if angle != 180 {
				w, h = h, w
			}
			if err := r.ConfigureWire(w, h, angle); err != nil {
				t.Fatal(err)
			}
			checkCachedMatchesReference(t, r, cpuFrames())
		})
	}
}

func TestStaticLayerIsInvalidatedByLoadAssetsAndConfigureWire(t *testing.T) {
	r := New(cacheTestTheme(), 120, 200)
	data := cpuFrames()[1]
	now := time.Now()
	img := image.NewRGBA(image.Rect(0, 0, 120, 200))
	r.RenderOverlayInto(img, data, now)
	r.RenderLowPowerInto(img, data, now)
	if r.v2Layers[0] == nil || r.v2Layers[1] == nil {
		t.Fatal("expected both layers to be cached")
	}
	if err := r.LoadAssets(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if r.v2Layers[0] != nil || r.v2Layers[1] != nil {
		t.Fatal("LoadAssets kept stale layers")
	}
	r.RenderOverlayInto(img, data, now)
	r.RenderBackground(now)
	if r.staticBackground == nil {
		t.Fatal("expected background to be cached")
	}
	if err := r.ConfigureWire(200, 120, 90); err != nil {
		t.Fatal(err)
	}
	if r.v2Layers[0] != nil || r.staticBackground != nil {
		t.Fatal("ConfigureWire kept stale caches")
	}
}

func TestCaelestiaStaticLayerMatchesUncachedDrawing(t *testing.T) {
	for _, wire := range []bool{false, true} {
		r := newCaelestiaRenderer(t, wire)
		checkCachedMatchesReference(t, r, []map[string]interface{}{caelestiaBenchData(), nil, caelestiaBenchData()})
	}
	r := newCaelestiaRenderer(t, false)
	r.RenderOverlay(nil, time.Now())
	if len(r.v2Static) == 0 {
		t.Fatal("caelestia baked no widgets")
	}
	t.Logf("caelestia: %d baked, %d per-frame", len(r.v2Static), len(r.v2Dynamic))
}
