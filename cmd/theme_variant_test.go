package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/oae/sensorpanel/pkg/config"
	"github.com/oae/sensorpanel/pkg/management"
	"github.com/oae/sensorpanel/pkg/theme"
)

const variantCLITheme = `{
  "schema_version": 2, "name": "vt", "layout": "freeform_v2",
  "width": 8, "height": 8, "canvas": {"width": 8, "height": 8},
  "background_sequence": {"path": "assets/background", "pattern": "frame_%04d.jpg", "fps": 12, "opacity": 1},
  "assets": {"hero": {"type": "image", "path": "assets/hero.png"}},
  "variants": {"default": "one", "options": {
    "one": {"label": "One"},
    "two": {"label": "Two", "background_sequence_path": "assets/two/background", "assets": {"hero": "assets/two/hero.png"}}
  }}
}`

// isolateVariantEnv points the config and the themes at fresh temp folders and
// the management address at a port nothing listens on. The config location
// only follows XDG_CONFIG_HOME on Linux, so the other systems skip.
func isolateVariantEnv(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("config location is only redirectable through XDG on Linux")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	externalAddress = "127.0.0.1:1"
	t.Cleanup(func() { externalAddress = "" })
}

func installVariantTheme(t *testing.T, name, definition string) {
	t.Helper()
	loaded, err := theme.Load(name)
	if err == nil {
		t.Fatalf("theme %s already exists at %s", name, loaded.Path)
	}
	dir := filepath.Join(os.Getenv("XDG_DATA_HOME"), "sensorpanel", "themes", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "native.theme.json"), []byte(definition), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runVariantCmd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	themeVariantCmd.SetOut(&out)
	err := themeVariantCmd.RunE(themeVariantCmd, args)
	return out.String(), err
}

func TestThemeVariantListsAndMarksTheSelection(t *testing.T) {
	isolateVariantEnv(t)
	installVariantTheme(t, "vt", variantCLITheme)

	out, err := runVariantCmd(t, "vt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "* one") || strings.Contains(out, "* two") || !strings.Contains(out, "(default)") {
		t.Fatalf("a fresh theme should show the default selected:\n%s", out)
	}

	if err := config.SetThemeVariant("vt", "two"); err != nil {
		t.Fatal(err)
	}
	out, _ = runVariantCmd(t, "vt")
	if !strings.Contains(out, "* two") || strings.Contains(out, "* one") {
		t.Fatalf("the saved choice should be selected:\n%s", out)
	}

	if err := config.SetThemeVariant("vt", "gone"); err != nil {
		t.Fatal(err)
	}
	out, _ = runVariantCmd(t, "vt")
	if !strings.Contains(out, "* one") || !strings.Contains(out, "no longer exists") {
		t.Fatalf("a stale choice should show the default and say so:\n%s", out)
	}
}

func TestThemeVariantSavesTheChoice(t *testing.T) {
	isolateVariantEnv(t)
	installVariantTheme(t, "vt", variantCLITheme)

	out, err := runVariantCmd(t, "vt", "two")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := config.GetThemeVariant("vt"); got != "two" {
		t.Fatalf("saved variant = %q", got)
	}
	if !strings.Contains(out, "restart") {
		t.Errorf("with no dashboard running the command should say to restart:\n%s", out)
	}

	// A single argument that is no theme is a variant of the selected theme.
	if err := config.SetTheme("vt"); err != nil {
		t.Fatal(err)
	}
	if _, err := runVariantCmd(t, "one"); err != nil {
		t.Fatal(err)
	}
	if got, _ := config.GetThemeVariant("vt"); got != "one" {
		t.Fatalf("saved variant = %q", got)
	}

	if _, err := runVariantCmd(t, "vt", "nope"); err == nil || !strings.Contains(err.Error(), "one, two") {
		t.Fatalf("an unknown variant should fail and list the choices, got %v", err)
	}
	if got, _ := config.GetThemeVariant("vt"); got != "one" {
		t.Fatalf("a failed command changed the choice to %q", got)
	}
}

func TestThemeVariantWithoutVariantsFails(t *testing.T) {
	isolateVariantEnv(t)
	installVariantTheme(t, "plain", strings.Replace(variantCLITheme, `"variants"`, `"unused"`, 1))
	if _, err := runVariantCmd(t, "plain", "one"); err == nil || !strings.Contains(err.Error(), "no variants") {
		t.Fatalf("error = %v", err)
	}
}

func TestThemeVariantTellsTheRunningDashboard(t *testing.T) {
	isolateVariantEnv(t)
	installVariantTheme(t, "vt", variantCLITheme)

	var applied *config.Config
	t.Setenv("XDG_CACHE_HOME", t.TempDir()) // the server cleans up there
	t.Setenv("HOME", t.TempDir())           // the cache is there on macOS
	server, err := management.New(management.Options{
		Address:     "127.0.0.1:0",
		ApplyConfig: func(c *config.Config) error { applied = c; return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	externalAddress = strings.TrimPrefix(server.URL(), "http://")

	out, err := runVariantCmd(t, "vt", "two")
	if err != nil {
		t.Fatal(err)
	}
	if applied == nil || applied.ThemeVariants["vt"] != "two" {
		t.Fatalf("the dashboard was not given the choice: %+v", applied)
	}
	if !strings.Contains(out, "switched") {
		t.Errorf("output: %s", out)
	}
}

func TestLoadNativeDefinitionAppliesTheVariant(t *testing.T) {
	isolateVariantEnv(t)
	installVariantTheme(t, "vt", variantCLITheme)
	installVariantTheme(t, "plain", strings.Replace(variantCLITheme, `"variants"`, `"unused"`, 1))
	vt, _ := theme.Load("vt")
	plain, _ := theme.Load("plain")

	def, err := loadNativeDefinition(vt, "")
	if err != nil || def.BackgroundSequence.Path != "assets/background" || def.Assets["hero"].Path != "assets/hero.png" {
		t.Fatalf("default: %+v, %v", def, err)
	}
	if err := config.SetThemeVariant("vt", "two"); err != nil {
		t.Fatal(err)
	}
	def, err = loadNativeDefinition(vt, "")
	if err != nil || def.BackgroundSequence.Path != "assets/two/background" || def.Assets["hero"].Path != "assets/two/hero.png" {
		t.Fatalf("saved choice: %+v, %v", def, err)
	}
	def, err = loadNativeDefinition(vt, "one")
	if err != nil || def.BackgroundSequence.Path != "assets/background" {
		t.Fatalf("explicit override should beat the saved choice: %+v, %v", def, err)
	}
	if _, err := loadNativeDefinition(vt, "nope"); err == nil {
		t.Fatal("an unknown explicit variant must fail")
	}

	// A theme without variants is untouched, even with a stray saved choice.
	if err := config.SetThemeVariant("plain", "two"); err != nil {
		t.Fatal(err)
	}
	def, err = loadNativeDefinition(plain, "")
	if err != nil || def.BackgroundSequence.Path != "assets/background" || def.Assets["hero"].Path != "assets/hero.png" {
		t.Fatalf("plain theme: %+v, %v", def, err)
	}
	if _, err := loadNativeDefinition(plain, "one"); err == nil {
		t.Fatal("--variant on a theme without variants must fail")
	}
}
