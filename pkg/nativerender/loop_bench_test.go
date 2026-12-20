package nativerender

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oae/sensorpanel/pkg/jpegcodec"
	"golang.org/x/image/font/gofont/gobold"
)

// These benchmarks measure the animated-background path of a V2 theme in wire
// mode as the run loop drives it: a 144-frame portrait loop at 24 fps under an
// overlay of about fifty widgets, and, for comparison, the same loop under the
// Trofeo V1 layout. Set SENSORPANEL_BENCH_THEME to the directory of an
// existing theme (with native.theme.json and a background sequence) to measure
// that theme instead of the synthetic one.

const (
	loopFrames = 144
	loopWidth  = 462
	loopHeight = 1920
	loopFPS    = 24
)

var loopBenchData = map[string]interface{}{
	"cpu":        map[string]interface{}{"name": "CPU", "load": 37.0, "temperature": 64.0, "frequency": 4800.0, "fan_speed": 1200.0},
	"nvidia_gpu": map[string]interface{}{"name": "GPU", "load": 18.0, "temperature": 48.0, "power": 49.0, "memory_used": 2558.0, "memory_total": 24564.0},
	"memory":     map[string]interface{}{"percent": 26.0, "used": 24758.0, "total": 95408.0},
	"disk":       map[string]interface{}{"_items": []interface{}{map[string]interface{}{"mount": "/", "percent": 65.0}}},
	"network":    map[string]interface{}{"_items": []interface{}{map[string]interface{}{"interface": "e", "rx_rate": 1.5e6, "tx_rate": 2.6e5}}},
	"external": map[string]interface{}{
		"office_temp": 24.1, "pc_power_w": 234.0, "claude_5h_pct": 62.0, "claude_week_pct": 11.0,
		"claude_5h_reset": "21:10", "agents_waiting": 1.0, "agents_text": "1 agent waiting for input",
		"alert_count": 1.0, "alert1_title": "Charge the car", "alert1_detail": "26% left, 90 km",
		"event1_time": "20:11", "event1_text": "Agent finished",
		// What Night Flight shows (SENSORPANEL_BENCH_THEME): agents, limits,
		// token rates and the banner.
		"agents_active": 2.0, "agent1_title": "Panel theme", "agent1_where": "panel · host", "agent1_status": "Working", "agent1_busy": true,
		"agent2_title": "Review", "agent2_where": "repo · host", "agent2_status": "Waiting", "agent2_wait": true,
		"next_episode": "Thu 03:00", "next_episode_show": "A Show",
		"claude_week_left": 15.0, "claude_week_pace": 37.0, "claude_fable_left": 68.0, "claude_fable_pace": 37.0,
		"claude_reset_in": "16h 4m", "codex_reset_in": "4h 10m", "codex_session_left": 97.0, "codex_week_left": 99.0,
		"codex_a1_session": 90.0, "codex_a2_session": 100.0, "codex_a3_session": 100.0,
		"codex_a1_week": 98.0, "codex_a2_week": 100.0, "codex_a3_week": 100.0,
		"tok_total": 503.0, "model_count": 5.0,
		"m1_name": "claude-opus-5-5", "m1_family": "opus", "m1_rate": 174.0, "m1_on": "on", "m1_today": "1.8M today",
		"m2_name": "claude-fable-5-2", "m2_family": "fable", "m2_rate": 210.0, "m2_on": "on", "m2_today": "211K today",
		"m3_name": "claude-sonnet-5-5", "m3_family": "sonnet", "m3_rate": 0.0, "m3_on": "off", "m3_today": "151K today",
		"m4_name": "gpt-6.3-astra", "m4_family": "gpt", "m4_rate": 119.0, "m4_on": "on", "m4_today": "9.4K today",
		"m5_name": "deepseek-v4.1-flash", "m5_family": "other", "m5_rate": 0.0, "m5_on": "off", "m5_today": "2.1K today",
		"banner_state": "ok", "banner_pill": "ALL OK", "banner_when": "09:00",
		"banner_line1": "Morning! Backups done at 04:32.", "banner_line2": "Six of six jobs, 651 GB.",
		"chip_ha": "ok", "chip_servarr": "ok", "chip_backups": "busy", "chip_saber": "zz",
	},
	"activity": map[string]interface{}{"idle": false, "idle_since": "", "away_for": ""},
}

