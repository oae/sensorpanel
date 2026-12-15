package nativerender

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func fallbackTheme(frames int) *Theme {
	return &Theme{
		Name:       "fallback",
		Width:      64,
		Height:     32,
		Background: "#112233",
		BackgroundSequence: &BackgroundSequence{
			Path:    "assets/background",
			Pattern: "frame_%04d.jpg",
			FPS:     24,
			Opacity: 1,
			Frames:  frames,
		},
	}
}

func assertStaticFallback(t *testing.T, r *Renderer) {
	t.Helper()
	if n := r.BackgroundFrameCount(); n != 0 {
		t.Fatalf("BackgroundFrameCount = %d, want 0", n)
	}
	if fps := r.PreferredFPS(); fps != 0 {
		t.Fatalf("PreferredFPS = %v, want 0 so the run loop treats the theme as static", fps)
	}
}

func TestLoadBackgroundSequenceMissingDirFallsBackToStatic(t *testing.T) {
	for _, frames := range []int{0, 10} {
		r := New(fallbackTheme(frames), 64, 32)
		if err := r.LoadBackgroundSequence(t.TempDir()); err != nil {
			t.Fatalf("frames=%d: unexpected error: %v", frames, err)
		}
		assertStaticFallback(t, r)
		if img := r.RenderBackground(time.Now()); img == nil {
			t.Fatalf("frames=%d: nil background after fallback", frames)
		}
	}
}

func TestLoadBackgroundSequenceEmptyDirFallsBackToStatic(t *testing.T) {
	base := t.TempDir()
	if err := os.MkdirAll(filepath.Join(base, "assets", "background"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := New(fallbackTheme(0), 64, 32)
	if err := r.LoadBackgroundSequence(base); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertStaticFallback(t, r)
}
