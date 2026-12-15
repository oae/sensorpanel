package theme

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"

	"github.com/oae/sensorpanel/pkg/paths"
	"github.com/oae/sensorpanel/themes"
)

// bundledFS is the set of themes shipped inside the binary. Tests replace it.
var bundledFS fs.FS = themes.FS

// InstallLog receives the one-line notice printed when a bundled theme is
// installed on demand. Set to nil to silence it.
var InstallLog = func(msg string) { fmt.Fprintln(os.Stderr, msg) }

// IsBundled reports whether a theme with this name ships inside the binary.
func IsBundled(name string) bool {
	if name == "" || name != path.Base(name) || name == "." || name == ".." {
		return false
	}
	info, err := fs.Stat(bundledFS, name)
	return err == nil && info.IsDir()
}

// BundledNames returns the names of all bundled themes, sorted.
func BundledNames() []string {
	entries, err := fs.ReadDir(bundledFS, ".")
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names
}

// BundledNotInstalled returns bundled themes that have no directory in the
// user's themes directory yet.
func BundledNotInstalled() []string {
	var out []string
	for _, name := range BundledNames() {
		dir, err := paths.ThemeDir(name)
		if err != nil {
			continue
		}
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			out = append(out, name)
		}
	}
	return out
}

// InstallBundled copies a bundled theme into the user's themes directory. It
// never touches an existing directory: the files are staged next to the target
// and renamed into place, which fails if the target already exists.
func InstallBundled(name string) error {
	if !IsBundled(name) {
		return ErrThemeNotFound
	}
	dest, err := paths.ThemeDir(name)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dest); err == nil {
		return ErrThemeExists
	}
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("failed to create themes directory: %w", err)
	}
	stage, err := os.MkdirTemp(parent, "."+name+".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)

	err = fs.WalkDir(bundledFS, name, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := p[len(name):]
		target := filepath.Join(stage, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(bundledFS, p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		return fmt.Errorf("failed to install bundled theme %q: %w", name, err)
	}
	if err := os.Chmod(stage, 0o755); err != nil {
		return err
	}
	if err := os.Rename(stage, dest); err != nil {
		if _, statErr := os.Lstat(dest); statErr == nil {
			return ErrThemeExists
		}
		return fmt.Errorf("failed to install bundled theme %q: %w", name, err)
	}
	if InstallLog != nil {
		InstallLog(fmt.Sprintf("Installed bundled theme %q to %s", name, dest))
	}
	return nil
}