// loopBenchDir returns a directory holding a 144-frame portrait loop, building
// a synthetic one on first use.
func loopBenchDir(tb testing.TB) string {
	tb.Helper()
	dir := filepath.Join(os.TempDir(), "sensorpanel-bench-loop-v1")
	last := filepath.Join(dir, "loop", fmt.Sprintf("frame_%04d.jpg", loopFrames))
	if _, err := os.Stat(last); err == nil {
		writeLoopSprite(tb, dir)
		return dir
	}
	if err := os.MkdirAll(filepath.Join(dir, "loop"), 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bold.ttf"), gobold.TTF, 0o644); err != nil {
		tb.Fatal(err)
	}
	for frame := 0; frame < loopFrames; frame++ {
		img := image.NewRGBA(image.Rect(0, 0, loopWidth, loopHeight))
		for y := 0; y < loopHeight; y++ {
			for x := 0; x < loopWidth; x++ {
				// A gradient with moving diagonal texture, so that the JPEGs are
				// about the size of real artwork.
				texture := uint8(((x+frame*5)^(y-frame*3))&0x1f) * 2
				img.SetRGBA(x, y, color.RGBA{uint8(20 + y/16), uint8(30 + x/6), uint8(80 + texture), 255})
			}
		}
		file, err := os.Create(filepath.Join(dir, "loop", fmt.Sprintf("frame_%04d.jpg", frame+1)))
		if err != nil {
			tb.Fatal(err)
		}
		if err := jpeg.Encode(file, img, &jpeg.Options{Quality: 88}); err != nil {
			tb.Fatal(err)
		}
		_ = file.Close()
	}
	writeLoopSprite(tb, dir)
	return dir
}

func loopSequence() *BackgroundSequence {
	return &BackgroundSequence{Path: "loop", Pattern: "frame_%04d.jpg", Frames: loopFrames, FPS: loopFPS, Opacity: 1, Cache: "memory"}
}

