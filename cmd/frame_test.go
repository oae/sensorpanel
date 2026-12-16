package cmd

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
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
	idle, err := renderNativeSnapshot(render, data, options)
	if err != nil {
		t.Fatal(err)
	}
	if count(idle, color.RGBA{0, 255, 0, 255}) == 0 || count(idle, color.RGBA{255, 0, 0, 255}) != 0 {
		t.Fatal("--idle did not draw the idle layout")
	}
	options.Idle = false
	active, err := renderNativeSnapshot(render, data, options)
	if err != nil {
		t.Fatal(err)
	}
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

// loadClipTheme writes a 32x32 theme with a black two-frame loop, a white clip
// "wave" and a white talk track, and loads it.
func loadClipTheme(t *testing.T) *nativerender.Renderer {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir := t.TempDir()
	write := func(path string, data []byte) {
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A picture of 16 px tiles in a row, each of one shade.
	picture := func(path string, width, height int, shades ...uint8) {
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		for i := range img.Pix {
			img.Pix[i] = shades[min(i%img.Stride/64, len(shades)-1)]
		}
		var out bytes.Buffer
		if err := jpeg.Encode(&out, img, nil); err != nil {
			t.Fatal(err)
		}
		write(path, out.Bytes())
	}
	picture("loop/frame_0001.jpg", 32, 32, 0)
	picture("loop/frame_0002.jpg", 32, 32, 0)
	for clip, cell := range map[string]byte{"wave": 0, "talk": 3} {
		picture("clips/"+clip+"/sheet_0000.jpg", 512, 16, 100, 255)
		// Both frames show one tile, each a new one, in the same cell.
		var list bytes.Buffer
		packer := gzip.NewWriter(&list)
		_, _ = packer.Write([]byte{1, cell, 0, 1, cell, 0})
		_ = packer.Close()
		write("clips/"+clip+"/tiles.gz", list.Bytes())
	}
	write("clips/clips.json", []byte(`{"version": 2, "width": 32, "height": 32, "loop_frames": 2, "clips": [
		{"id": "wave", "frames": 2, "starts": [0], "dir": "wave", "tiles": 2},
		{"id": "talk", "frames": 2, "track": true, "starts": [0], "dir": "talk", "tiles": 2}]}`))
	definition := &nativerender.Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: 32, Height: 32, Canvas: &nativerender.Canvas{Width: 32, Height: 32},
		BackgroundSequence: &nativerender.BackgroundSequence{Path: "loop", Pattern: "frame_%04d.jpg", Frames: 2, FPS: 24, Opacity: 1},
		Clips: &nativerender.Clips{
			Manifest: "clips/clips.json",
			Reaction: &nativerender.ReactionClips{
				Clip:     nativerender.Binding{Provider: "external", Field: "react"},
				Sequence: nativerender.Binding{Provider: "external", Field: "react_seq"},
			},
			Tracks: []nativerender.TrackClip{{Clip: "talk", While: nativerender.Binding{Provider: "external", Field: "talking"}}},
		},
	}
	if err := definition.Validate(); err != nil {
		t.Fatal(err)
	}
	render := nativerender.New(definition, 32, 32)
	t.Cleanup(func() { _ = render.Close() })
	if err := render.LoadBackgroundSequence(dir); err != nil {
		t.Fatal(err)
	}
	if err := render.LoadClips(dir); err != nil {
		t.Fatal(err)
	}
	return render
}

func TestSnapshotOfClips(t *testing.T) {
	render := loadClipTheme(t)
	at := time.Date(2026, 12, 15, 20, 30, 0, 0, time.UTC)
	white := color.RGBA{255, 255, 255, 255}
	draw := func(options nativeSnapshotOptions) (*image.RGBA, error) {
		options.At = at
		data, err := snapshotData(nil, options)
		if err != nil {
			t.Fatal(err)
		}
		return renderNativeSnapshot(render, data, options)
	}
	img, err := draw(nativeSnapshotOptions{ClipStart: -1, ClipFrame: -1})
	if err != nil || count(img, color.RGBA{0, 0, 0, 255}) != 32*32 {
		t.Fatalf("a plain snapshot shows a clip (%v)", err)
	}
	img, err = draw(nativeSnapshotOptions{Clip: "wave", ClipStart: -1, ClipFrame: 1})
	if err != nil || count(img, white) != 256 || img.RGBAAt(0, 0) != white {
		t.Fatalf("--clip wave --clip-frame 1: %v", err)
	}
	img, err = draw(nativeSnapshotOptions{Talking: true, ClipStart: -1, ClipFrame: 1})
	if err != nil || count(img, white) != 256 || img.RGBAAt(31, 31) != white {
		t.Fatalf("--talking: %v", err)
	}
	for _, bad := range []nativeSnapshotOptions{
		{Clip: "none", ClipStart: -1}, {Clip: "wave", ClipStart: 1}, {Clip: "wave", ClipStart: 0, ClipFrame: 2},
		{Clip: "wave", ClipStart: -1, Idle: true}, {Talking: true, Idle: true},
	} {
		if _, err := draw(bad); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
}

// The run loop's frames carry the track pushed data asks for, and none while
// the panel is idle.
func TestRunLoopPlaysClips(t *testing.T) {
	render := loadClipTheme(t)
	collector := sensors.NewCollector(&sensors.Config{EnabledSensors: map[string]bool{}})
	store := external.New()
	state := &themeFrameState{external: store}
	frames := 0
	white := color.RGBA{255, 255, 255, 255}
	gray := color.RGBA{100, 100, 100, 255}
	run := func(idle bool) int {
		_, _ = renderNativeThemeFrame(frameDevice(t), collector, render, state, &frames, idle) // display fails: no device
		return count(state.canvas, white) + count(state.canvas, gray)
	}
	if run(false) != 0 {
		t.Fatal("a clip plays although nothing asks for one")
	}
	if err := store.Push(external.Push{Source: "feeder", Values: map[string]interface{}{"talking": true}}); err != nil {
		t.Fatal(err)
	}
	if got := run(false); got != 256 {
		t.Fatalf("talking changed %d pixels, want 256", got)
	}
	if run(true) != 0 {
		t.Fatal("a clip plays on the idle screen")
	}
}
