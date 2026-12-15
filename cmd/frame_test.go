package cmd

import (
	"encoding/json"
	"image"
	"image/color"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oae/sensorpanel/pkg/external"
	"github.com/oae/sensorpanel/pkg/nativerender"
	"github.com/oae/sensorpanel/pkg/panel"
	"github.com/oae/sensorpanel/pkg/sensors"
)

// frameTheme is a small V2 theme with a group, a text binding and an idle
// screen, written as JSON the way a theme author would.
const frameTheme = `{
  "schema_version": 2, "name": "frame", "layout": "freeform_v2", "width": 64, "height": 128,
  "background": "#101820", "text": "#ffffff", "canvas": {"width": 64, "height": 128},
  "groups": {"alert": {"visible_if": {"provider": "external", "field": "alert_count"}}},
  "widgets": [
    {"id": "band", "type": "panel", "group": "alert", "rect": {"x": 0, "y": 60, "width": 64, "height": 20},
     "style": {"background": "#ff0000"}},
    {"id": "title", "type": "value", "group": "alert", "rect": {"x": 2, "y": 62, "width": 60, "height": 16},
     "binding": {"provider": "external", "field": "alert1_title"}, "style": {"font_size": 16, "color": "#ffffff"}}
  ],
  "idle": {"widgets": [
    {"id": "idle-card", "type": "panel", "rect": {"x": 0, "y": 0, "width": 64, "height": 20}, "style": {"background": "#00ff00"}},
    {"id": "away", "type": "value", "rect": {"x": 2, "y": 30, "width": 60, "height": 16},
     "binding": {"provider": "activity", "field": "away_for"}, "style": {"font_size": 16, "color": "#ffffff"}}
  ]}
}`

func loadFrameTheme(t *testing.T) *nativerender.Renderer {
	t.Helper()
	path := filepath.Join(t.TempDir(), "native.theme.json")
	if err := os.WriteFile(path, []byte(frameTheme), 0o644); err != nil {
		t.Fatal(err)
	}
	definition, err := nativerender.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := definition.Validate(); err != nil {
		t.Fatal(err)
	}
	render := nativerender.New(definition, 64, 128)
	t.Cleanup(func() { _ = render.Close() })
	return render
}

func count(img *image.RGBA, want color.RGBA) int {
	n := 0
	for y := 0; y < img.Rect.Dy(); y++ {
		for x := 0; x < img.Rect.Dx(); x++ {
			if img.RGBAAt(x, y) == want {
				n++
			}
		}
	}
	return n
}

// frameDevice is a display that is not open: the frame is rendered and then
// the display call fails, which is all these tests need.
func frameDevice(t *testing.T) *panel.Device {
	t.Helper()
	return panel.NewDeviceWithID(0x0416, 0x5302) // a profile that exists; never opened
}

func TestPushedDataReachesTheRenderedFramesThroughTheAPI(t *testing.T) {
	store := startManagement(t)
	render := loadFrameTheme(t)
	collector := sensors.NewCollector(&sensors.Config{EnabledSensors: map[string]bool{}})
	state := &themeFrameState{external: store, provideActivity: true}
	frames := 0
	red := color.RGBA{255, 0, 0, 255}

	run := func(idle bool) {
		t.Helper()
		state.activity = activityInfo{Idle: idle, Since: time.Now().Add(-(3*time.Hour + 21*time.Minute))}
		_, _ = renderNativeThemeFrame(frameDevice(t), collector, render, state, &frames, idle) // display fails: no device
	}

	// Nothing pushed: the group is hidden.
	run(false)
	if count(state.overlay, red) != 0 {
		t.Fatal("the alert band is drawn before anything was pushed")
	}

	// The same call the feeder makes.
	push, _ := json.Marshal(map[string]any{
		"source": "feeder",
		"alerts": []map[string]any{{"id": "car", "title": "Charge the car", "priority": 5}},
	})
	if _, err := managementRequest(http.MethodPost, "/api/v1/external", push); err != nil {
		t.Fatal(err)
	}
	run(false)
	if got := count(state.overlay, red); got < 64*10 {
		t.Fatalf("the pushed alert did not show the band: %d red pixels", got)
	}

	// An idle panel shows the idle layout in colour, with the away time.
	run(true)
	green := color.RGBA{0, 255, 0, 255}
	if count(state.lowPower, green) == 0 {
		t.Fatal("idle frame does not use the idle layout")
	}
	if count(state.lowPower, color.RGBA{255, 255, 255, 255}) == 0 {
		t.Fatal("the away time was not drawn")
	}
	if count(state.lowPower, red) != 0 {
		t.Fatal("the alert group is part of the idle layout")
	}

	// Clearing the source through the API takes the band away again.
	if _, err := managementRequest(http.MethodDelete, "/api/v1/external?source=feeder", nil); err != nil {
		t.Fatal(err)
	}
	run(false)
	if count(state.overlay, red) != 0 {
		t.Fatal("the band stayed after the source was cleared")
	}
}