// loopThemeV2 is a stand-in for a dashboard of Night Flight's size.
func loopThemeV2() *Theme {
	value := func(provider, field string, extra ...func(*Binding)) *Binding {
		b := &Binding{Provider: provider, Field: field}
		for _, f := range extra {
			f(b)
		}
		return b
	}
	pct := func(b *Binding) { b.Max, b.Format = 100, "%.0f%%" }
	text := WidgetStyle{Font: "bold", FontSize: 28, Color: "#ffffff", ShadowColor: "#000000aa", ShadowDX: 3, ShadowDY: 3}
	var widgets []Widget
	add := func(w Widget) { widgets = append(widgets, w) }
	for i := 0; i < 12; i++ { // static labels, panels and decoration, baked
		add(Widget{ID: fmt.Sprintf("tag%d", i), Type: "text", Text: "LABEL", Rect: Rect{X: 20, Y: 40 + i*150, Width: 200, Height: 20},
			Style: WidgetStyle{Font: "bold", FontSize: 16, Color: "#9bb7ff"}})
		add(Widget{ID: fmt.Sprintf("card%d", i), Type: "panel", Rect: Rect{X: 14, Y: 30 + i*150, Width: 434, Height: 3},
			Style: WidgetStyle{Background: "#6080ff90"}})
	}
	add(Widget{ID: "clock", Type: "clock", Text: "15:04", Rect: Rect{X: 20, Y: 60, Width: 300, Height: 120},
		Style: WidgetStyle{Font: "bold", FontSize: 110, Color: "#ffffff", ShadowColor: "#ff3c8ecc", ShadowDX: 6, ShadowDY: 6}})
	add(Widget{ID: "date", Type: "clock", Text: "Mon 2 Jan", Uppercase: true, Rect: Rect{X: 20, Y: 190, Width: 300, Height: 30},
		Style: WidgetStyle{Font: "bold", FontSize: 24, Color: "#ffffff", StrokeColor: "#0a1030", StrokeWidth: 2}})
	for index, provider := range []string{"cpu", "nvidia_gpu"} {
		y := 300 + index*300
		add(Widget{ID: provider + "-load", Type: "value", Rect: Rect{X: 20, Y: y, Width: 200, Height: 60},
			Binding: value(provider, "load", pct), Style: text})
		add(Widget{ID: provider + "-temp", Type: "value", Rect: Rect{X: 240, Y: y, Width: 200, Height: 40},
			Binding: value(provider, "temperature", func(b *Binding) { b.Format = "%.0fC" }), Style: WidgetStyle{Font: "bold", FontSize: 30, Color: "#8de0ff", Align: "right"}})
		add(Widget{ID: provider + "-bar", Type: "bar", Rect: Rect{X: 20, Y: y + 70, Width: 420, Height: 18},
			Binding: value(provider, "load", pct), Style: WidgetStyle{Color: "#8de0ff", Radius: 3, Segments: 24, SegmentGap: 3}})
		add(Widget{ID: provider + "-chart", Type: "area", Rect: Rect{X: 20, Y: y + 100, Width: 420, Height: 90},
			Binding: value(provider, "load", pct), HistorySeconds: 10800, Style: WidgetStyle{Color: "#8de0ff", BorderWidth: 2, TimeAxis: true}})
	}
	for i := 0; i < 20; i++ { // live numbers and texts
		add(Widget{ID: fmt.Sprintf("n%d", i), Type: "value", Rect: Rect{X: 20, Y: 950 + i*40, Width: 420, Height: 30},
			Binding: value("external", []string{"office_temp", "pc_power_w", "claude_5h_pct", "claude_week_pct", "event1_text"}[i%5]),
			Style:   WidgetStyle{Font: "bold", FontSize: 22, Color: "#c8d4ff"}})
	}
	add(Widget{ID: "sprite", Type: "image", Asset: "sprite", Group: "agents", Rect: Rect{X: 20, Y: 1620, Width: 420, Height: 100}})
	add(Widget{ID: "sprite-text", Type: "value", Group: "agents", Rect: Rect{X: 40, Y: 1650, Width: 380, Height: 30},
		Binding: value("external", "agents_text"), Style: WidgetStyle{Font: "bold", FontSize: 22, Color: "#ffffff"}})
	add(Widget{ID: "band", Type: "panel", Group: "alert", Rect: Rect{X: 0, Y: 1740, Width: 462, Height: 160},
		Style: WidgetStyle{Background: "#201408f0"}})
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: loopWidth, Height: loopHeight, Background: "#050a18",
		Text: "#ffffff", BlendMode: "accurate", Canvas: &Canvas{Width: loopWidth, Height: loopHeight},
		Performance:        &Performance{Profile: "smooth", TargetFPS: loopFPS, JPEGQuality: 80, PrefetchFrames: 1},
		BackgroundSequence: loopSequence(),
		Assets:             map[string]Asset{"bold": {Type: "font", Path: "bold.ttf"}, "sprite": {Type: "image", Path: "sprite.png"}},
		Groups: map[string]Group{
			"alert":  {VisibleIf: &Binding{Provider: "external", Field: "alert_count"}},
			"agents": {VisibleIf: &Binding{Provider: "external", Field: "agents_waiting"}},
		},
		Widgets: widgets,
	}
}

func loopThemeV1() *Theme {
	return &Theme{
		Layout: "trofeo_vertical_v1", Width: loopWidth, Height: loopHeight, Background: "#000000",
		Accent: "#2de2ff", Accent2: "#ff4df3", Accent3: "#71ffa8", Text: "#f8fbff", Muted: "#8ea1bb",
		Panel: "#06132688", PanelLine: "#245cff99", Performance: &Performance{TargetFPS: loopFPS},
		BackgroundSequence: loopSequence(),
	}
}

// newLoopRenderer builds a renderer for the panel's wire orientation, like the
// run command does, with the loop loaded.
func newLoopRenderer(tb testing.TB, theme *Theme, dir string) *Renderer {
	tb.Helper()
	if os.Getenv("XDG_CACHE_HOME") == "" {
		tb.Setenv("XDG_CACHE_HOME", tb.TempDir())
	}
	r := New(theme, loopWidth, loopHeight)
	tb.Cleanup(func() { _ = r.Close() })
	if err := r.ConfigureWire(loopHeight, loopWidth, 90); err != nil {
		tb.Fatal(err)
	}
	if err := r.LoadBackgroundSequence(dir); err != nil {
		tb.Fatal(err)
	}
	if err := r.LoadAssets(dir); err != nil {
		tb.Fatal(err)
	}
	if r.BackgroundFrameCount() != loopFrames {
		tb.Fatalf("loaded %d frames, want %d", r.BackgroundFrameCount(), loopFrames)
	}
	return r
}

