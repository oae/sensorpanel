package nativerender

import (
	"bytes"
	"fmt"
	"image"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oae/sensorpanel/pkg/jpegcodec"
)

// frameCacheData returns provider data that changes from step to step the way
// a dashboard's does: numbers every step, texts and visibility now and then.
func frameCacheData(rng *rand.Rand, step int) map[string]interface{} {
	alerts, waiting := 0.0, 0.0
	if step/5%2 == 1 {
		alerts = 1
	}
	if step/7%2 == 1 {
		waiting = 2
	}
	onOff, chips := []string{"on", "off"}, []string{"ok", "warn", "off", "zz", "busy"}
	families := []string{"fable", "haiku", "gpt", "other"}
	state := []string{"ok", "working", "needs_you", "problem"}[step/4%4]
	external := map[string]interface{}{
		"office_temp": 20 + float64(rng.Intn(60))/10, "pc_power_w": float64(150 + rng.Intn(300)),
		"claude_5h_pct": float64(step % 100), "claude_week_pct": 11.0, "claude_5h_reset": "21:10",
		"claude_week_left": float64(90 - step%50), "claude_week_pace": 60.0, "claude_week_ok": true,
		"claude_week_status": "on pace", "claude_week_reset": "Mon 09:00",
		"claude_fable_left": 40.0, "claude_fable_pace": 55.0, "claude_fable_over": true,
		"claude_fable_status": "over pace", "claude_fable_reset": "Tue 10:00",
		"agents_waiting": waiting, "agents_text": fmt.Sprintf("%d agents waiting for input", int(waiting)),
		"agents_active": 2.0, "agent1_title": fmt.Sprintf("Thread %d", step/3), "agent1_status": "Working",
		"agent1_busy": true, "agent1_where": "panel · host", "agent2_title": "Review", "agent2_status": "Needs input",
		"agent2_input": step/4%2 == 0, "agent2_wait": step/4%2 == 1, "agent2_where": "repo · host",
		"alert_count": alerts, "alert1_title": "Charge the car", "alert1_detail": "26% left, 90 km",
		"event1_time": "20:11", "event1_text": "Agent finished", "event1_detail": fmt.Sprintf("Job %d", step/6),
		"event2_time": "19:02", "event2_text": "Game started", "event2_detail": "Something",
		"next_episode": "Thu 03:00", "next_episode_show": "A Show",
		// The limits, token rates and banner of Night Flight: rings and charts
		// that move every step, a state that swaps its pill and chips.
		"claude_reset_in": "16h 4m", "codex_reset_in": "4h 10m",
		"codex_session_left": float64(100 - step%30), "codex_week_left": 99.0,
		"codex_a1_session": float64(100 - step%90), "codex_a2_session": 100.0, "codex_a3_session": 100.0,
		"codex_a1_week": 98.0, "codex_a2_week": 100.0, "codex_a3_week": float64(step % 101),
		"tok_total": float64(rng.Intn(900)), "model_count": 4.0,
		"m1_name": "claude-opus-5-5", "m1_family": "opus", "m1_rate": float64(rng.Intn(400)), "m1_on": "on", "m1_today": "1.5M today",
		"m2_name": "model-" + families[step/5%len(families)], "m2_family": families[step/5%len(families)],
		"m2_rate": float64(rng.Intn(300)), "m2_on": "on", "m2_today": fmt.Sprintf("%dK today", step),
		"m3_name": "claude-sonnet-5-5", "m3_family": "sonnet", "m3_rate": 0.0, "m3_on": onOff[step/6%2], "m3_today": "6.1K today",
		"m4_name": "deepseek-v4.1-flash", "m4_family": "other", "m4_rate": float64(rng.Intn(200)), "m4_on": onOff[step/9%2], "m4_today": "8.0M today",
		"banner_state": state, "banner_pill": strings.ToUpper(state), "banner_when": "09:00",
		"banner_line1": fmt.Sprintf("Line %d of the banner.", step/4), "banner_line2": "Six of six jobs, 651 GB.",
		"chip_ha": "ok", "chip_servarr": chips[step/3%len(chips)], "chip_backups": "busy", "chip_saber": "zz",
	}
	return map[string]interface{}{
		"cpu":        map[string]interface{}{"name": "CPU", "load": float64(rng.Intn(100)), "temperature": float64(40 + rng.Intn(40)), "frequency": 4800.0, "fan_speed": 1200.0},
		"nvidia_gpu": map[string]interface{}{"name": "GPU", "load": float64(rng.Intn(100)), "temperature": float64(40 + rng.Intn(30)), "power": float64(rng.Intn(300)), "memory_used": 2558.0, "memory_total": 24564.0},
		"memory":     map[string]interface{}{"percent": 26.0, "used": float64(24000 + rng.Intn(500)), "total": 95408.0},
		"disk":       map[string]interface{}{"_items": []interface{}{map[string]interface{}{"mount": "/", "percent": 65.0}}},
		"network":    map[string]interface{}{"_items": []interface{}{map[string]interface{}{"interface": "e", "rx_rate": float64(rng.Intn(3e6)), "tx_rate": float64(rng.Intn(3e5))}}},
		"external":   external,
		"activity":   map[string]interface{}{"idle": false, "idle_since": "", "away_for": ""},
	}
}

