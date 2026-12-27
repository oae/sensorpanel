package nativerender

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	apppaths "github.com/oae/sensorpanel/pkg/paths"
)

// wireCacheUse counts the renderers of this process that show frames from
// each directory of the wire background cache. A renderer may read its frames
// for as long as it lives, so PruneBackgroundCache leaves those alone.
var wireCacheUse = struct {
	sync.Mutex
	renderers map[string]int
}{renderers: make(map[string]int)}

// wireCacheRoot is the directory with one directory of frames, turned to the
// panel's orientation, per background sequence.
func wireCacheRoot() (string, error) {
	cache, err := apppaths.CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "native-background"), nil
}

// holdWireCache makes dir the cache directory r uses, creating it if needed.
// Its modification time becomes the time of its last use.
func (r *Renderer) holdWireCache(dir string) error {
	r.releaseWireCache()
	wireCacheUse.Lock()
	defer wireCacheUse.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	now := time.Now()
	_ = os.Chtimes(dir, now, now)
	wireCacheUse.renderers[dir]++
	r.wireCacheDir = dir
	return nil
}

func (r *Renderer) releaseWireCache() {
	if r.wireCacheDir == "" {
		return
	}
	wireCacheUse.Lock()
	defer wireCacheUse.Unlock()
	if wireCacheUse.renderers[r.wireCacheDir]--; wireCacheUse.renderers[r.wireCacheDir] <= 0 {
		delete(wireCacheUse.renderers, r.wireCacheDir)
	}
	r.wireCacheDir = ""
}

// PruneBackgroundCache removes the cached wire frames of backgrounds that no
// renderer of this process uses and none was loaded from since before. They
// are made again when a theme needs them. It returns how many backgrounds were
// removed.
func PruneBackgroundCache(before time.Time) (int, error) {
	root, err := wireCacheRoot()
	if err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	removed := 0
	var failed error
	for _, entry := range entries {
		dir := filepath.Join(root, entry.Name())
		if !entry.IsDir() {
			continue
		}
		done, err := removeUnusedWireCache(dir, before)
		if done {
			removed++
		}
		failed = errors.Join(failed, err)
	}
	return removed, failed
}

func removeUnusedWireCache(dir string, before time.Time) (bool, error) {
	wireCacheUse.Lock() // so that no renderer starts to use dir meanwhile
	defer wireCacheUse.Unlock()
	info, err := os.Stat(dir)
	if err != nil || wireCacheUse.renderers[dir] > 0 || !info.ModTime().Before(before) {
		return false, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return false, err
	}
	return true, nil
}
