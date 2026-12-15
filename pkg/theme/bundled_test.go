package theme

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func isolateData(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dir)
	t.Setenv("HOME", dir)
	var logged []string
	old := InstallLog
	InstallLog = func(m string) { logged = append(logged, m) }
	t.Cleanup(func() { InstallLog = old })
	return dir
}

func TestBundledThemesListed(t *testing.T) {
	names := BundledNames()
	for _, want := range []string{"caelestia", "trofeo"} {
		if !IsBundled(want) {
			t.Errorf("%s should be bundled (have %v)", want, names)
		}
	}
	if IsBundled("../themes") || IsBundled("") || IsBundled("nope") {
		t.Error("IsBundled accepted a bad name")
	}
}

func TestLoadInstallsBundledTheme(t *testing.T) {
	isolateData(t)
	if got := BundledNotInstalled(); len(got) != len(BundledNames()) {
		t.Fatalf("expected all bundled themes not installed, got %v", got)
	}
	th, err := Load("caelestia")
	if err != nil {
		t.Fatal(err)
	}
	if !th.HasNative {
		t.Error("installed caelestia should have native.theme.json")
	}
	for _, f := range []string{"native.theme.json", "assets/wallpaper.jpg", "assets/GoogleSansFlex.ttf"} {
		if _, err := os.Stat(filepath.Join(th.Path, f)); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(th.Path))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			t.Errorf("staging dir left behind: %s", e.Name())
		}
	}
	if strings.Contains(strings.Join(BundledNotInstalled(), ","), "caelestia") {
		t.Error("caelestia should now count as installed")
	}
}

func TestLoadBundledTrofeoHasDistAndLib(t *testing.T) {
	isolateData(t)
	th, err := Load("trofeo")
	if err != nil {
		t.Fatal(err)
	}
	if !th.HasNative || !th.HasDist || !th.HasSrc {
		t.Errorf("trofeo flags native=%v dist=%v src=%v", th.HasNative, th.HasDist, th.HasSrc)
	}
	if _, err := os.Stat(filepath.Join(th.Path, "assets", "background")); err == nil {
		t.Error("video frames must not be bundled")
	}
}

func TestInstallBundledNeverOverwrites(t *testing.T) {
	dir := isolateData(t)
	user := filepath.Join(dir, "sensorpanel", "themes", "caelestia")
	if err := os.MkdirAll(user, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(user, "mine.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InstallBundled("caelestia"); !errors.Is(err, ErrThemeExists) {
		t.Fatalf("want ErrThemeExists, got %v", err)
	}
	if _, err := Load("caelestia"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(marker); string(data) != "keep" {
		t.Error("user theme was modified")
	}
	if _, err := os.Stat(filepath.Join(user, "native.theme.json")); err == nil {
		t.Error("bundled files were merged into an existing user theme")
	}
}

func TestLoadUnknownThemeStillNotFound(t *testing.T) {
	isolateData(t)
	if _, err := Load("does-not-exist"); !errors.Is(err, ErrThemeNotFound) {
		t.Fatalf("got %v", err)
	}
}

func TestCreateBundledNameDoesNotInstall(t *testing.T) {
	dir := isolateData(t)
	if Exists("trofeo") {
		t.Error("Exists must not install or report bundled themes")
	}
	if _, err := os.Stat(filepath.Join(dir, "sensorpanel", "themes", "trofeo")); err == nil {
		t.Error("Exists installed a theme")
	}
}

func TestListIgnoresUninstalledBundled(t *testing.T) {
	isolateData(t)
	list, err := List()
	if err != nil || len(list) != 0 {
		t.Fatalf("list=%v err=%v", list, err)
	}
}

// The SDK template must match the lib/sensorpanel copies shipped in themes.
func TestSDKTemplateMatchesBundledThemes(t *testing.T) {
	isolateData(t)
	files := map[string]string{
		"index.ts": sdkIndexTS(), "types.ts": sdkTypesTS(),
		"client.ts": sdkClientTS(), "hooks.ts": sdkHooksTS(),
	}
	for f, want := range files {
		got, err := fs.ReadFile(bundledFS, "trofeo/lib/sensorpanel/"+f)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("sdk template %s differs from trofeo/lib/sensorpanel/%s", f, f)
		}
	}
}

// Everything embedded must be tracked in git (no build output or ignored files).
func TestBundledFilesAreGitTracked(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	cmd := exec.Command("git", "ls-files", "themes")
	cmd.Dir = "../.."
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Skip("not a git checkout")
	}
	tracked := map[string]bool{}
	for _, l := range strings.Fields(out.String()) {
		tracked[l] = true
	}
	var bad []string
	for _, n := range BundledNames() {
		err := fs.WalkDir(bundledFS, n, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && !tracked["themes/"+p] {
				bad = append(bad, p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Errorf("embedded files not tracked by git: %v", bad)
	}
}
