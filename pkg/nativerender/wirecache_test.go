package nativerender

import (
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneBackgroundCacheKeepsWhatIsUsed(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if removed, err := PruneBackgroundCache(time.Now()); removed != 0 || err != nil {
		t.Fatalf("without a cache: removed %d, %v", removed, err)
	}
	load := func() *Renderer {
		t.Helper()
		dir := t.TempDir()
		file, err := os.Create(filepath.Join(dir, "frame_0001.jpg"))
		if err != nil {
			t.Fatal(err)
		}
		if err := jpeg.Encode(file, image.NewRGBA(image.Rect(0, 0, 32, 16)), nil); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		r := New(&Theme{Background: "#000000", BackgroundSequence: &BackgroundSequence{
			Path: dir, Pattern: "frame_%04d.jpg", Frames: 1, FPS: 1, Opacity: 1,
		}}, 32, 16)
		if err := r.ConfigureWire(16, 32, 90); err != nil {
			t.Fatal(err)
		}
		if err := r.LoadBackgroundSequence(dir); err != nil {
			t.Fatal(err)
		}
		if r.wireCacheDir == "" || filepath.Dir(r.backgroundPaths[0]) != r.wireCacheDir {
			t.Fatalf("frames %v are not in the held directory %q", r.backgroundPaths, r.wireCacheDir)
		}
		return r
	}
	exists := func(dir string) bool {
		_, err := os.Stat(dir)
		return err == nil
	}

	shown, replaced := load(), load()
	defer shown.Close()
	shownDir, replacedDir := shown.wireCacheDir, replaced.wireCacheDir
	if err := replaced.Close(); err != nil {
		t.Fatal(err)
	}
	if err := replaced.Close(); err != nil { // closing twice releases once
		t.Fatal(err)
	}

	if removed, err := PruneBackgroundCache(time.Now().Add(-time.Hour)); removed != 0 || err != nil {
		t.Fatalf("recently used: removed %d, %v", removed, err)
	}
	old := time.Now().Add(-48 * time.Hour)
	for _, dir := range []string{shownDir, replacedDir} {
		if err := os.Chtimes(dir, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if removed, err := PruneBackgroundCache(time.Now().Add(-time.Hour)); removed != 1 || err != nil {
		t.Fatalf("removed %d, %v, want 1", removed, err)
	}
	if !exists(shownDir) || exists(replacedDir) {
		t.Fatalf("shown kept: %v, replaced kept: %v", exists(shownDir), exists(replacedDir))
	}

	// Loading it again counts as use, although its frames are there already.
	if err := shown.LoadBackgroundSequence(shown.theme.BackgroundSequence.Path); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(shownDir); err != nil || time.Since(info.ModTime()) > time.Hour {
		t.Fatalf("loading did not mark the directory as used: %v", err)
	}
	if n := wireCacheUse.renderers[shownDir]; n != 1 {
		t.Fatalf("directory is held %d times by one renderer", n)
	}
}