// checkFrameCache drives a renderer through frames loops' worth of the run
// loop's work and requires every cached frame to equal the plain path's JPEG.
func checkFrameCache(t *testing.T, r *Renderer, backend string, frames int, still bool) FrameCacheStats {
	t.Helper()
	plain, err := jpegcodec.NewEncoder(jpegcodec.Config{Width: r.OutputWidth(), Height: r.OutputHeight(), Quality: 80, Backend: backend})
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	if r.backgroundDecoder == nil {
		// A build without TurboJPEG has no reusable background decoder.
		t.Skip("the renderer has no background decoder in this build")
	}
	cache, err := r.NewFrameCache(80, backend)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	rng := rand.New(rand.NewSource(7))
	overlay := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
	canvas := image.NewRGBA(overlay.Rect)
	now := time.Date(2026, 3, 4, 20, 58, 30, 0, time.Local)
	step := 0
	for frame := 0; frame < frames; frame++ {
		// A new overlay about once a second; none during the still stretch.
		quiet := still && frame > frames/3 && frame < frames/3+2*r.BackgroundFrameCount()
		if frame == 0 || (frame%24 == 0 && !quiet) {
			data := frameCacheData(rng, step)
			step++
			r.RecordSnapshot(data, now)
			r.RenderOutputOverlayInto(overlay, data, now)
			if err := cache.SetOverlay(overlay, now); err != nil {
				t.Fatal(err)
			}
		}
		got, err := cache.Encode(now)
		if err != nil {
			t.Fatalf("frame %d: %v", frame, err)
		}
		r.RenderBackgroundInto(canvas, now)
		r.Composite(canvas, overlay)
		want, err := plain.Encode(canvas)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("frame %d (loop frame %d): cached JPEG differs from the plain one (%d vs %d bytes)",
				frame, r.backgroundIndex(now), len(got), len(want))
		}
		// The run loop's clock: mostly one frame on, sometimes the same frame
		// again or a skipped one.
		switch rng.Intn(20) {
		case 0:
		case 1:
			now = now.Add(2 * time.Second / loopFPS)
		default:
			now = now.Add(time.Second / loopFPS)
		}
	}
	return cache.Stats()
}

func frameCacheBackends() []string {
	backends := []string{"stdlib"}
	if encoder, err := jpegcodec.NewEncoder(jpegcodec.Config{Width: 16, Height: 16, Quality: 80, Backend: "turbo"}); err == nil {
		_ = encoder.Close()
		backends = append(backends, "turbo")
	}
	return backends
}

func TestFrameCacheMatchesPlainPath(t *testing.T) {
	dir := loopBenchDir(t)
	for _, backend := range frameCacheBackends() {
		frames := 700
		if backend == "stdlib" {
			frames = 330
		}
		t.Run(backend, func(t *testing.T) {
			r := newLoopRenderer(t, loopThemeV2(), dir)
			stats := checkFrameCache(t, r, backend, frames, true)
			if stats.FullFrames >= stats.Frames {
				t.Fatalf("no frame was spliced: %+v", stats)
			}
		})
	}
}

// The repository's Night Flight theme, when its frames are present.
func TestFrameCacheNightFlight(t *testing.T) {
	dir := filepath.Join("..", "..", "themes", "night-flight")
	theme, err := Load(filepath.Join(dir, "native.theme.json"))
	if err != nil {
		t.Skip("no Night Flight theme")
	}
	if _, err := os.Stat(filepath.Join(dir, "assets", "background", "frame_0144.jpg")); err != nil {
		t.Skip("no Night Flight frames")
	}
	backends := frameCacheBackends()
	backend := backends[len(backends)-1]
	frames := 600
	if backend == "stdlib" || testing.Short() {
		frames = 200
	}
	r := newLoopRenderer(t, theme, dir)
	stats := checkFrameCache(t, r, backend, frames, false)
	t.Logf("%s: %+v", backend, stats)
}

func TestFrameCacheNeedsAnAnimatedWireBackground(t *testing.T) {
	r := New(loopThemeV2(), loopWidth, loopHeight)
	if _, err := r.NewFrameCache(80, "auto"); err == nil {
		t.Fatal("a renderer without wire output got a frame cache")
	}
}

// When most of the overlay keeps changing the cache steps aside, and it comes
// back once a loop has passed without such changes, also when nothing calls
// Encode or SetOverlay in between.
func TestFrameCacheWorthwhile(t *testing.T) {
	r := newLoopRenderer(t, loopThemeV2(), loopBenchDir(t))
	if r.backgroundDecoder == nil {
		t.Skip("the renderer has no background decoder in this build")
	}
	cache, err := r.NewFrameCache(80, "auto")
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	now := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	if cache.Worthwhile(now) {
		t.Fatal("worthwhile without an overlay")
	}
	overlay := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
	if err := cache.SetOverlay(overlay, now); err != nil {
		t.Fatal(err)
	}
	if !cache.Worthwhile(now) {
		t.Fatal("the first overlay must not count as a change")
	}
	for i := range overlay.Pix {
		overlay.Pix[i] = 200 // everything changes
	}
	now = now.Add(time.Second)
	if err := cache.SetOverlay(overlay, now); err != nil {
		t.Fatal(err)
	}
	if cache.Worthwhile(now) || cache.Worthwhile(now.Add(3*time.Second)) {
		t.Fatal("worthwhile while the whole overlay changed within the loop")
	}
	loop := time.Duration(r.BackgroundFrameCount()) * time.Second / loopFPS
	if !cache.Worthwhile(now.Add(loop + time.Second)) {
		t.Fatal("not worthwhile a loop after the last change")
	}
	overlay.Pix[0] = 1 // a small change keeps it worthwhile
	later := now.Add(loop + 2*time.Second)
	if err := cache.SetOverlay(overlay, later); err != nil {
		t.Fatal(err)
	}
	if !cache.Worthwhile(later) {
		t.Fatal("one changed MCU made the cache step aside")
	}
}