// writeLoopSprite writes the sprite the synthetic theme draws, so every test
// that uses the loop directory finds it, not only the benchmarks.
func writeLoopSprite(tb testing.TB, dir string) {
	tb.Helper()
	path := filepath.Join(dir, "sprite.png")
	if _, err := os.Stat(path); err == nil {
		return
	}
	sprite := image.NewRGBA(image.Rect(0, 0, 420, 100))
	fillRect(sprite, sprite.Rect, color.RGBA{20, 28, 60, 215})
	file, err := os.Create(path)
	if err != nil {
		tb.Fatal(err)
	}
	if err := encodePNG(file, sprite); err != nil {
		tb.Fatal(err)
	}
	if err := file.Close(); err != nil {
		tb.Fatal(err)
	}
}

func loopBenchRenderers(tb testing.TB) map[string]*Renderer {
	dir := loopBenchDir(tb)
	if custom := os.Getenv("SENSORPANEL_BENCH_THEME"); custom != "" {
		theme, err := Load(filepath.Join(custom, "native.theme.json"))
		if err != nil {
			tb.Fatal(err)
		}
		return map[string]*Renderer{"custom": newLoopRenderer(tb, theme, custom)}
	}
	return map[string]*Renderer{
		"v2": newLoopRenderer(tb, loopThemeV2(), dir),
		"v1": newLoopRenderer(tb, loopThemeV1(), dir),
	}
}

func prime(r *Renderer, now time.Time) {
	for i := 0; i < 120; i++ {
		r.RecordSnapshot(loopBenchData, now.Add(time.Duration(i-120)*time.Second))
	}
}

// BenchmarkLoopOverlay is the cost of redrawing the overlay, which the run
// loop does when a displayed value changes (about once a second).
func BenchmarkLoopOverlay(b *testing.B) {
	now := time.Now()
	for name, r := range loopBenchRenderers(b) {
		prime(r, now)
		dst := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				r.RenderOutputOverlayInto(dst, loopBenchData, now)
			}
		})
	}
}

// BenchmarkLoopBackground is the cost of decoding the next loop frame into the
// output buffer, stepping through all 144 frames.
func BenchmarkLoopBackground(b *testing.B) {
	start := time.Now()
	for name, r := range loopBenchRenderers(b) {
		dst := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				r.RenderBackgroundInto(dst, start.Add(time.Duration(i)*time.Second/loopFPS))
			}
		})
	}
}

// BenchmarkLoopComposite is the cost of laying the overlay over the frame.
func BenchmarkLoopComposite(b *testing.B) {
	now := time.Now()
	for name, r := range loopBenchRenderers(b) {
		prime(r, now)
		overlay := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
		r.RenderOutputOverlayInto(overlay, loopBenchData, now)
		canvas := r.RenderBackground(now)
		b.Run(name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				r.Composite(canvas, overlay)
			}
		})
	}
}

// BenchmarkLoopFrame is one frame of the active loop at 24 fps: a background
// decode and a composite every frame, and an overlay redraw once a second
// (every 24th frame). ns/op is the mean cost of a frame, so the share of one
// core at 24 fps is ns/op * 24 / 1e9. The JPEG encode and the USB write that
// follow in the run loop are measured separately by BenchmarkLoopEncode.
func BenchmarkLoopFrame(b *testing.B) {
	start := time.Now()
	for name, r := range loopBenchRenderers(b) {
		prime(r, start)
		canvas := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
		overlay := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				now := start.Add(time.Duration(i) * time.Second / loopFPS)
				if i%loopFPS == 0 {
					r.RecordSnapshot(loopBenchData, now)
					r.RenderOutputOverlayInto(overlay, loopBenchData, now)
				}
				r.RenderBackgroundInto(canvas, now)
				r.Composite(canvas, overlay)
			}
		})
	}
}

