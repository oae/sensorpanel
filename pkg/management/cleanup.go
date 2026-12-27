package management

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/oae/sensorpanel/pkg/nativerender"
	"github.com/oae/sensorpanel/pkg/paths"
)

const (
	cleanupInterval = 6 * time.Hour
	// generatedGrace is how long processed media stay after the theme stopped
	// using them, so that undo in an open Studio still finds them.
	generatedGrace = 24 * time.Hour
	// backgroundCacheAge is how long the panel-oriented copies of a background
	// stay after a theme with it was last loaded.
	backgroundCacheAge = 7 * 24 * time.Hour
)

var (
	// generatedName is a directory jobManager.run made, named by randomID.
	generatedName = regexp.MustCompile(`^[0-9a-f]{16}$`)
	// unfinishedName is one that a job left behind when the process was killed.
	unfinishedName = regexp.MustCompile(`^\.[0-9a-f]{16}\.tmp$`)
	// generatedReference finds such names in a theme file.
	generatedReference = regexp.MustCompile(`assets/generated/([0-9a-f]{16})\b`)
)

// cleanLoop removes what Studio no longer needs, now and then until ctx ends.
func (s *Server) cleanLoop(ctx context.Context) {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for {
		s.clean(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) clean(now time.Time) {
	if root, err := paths.ThemesDir(); err == nil {
		themes, _ := os.ReadDir(root)
		for _, entry := range themes {
			removed, err := s.cleanTheme(filepath.Join(root, entry.Name()), now.Add(-generatedGrace))
			if err != nil {
				log.Printf("studio cleanup: theme %s: %v", entry.Name(), err)
			}
			if removed > 0 {
				log.Printf("studio cleanup: theme %s: removed %d unused media", entry.Name(), removed)
			}
		}
	}
	removed, err := nativerender.PruneBackgroundCache(now.Add(-backgroundCacheAge))
	if err != nil {
		log.Printf("studio cleanup: background cache: %v", err)
	}
	if removed > 0 {
		log.Printf("studio cleanup: removed %d unused backgrounds from the cache", removed)
	}
}

// cleanTheme removes processed media that no theme file mentions and that were
// neither made nor in use after before, and the remains of interrupted jobs and
// uploads. Finished uploads stay: they may be the user's only copy.
func (s *Server) cleanTheme(root string, before time.Time) (int, error) {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	removed := 0
	remove := func(entry fs.DirEntry, path string) error {
		info, err := entry.Info()
		if err != nil || !info.ModTime().Before(before) {
			return err
		}
		if err := os.RemoveAll(path); err != nil {
			return err
		}
		removed++
		return nil
	}
	var failed error

	sources := filepath.Join(root, "assets", "source")
	uploads, _ := os.ReadDir(sources)
	for _, entry := range uploads {
		if entry.Type().IsRegular() && filepath.Ext(entry.Name()) == ".part" {
			failed = errors.Join(failed, remove(entry, filepath.Join(sources, entry.Name())))
		}
	}

	generated := filepath.Join(root, "assets", "generated")
	entries, err := os.ReadDir(generated)
	if errors.Is(err, fs.ErrNotExist) {
		return removed, failed
	}
	if err != nil {
		return removed, errors.Join(failed, err)
	}
	// Any JSON file next to the theme counts, whoever wrote it. When one cannot
	// be read, nothing is known to be unused.
	files, err := filepath.Glob(filepath.Join(root, "*.json"))
	if err != nil {
		return removed, errors.Join(failed, err)
	}
	var mentions []byte
	native := false
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return removed, errors.Join(failed, err)
		}
		mentions = append(append(mentions, data...), '\n')
		native = native || filepath.Base(file) == "native.theme.json"
	}
	if !native {
		return removed, failed
	}
	for _, entry := range entries {
		name := entry.Name()
		unused := unfinishedName.MatchString(name) ||
			generatedName.MatchString(name) && !bytes.Contains(mentions, []byte(name))
		if entry.IsDir() && unused {
			failed = errors.Join(failed, remove(entry, filepath.Join(generated, name)))
		}
	}
	return removed, failed
}

// replaceThemeFile writes a theme file. The processed media the old one used
// count as used until now, which starts their grace period.
func (s *Server) replaceThemeFile(path string, body []byte) error {
	s.filesMu.Lock()
	defer s.filesMu.Unlock()
	if old, err := os.ReadFile(path); err == nil {
		now := time.Now()
		for _, match := range generatedReference.FindAllSubmatch(old, -1) {
			dir := filepath.Join(filepath.Dir(path), "assets", "generated", string(match[1]))
			_ = os.Chtimes(dir, now, now)
		}
	}
	return atomicWrite(path, body, 0o644)
}

// reuseUpload returns the file next to path that already holds the same
// content, after removing path, or path when there is none.
func (s *Server) reuseUpload(path string) (string, error) {
	s.filesMu.Lock() // or two equal uploads could each give way to the other
	defer s.filesMu.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		other := filepath.Join(filepath.Dir(path), entry.Name())
		if other == path || !entry.Type().IsRegular() || filepath.Ext(other) != filepath.Ext(path) {
			continue
		}
		if existing, err := entry.Info(); err != nil || existing.Size() != info.Size() {
			continue
		}
		if same, err := sameContent(path, other); err != nil || !same {
			continue // keeping a copy too many does no harm
		}
		return other, os.Remove(path)
	}
	return path, nil
}

func sameContent(a, b string) (bool, error) {
	first, err := os.Open(a)
	if err != nil {
		return false, err
	}
	defer first.Close()
	second, err := os.Open(b)
	if err != nil {
		return false, err
	}
	defer second.Close()
	left, right := make([]byte, 256<<10), make([]byte, 256<<10)
	for {
		n, errA := io.ReadFull(first, left)
		m, errB := io.ReadFull(second, right)
		if !bytes.Equal(left[:n], right[:m]) {
			return false, nil
		}
		endA := errA == io.EOF || errA == io.ErrUnexpectedEOF
		endB := errB == io.EOF || errB == io.ErrUnexpectedEOF
		switch {
		case endA && endB:
			return true, nil
		case errA != nil && !endA:
			return false, errA
		case errB != nil && !endB:
			return false, errB
		case endA != endB:
			return false, nil
		}
	}
}
