package cmd

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"time"

	"github.com/oae/sensorpanel/pkg/external"
	"github.com/oae/sensorpanel/pkg/nativerender"
)

// nativeSnapshotOptions say how 'theme snapshot-native' fills the theme.
type nativeSnapshotOptions struct {
	Idle        bool      // draw the idle screen instead of the active dashboard
	ExternalFn  string    // a push document (see 'external push') to show
	DataFn      string    // JSON of providers to use instead of the live sensors
	At          time.Time // the clock of the frame
	DemoHistory bool      // fill chart history with a made-up curve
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

func copyWith(source map[string]interface{}, key string, value interface{}) map[string]interface{} {
	result := make(map[string]interface{}, len(source)+1)
	for k, v := range source {
		result[k] = v
	}
	result[key] = value
	return result
}

// renderNativeSnapshot draws one frame of a loaded native theme.
func renderNativeSnapshot(render *nativerender.Renderer, data map[string]interface{}, options nativeSnapshotOptions) *image.RGBA {
	if options.DemoHistory {
		render.FillDemoHistory(options.At)
	}
	render.RecordSnapshot(data, options.At)
	if !options.Idle {
		return render.Render(data, options.At)
	}
	if render.HasIdleLayout() {
		img := image.NewRGBA(image.Rect(0, 0, render.OutputWidth(), render.OutputHeight()))
		render.RenderIdleInto(img, data, options.At)
		return img
	}
	return render.RenderLowPower(data, options.At)
}
