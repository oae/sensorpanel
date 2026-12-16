package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"time"

	"github.com/oae/sensorpanel/pkg/external"
	"github.com/oae/sensorpanel/pkg/nativerender"
	"github.com/oae/sensorpanel/pkg/paths"
)

// nativeSnapshotOptions say how 'theme snapshot-native' fills the theme.
type nativeSnapshotOptions struct {
	Idle        bool      // draw the idle screen instead of the active dashboard
	ExternalFn  string    // a push document (see 'external push') to show
	DataFn      string    // JSON of providers to use instead of the live sensors
	At          time.Time // the clock of the frame
	DemoHistory bool      // fill chart history with a made-up curve
	Live        bool      // show what the running dashboard shows: its saved chart history and external data

	Clip      string // lay a frame of this clip over the background
	ClipStart int    // loop frame the clip starts at, -1 for its first start
	ClipFrame int    // frame of the clip; -1 for the first, or the clock's for a track
	Talking   bool   // set external.talking
}

// snapshotData returns the provider map a snapshot renders: the sensors given,
// replaced by the data file when there is one, plus the external and activity
// providers.
func snapshotData(sensors map[string]interface{}, options nativeSnapshotOptions) (map[string]interface{}, error) {
	data := map[string]interface{}{}
	for key, value := range sensors {
		data[key] = value
	}
	if options.DataFn != "" {
		raw, err := os.ReadFile(options.DataFn)
		if err != nil {
			return nil, err
		}
		fromFile := map[string]interface{}{}
		if err := json.Unmarshal(raw, &fromFile); err != nil {
			return nil, fmt.Errorf("parse %s: %w", options.DataFn, err)
		}
		data = fromFile
	}
	store := external.New()
	if options.Live {
		saved, err := readSavedExternal(options.At)
		if err != nil {
			return nil, err
		}
		store = saved
	}
	store.SetClock(func() time.Time { return options.At })
	if options.ExternalFn != "" {
		raw, err := os.ReadFile(options.ExternalFn)
		if err != nil {
			return nil, err
		}
		var push external.Push
		if err := json.Unmarshal(raw, &push); err != nil {
			return nil, fmt.Errorf("parse %s: %w", options.ExternalFn, err)
		}
		if err := store.Push(push); err != nil {
			return nil, fmt.Errorf("%s: %w", options.ExternalFn, err)
		}
	}
	provided, _ := store.Provider(options.At)
	if existing, ok := data["external"].(map[string]interface{}); ok {
		for key, value := range existing { // values given in the data file win
			provided = copyWith(provided, key, value)
		}
	}
	if options.Talking {
		provided = copyWith(provided, "talking", true)
	}
	data["external"] = provided
	activity := activityInfo{Idle: options.Idle, Since: options.At.Add(-(3*time.Hour + 21*time.Minute))}.provider(options.At)
	if existing, ok := data["activity"].(map[string]interface{}); ok {
		for key, value := range existing {
			activity[key] = value
		}
	}
	data["activity"] = activity
	return data, nil
}

// readSavedExternal loads the data the running dashboard keeps in the state
// directory. It reads a copy, so the dashboard's own file is never written.
func readSavedExternal(now time.Time) (*external.Store, error) {
	dir, err := paths.StateDir()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "external.json"))
	if errors.Is(err, os.ErrNotExist) {
		return external.New(), nil
	}
	if err != nil {
		return nil, err
	}
	temp, err := os.MkdirTemp("", "sensorpanel-snapshot-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(temp)
	copyPath := filepath.Join(temp, "external.json")
	if err := os.WriteFile(copyPath, raw, 0o600); err != nil {
		return nil, err
	}
	return external.OpenWithClock(copyPath, func() time.Time { return now })
}

func copyWith(source map[string]interface{}, key string, value interface{}) map[string]interface{} {
	result := make(map[string]interface{}, len(source)+1)
	for k, v := range source {
		result[k] = v
	}
	result[key] = value
	return result
}

// renderNativeSnapshot draws one frame of a loaded native theme.
func renderNativeSnapshot(render *nativerender.Renderer, data map[string]interface{}, options nativeSnapshotOptions) (*image.RGBA, error) {
	if options.Idle && (options.Clip != "" || options.Talking) {
		return nil, errors.New("clips are part of the active dashboard, not of the idle screen")
	}
	if options.DemoHistory {
		render.FillDemoHistory(options.At)
	}
	render.RecordSnapshot(data, options.At)
	if !options.Idle {
		return renderActiveSnapshot(render, data, options)
	}
	if render.HasIdleLayout() {
		img := image.NewRGBA(image.Rect(0, 0, render.OutputWidth(), render.OutputHeight()))
		render.RenderIdleInto(img, data, options.At)
		return img, nil
	}
	return render.RenderLowPower(data, options.At), nil
}

func renderActiveSnapshot(render *nativerender.Renderer, data map[string]interface{}, options nativeSnapshotOptions) (*image.RGBA, error) {
	clip, show, err := snapshotClip(render, data, options)
	if err != nil {
		return nil, err
	}
	if !show {
		return render.Render(data, options.At), nil
	}
	picture, err := render.ClipPicture(clip)
	if err != nil {
		return nil, err
	}
	// The clip brings its own loop frame; the clock on the dashboard stays.
	background := render.LoopFrameTime(options.At, clip.Start+clip.Frame)
	img := render.RenderBackground(background)
	render.DrawClip(img, picture)
	render.Composite(img, render.RenderOverlay(data, options.At))
	return img, nil
}

// snapshotClip returns the clip frame the options ask for: a named clip, or
// the track that the data calls for.
func snapshotClip(render *nativerender.Renderer, data map[string]interface{}, options nativeSnapshotOptions) (nativerender.ClipFrame, bool, error) {
	if options.Clip == "" {
		clip, ok := render.ActiveTrack(options.At, data)
		if !ok && options.Talking {
			return clip, false, errors.New("--talking: the theme has no rendered track for external.talking")
		}
		if ok && options.ClipFrame >= 0 {
			clip.Frame = options.ClipFrame
		}
		return clip, ok, nil
	}
	starts, _, ok := render.ClipStarts(options.Clip)
	if !ok {
		return nativerender.ClipFrame{}, false, fmt.Errorf("the theme has no rendered clip %q", options.Clip)
	}
	clip := nativerender.ClipFrame{Clip: options.Clip, Start: starts[0], Frame: max(options.ClipFrame, 0)}
	if options.ClipStart >= 0 {
		clip.Start = options.ClipStart
	}
	return clip, true, nil
}