func TestIdleFrameRedrawsOnlyWhenWhatItShowsChanges(t *testing.T) {
	store := external.New()
	render := loadFrameTheme(t)
	collector := sensors.NewCollector(&sensors.Config{EnabledSensors: map[string]bool{}})
	state := &themeFrameState{external: store, provideActivity: true}
	frames := 0
	since := time.Now().Add(-5 * time.Minute)
	run := func() {
		state.activity = activityInfo{Idle: true, Since: since}
		_, _ = renderNativeThemeFrame(frameDevice(t), collector, render, state, &frames, true)
	}
	run()
	signature := state.lowPowerSignature
	first := append([]byte(nil), state.lowPower.Pix...)
	if signature == "" {
		t.Fatal("idle frame was not drawn")
	}
	state.lowPower.Pix[0] ^= 0xff // a redraw would repair this pixel
	run()
	if state.lowPowerSignature != signature || state.lowPower.Pix[0] == first[0] {
		t.Fatal("an unchanged idle frame was redrawn")
	}
	// A new "away for" text is a change.
	since = since.Add(-time.Minute)
	run()
	if state.lowPowerSignature == signature {
		t.Fatal("a new 'away for' time did not redraw the idle frame")
	}
}

func TestSnapshotDataAndRendering(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	at := time.Date(2026, 12, 15, 20, 30, 0, 0, time.FixedZone("test", 3*3600))
	options := nativeSnapshotOptions{
		At: at,
		ExternalFn: write("push.json", `{"source":"s","values":{"office_temp":24.1},
			"events":[{"id":"1","at":"2026-12-15T20:11:00+03:00","text":"Agent finished"}],
			"alerts":[{"id":"a","title":"Charge the car"}]}`),
		DataFn: write("data.json", `{"cpu":{"load":37},"activity":{"away_for":"45 min"}}`),
		Idle:   true,
	}
	data, err := snapshotData(map[string]interface{}{"cpu": map[string]interface{}{"load": 99.0}}, options)
	if err != nil {
		t.Fatal(err)
	}
	external := data["external"].(map[string]interface{})
	activity := data["activity"].(map[string]interface{})
	if data["cpu"].(map[string]interface{})["load"] != 37.0 {
		t.Fatal("the data file did not replace the live sensors")
	}
	if external["office_temp"] != 24.1 || external["alert1_title"] != "Charge the car" || external["event1_time"] != "20:11" {
		t.Fatalf("external = %v", external)
	}
	if activity["idle"] != true || activity["away_for"] != "45 min" || activity["idle_since"] != "17:09" {
		t.Fatalf("activity = %v", activity)
	}

	render := loadFrameTheme(t)
	idle := renderNativeSnapshot(render, data, options)
	if count(idle, color.RGBA{0, 255, 0, 255}) == 0 || count(idle, color.RGBA{255, 0, 0, 255}) != 0 {
		t.Fatal("--idle did not draw the idle layout")
	}
	options.Idle = false
	active := renderNativeSnapshot(render, data, options)
	if count(active, color.RGBA{255, 0, 0, 255}) == 0 {
		t.Fatal("the pushed alert did not show the alert group")
	}

	if _, err := snapshotData(nil, nativeSnapshotOptions{At: at, DataFn: filepath.Join(dir, "missing.json")}); err == nil {
		t.Fatal("a missing data file was accepted")
	}
	if _, err := snapshotData(nil, nativeSnapshotOptions{At: at, ExternalFn: write("bad.json", `{"source":"bad name"}`)}); err == nil {
		t.Fatal("an invalid push document was accepted")
	}
}
