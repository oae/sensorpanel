package cmd

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/oae/sensorpanel/pkg/external"
)

func TestNativeActivityPreservesActiveFrameCadence(t *testing.T) {
	state := &themeFrameState{}
	idleSince := time.Now().Add(-10 * time.Second)
	for i := 0; i < 1000; i++ {
		if state.wakeFromIdle("active", &idleSince) {
			t.Fatal("ordinary input requested an unscheduled active frame")
		}
	}
	if !idleSince.IsZero() {
		t.Fatal("activity did not reset the idle countdown")
	}
	if state.forceDisplay {
		t.Fatal("active mouse movement forced a display update")
	}
}

func TestNativeActivityWakesIdleDisplayOnce(t *testing.T) {
	state := &themeFrameState{idleMode: true}
	idleSince := time.Now().Add(-time.Minute)
	if !state.wakeFromIdle("idle", &idleSince) {
		t.Fatal("first input after idle did not request an immediate frame")
	}
	if !state.forceDisplay || !idleSince.IsZero() {
		t.Fatal("wake did not force a frame and clear the idle countdown")
	}
	// The render following the wake changes the current mode to active.
	state.forceDisplay = false
	state.idleMode = false
	for i := 0; i < 1000; i++ {
		if state.wakeFromIdle("active", &idleSince) || state.forceDisplay {
			t.Fatal("input after wake bypassed the active frame deadline")
		}
	}
}

func TestFormatAway(t *testing.T) {
	for duration, want := range map[time.Duration]string{
		0:                                  "<1 min",
		59 * time.Second:                   "<1 min",
		time.Minute:                        "1 min",
		45*time.Minute + 59*time.Second:    "45 min",
		time.Hour:                          "1 h",
		3*time.Hour + 21*time.Minute:       "3 h 21 min",
		3*time.Hour + 21*time.Minute + 59:  "3 h 21 min",
		25*time.Hour + 5*time.Minute:       "25 h 5 min",
		2*time.Hour + 59*time.Minute + 999: "2 h 59 min",
	} {
		if got := formatAway(duration); got != want {
			t.Errorf("formatAway(%v) = %q, want %q", duration, got, want)
		}
	}
}

func TestActivityProvider(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 33, 0, 0, time.Local)
	idle := activityInfo{Idle: true, Since: now.Add(-(3*time.Hour + 21*time.Minute))}.provider(now)
	if idle["idle"] != true || idle["idle_since"] != "17:12" || idle["away_for"] != "3 h 21 min" {
		t.Fatalf("idle provider = %v", idle)
	}
	active := activityInfo{Since: now.Add(-time.Hour)}.provider(now)
	if active["idle"] != false || active["idle_since"] != "" || active["away_for"] != "" {
		t.Fatalf("active provider = %v", active)
	}
}

func TestFrameProvidersLeaveTheSensorMapAlone(t *testing.T) {
	sensorData := map[string]interface{}{"cpu": map[string]interface{}{"load": 1.0}}
	now := time.Date(2026, 12, 15, 20, 33, 0, 0, time.Local)

	plain := &themeFrameState{}
	if data, changed := plain.withProviders(sensorData, now); changed || len(data) != 1 {
		t.Fatalf("state without providers changed the data: %v %v", data, changed)
	}

	store := external.New()
	state := &themeFrameState{external: store, provideActivity: true}
	data, changed := state.withProviders(sensorData, now)
	if !changed {
		t.Fatal("first frame should report new providers")
	}
	if _, ok := sensorData["external"]; ok || len(sensorData) != 1 {
		t.Fatal("the collector's snapshot was modified")
	}
	if data["cpu"] == nil || data["external"] == nil || data["activity"] == nil {
		t.Fatalf("data = %v", data)
	}
	if _, changed = state.withProviders(sensorData, now.Add(time.Second)); changed {
		t.Fatal("nothing changed but the frame says so")
	}

	// A push is a change; so is the user going away, and the passing of a
	// minute while away.
	if err := store.Push(external.Push{Source: "a", Values: map[string]interface{}{"x": 1.0}}); err != nil {
		t.Fatal(err)
	}
	if _, changed = state.withProviders(sensorData, time.Now()); !changed {
		t.Fatal("a push was not noticed")
	}
	state.activity = activityInfo{Idle: true, Since: now}
	if _, changed = state.withProviders(sensorData, now.Add(5*time.Second)); !changed {
		t.Fatal("going idle was not noticed")
	}
	if _, changed = state.withProviders(sensorData, now.Add(30*time.Second)); changed {
		t.Fatal("seconds while away changed the provider")
	}
	if data, changed = state.withProviders(sensorData, now.Add(61*time.Second)); !changed ||
		data["activity"].(map[string]interface{})["away_for"] != "1 min" {
		t.Fatalf("a minute away was not noticed: %v %v", changed, data["activity"])
	}
}

func TestHistoryPathIsInsideTheStateDirectory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	for name, want := range map[string]string{
		"night-flight": "night-flight.json",
		"../evil":      ".._evil.json",
		"a/b c":        "a_b_c.json",
		"":             "theme.json",
		"..":           "theme.json",
	} {
		got := historyPath(name)
		if filepath.Dir(got) != filepath.Join(root, "sensorpanel", "history") || filepath.Base(got) != want {
			t.Errorf("historyPath(%q) = %s", name, got)
		}
	}
}
