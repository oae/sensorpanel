package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/oae/sensorpanel/pkg/external"
	"github.com/oae/sensorpanel/pkg/paths"
)

// activityInfo is the desktop activity the "activity" provider reports: whether
// the dashboard is in idle mode and since when the user has been away.
type activityInfo struct {
	Idle  bool
	Since time.Time
}

// activityKey is the part of the provider that decides what a theme draws.
type activityKey struct {
	idle         bool
	since, awayF string
}

func (a activityInfo) key(now time.Time) activityKey {
	if !a.Idle || a.Since.IsZero() {
		return activityKey{idle: a.Idle}
	}
	return activityKey{idle: true, since: a.Since.Format("15:04"), awayF: formatAway(now.Sub(a.Since))}
}

// provider returns the "activity" provider map: idle (bool), idle_since
// ("15:04") and away_for ("3 h 21 min"), the last two empty while active.
func (a activityInfo) provider(now time.Time) map[string]interface{} {
	key := a.key(now)
	return map[string]interface{}{"idle": key.idle, "idle_since": key.since, "away_for": key.awayF}
}

// formatAway renders how long the user has been away: "<1 min", "45 min",
// "2 h", "3 h 21 min".
func formatAway(d time.Duration) string {
	minutes := int(d / time.Minute)
	switch {
	case minutes < 1:
		return "<1 min"
	case minutes < 60:
		return fmt.Sprintf("%d min", minutes)
	case minutes%60 == 0:
		return fmt.Sprintf("%d h", minutes/60)
	}
	return fmt.Sprintf("%d h %d min", minutes/60, minutes%60)
}

// withProviders adds the "external" and "activity" providers to a sensor
// snapshot, in a map the frame state owns so the collector's own is left
// alone. changed reports whether either differs from the previous frame in a
// way that can alter what is drawn. State without a store and without
// provideActivity gets the sensor data back untouched.
func (state *themeFrameState) withProviders(sensor map[string]interface{}, now time.Time) (data map[string]interface{}, changed bool) {
	if state.external == nil && !state.provideActivity {
		return sensor, false
	}
	if state.merged == nil {
		state.merged = make(map[string]interface{}, len(sensor)+2)
	}
	clear(state.merged)
	for key, value := range sensor {
		state.merged[key] = value
	}
	if state.external != nil {
		provider, version := state.external.Provider(now)
		state.merged["external"] = provider
		if version != state.externalVersion {
			state.externalVersion, changed = version, true
		}
	}
	if state.provideActivity {
		key := state.activity.key(now)
		state.merged["activity"] = map[string]interface{}{"idle": key.idle, "idle_since": key.since, "away_for": key.awayF}
		if key != state.activityKey {
			state.activityKey, changed = key, true
		}
	}
	return state.merged, changed
}

// openExternalStore opens the pushed-data store in the state directory. When
// that is not possible the store keeps its data in memory only.
func openExternalStore() *external.Store {
	dir, err := paths.StateDir()
	if err != nil {
		fmt.Printf("Warning: external data will not survive a restart: %v\n", err)
		return external.New()
	}
	store, err := external.Open(filepath.Join(dir, "external.json"))
	if err != nil {
		fmt.Printf("Warning: could not read saved external data: %v\n", err)
	}
	return store
}

var unsafeFileChars = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// historyPath is where a theme's chart history is kept between runs, or ""
// when there is no state directory.
func historyPath(themeName string) string {
	dir, err := paths.StateDir()
	if err != nil {
		return ""
	}
	name := unsafeFileChars.ReplaceAllString(themeName, "_")
	if name == "" || name == "." || name == ".." {
		name = "theme"
	}
	return filepath.Join(dir, "history", name+".json")
}

// saveHistory writes the chart history of the runtime's theme when it changed.
func (r *nativeRuntime) saveHistory(now time.Time) {
	if r == nil || r.renderer == nil || r.historyPath == "" {
		return
	}
	if _, err := r.renderer.SaveHistory(r.historyPath, now); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not save chart history: %v\n", err)
	}
}
