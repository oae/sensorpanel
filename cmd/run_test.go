package cmd

import (
	"testing"
	"time"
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