// loopBenchLiveData is loopBenchData with the numbers a real machine changes
// every second: loads, temperatures, power and network rates.
func loopBenchLiveData(second int) map[string]interface{} {
	data := make(map[string]interface{}, len(loopBenchData))
	for key, value := range loopBenchData {
		data[key] = value
	}
	wave := func(period, low, span int) float64 {
		return float64(low + (second*7+second/period)%span)
	}
	data["cpu"] = map[string]interface{}{"name": "CPU", "load": wave(3, 4, 23), "temperature": wave(5, 48, 9), "frequency": 4800.0, "fan_speed": 1200.0}
	data["nvidia_gpu"] = map[string]interface{}{"name": "GPU", "load": wave(4, 2, 11), "temperature": wave(9, 44, 5), "power": wave(2, 40, 37), "memory_used": 2558.0 + wave(2, 0, 90), "memory_total": 24564.0}
	data["network"] = map[string]interface{}{"_items": []interface{}{map[string]interface{}{"interface": "e", "rx_rate": 1e3 * wave(1, 10, 977), "tx_rate": 1e3 * wave(1, 3, 211)}}}
	return data
}

// benchmarkLoopPresented is one frame of the active loop from sensor data to
// the JPEG that goes to the panel, with the numbers on the dashboard changing
// once a second: through the frame cache, or the plain way (decode,
// composite, encode). ns/op * 24 / 1e9 is the share of one core at 24 fps.
func benchmarkLoopPresented(b *testing.B, cached bool) {
	start := time.Now()
	for name, r := range loopBenchRenderers(b) {
		prime(r, start)
		canvas := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
		overlay := image.NewRGBA(canvas.Rect)
		encoder, err := jpegcodec.NewEncoder(jpegcodec.Config{Width: r.OutputWidth(), Height: r.OutputHeight(), Quality: 80, Backend: "auto"})
		if err != nil {
			b.Fatal(err)
		}
		cache, err := r.NewFrameCache(80, "auto")
		if err != nil {
			b.Fatal(err)
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				now := start.Add(time.Duration(i) * time.Second / loopFPS)
				if i%loopFPS == 0 {
					data := loopBenchLiveData(i / loopFPS)
					r.RecordSnapshot(data, now)
					r.RenderOutputOverlayInto(overlay, data, now)
					if cached {
						if err := cache.SetOverlay(overlay, now); err != nil {
							b.Fatal(err)
						}
					}
				}
				if cached {
					if _, err := cache.Encode(now); err != nil {
						b.Fatal(err)
					}
					continue
				}
				r.RenderBackgroundInto(canvas, now)
				r.Composite(canvas, overlay)
				if _, err := encoder.Encode(canvas); err != nil {
					b.Fatal(err)
				}
			}
			if cached {
				stats := cache.Stats()
				b.ReportMetric(float64(stats.MCUs)/float64(stats.Frames), "MCUs/frame")
			}
		})
		_ = encoder.Close()
		_ = cache.Close()
	}
}

func BenchmarkLoopPresentedPlain(b *testing.B)  { benchmarkLoopPresented(b, false) }
func BenchmarkLoopPresentedCached(b *testing.B) { benchmarkLoopPresented(b, true) }

// BenchmarkLoopIdle is the cost of drawing the idle layout once.
func BenchmarkLoopIdle(b *testing.B) {
	for name, r := range loopBenchRenderers(b) {
		if !r.HasIdleLayout() {
			continue
		}
		dst := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
		b.Run(name, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				r.RenderIdleInto(dst, loopBenchData, time.Now())
			}
		})
	}
}

// BenchmarkLoopEncode is the cost of encoding a finished frame for the panel.
func BenchmarkLoopEncode(b *testing.B) {
	encoder, err := jpegcodec.NewEncoder(jpegcodec.Config{Width: loopHeight, Height: loopWidth, Quality: 80, Backend: "auto"})
	if err != nil {
		b.Fatal(err)
	}
	defer encoder.Close()
	r := loopBenchRenderers(b)
	var any *Renderer
	for _, candidate := range r {
		any = candidate
		break
	}
	canvas := any.RenderBackground(time.Now())
	b.Logf("encoder: %s", encoder.Name())
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := encoder.Encode(canvas); err != nil {
			b.Fatal(err)
		}
	}
}

func encodePNG(file *os.File, img image.Image) error { return png.Encode(file, img) }
