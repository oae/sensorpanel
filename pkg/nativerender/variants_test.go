package nativerender

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const variantThemeJSON = `{
  "schema_version": 2, "name": "vt", "layout": "freeform_v2",
  "width": 8, "height": 8, "canvas": {"width": 8, "height": 8},
  "background_sequence": {"path": "assets/background", "pattern": "frame_%04d.jpg", "fps": 12, "opacity": 1},
  "assets": {
    "font": {"type": "font", "path": "assets/f.ttf"},
    "hero": {"type": "image", "path": "assets/hero.png"},
    "bubble": {"type": "image", "path": "assets/bubble.png"}
  },
  "variants": {"default": "one", "options": {
    "one": {"label": "One"},
    "two": {"label": "Two", "background_sequence_path": "assets/two/background",
            "assets": {"hero": "assets/two/hero.png"}}
  }}
}`

func loadVariantTheme(t *testing.T, doc string) *Theme {
	t.Helper()
	path := filepath.Join(t.TempDir(), "native.theme.json")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	theme, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return theme
}

func TestVariantsParse(t *testing.T) {
	theme := loadVariantTheme(t, variantThemeJSON)
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	v := theme.Variants
	if v == nil || v.Default != "one" || len(v.Options) != 2 {
		t.Fatalf("variants = %+v", v)
	}
	two := v.Options["two"]
	if two.Label != "Two" || two.BackgroundSequencePath != "assets/two/background" ||
		two.Assets["hero"] != "assets/two/hero.png" {
		t.Fatalf("variant two = %+v", two)
	}
	if got := theme.VariantIDs(); !reflect.DeepEqual(got, []string{"one", "two"}) {
		t.Fatalf("VariantIDs = %v", got)
	}
}

func TestVariantsValidation(t *testing.T) {
	cases := map[string]struct {
		edit    func(string) string
		wantErr string
	}{
		"valid": {func(s string) string { return s }, ""},
		"default missing": {func(s string) string {
			return strings.Replace(s, `"default": "one"`, `"default": "gone"`, 1)
		}, "default"},
		"no options": {func(s string) string {
			return strings.Replace(s, `"variants": {"default": "one", "options": {`, `"variants": {"default": "one", "options": {}, "x": {`, 1)
		}, "at least one"},
		"bad id": {func(s string) string {
			return strings.ReplaceAll(s, `"two"`, `"Two Words"`)
		}, "variant id"},
		"unknown asset": {func(s string) string {
			return strings.Replace(s, `{"hero": "assets/two/hero.png"}`, `{"nope": "assets/two/hero.png"}`, 1)
		}, "unknown asset"},
		"font asset": {func(s string) string {
			return strings.Replace(s, `{"hero": "assets/two/hero.png"}`, `{"font": "assets/two/f.ttf"}`, 1)
		}, "not an image"},
		"asset escapes": {func(s string) string {
			return strings.Replace(s, `"assets/two/hero.png"`, `"../../etc/hero.png"`, 1)
		}, "unsafe"},
		"asset absolute": {func(s string) string {
			return strings.Replace(s, `"assets/two/hero.png"`, `"/etc/hero.png"`, 1)
		}, "unsafe"},
		"sequence escapes": {func(s string) string {
			return strings.Replace(s, `"assets/two/background"`, `"../background"`, 1)
		}, "unsafe"},
		"sequence without base": {func(s string) string {
			return strings.Replace(s, `"background_sequence": {"path": "assets/background", "pattern": "frame_%04d.jpg", "fps": 12, "opacity": 1},`, "", 1)
		}, "has none"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := loadVariantTheme(t, tc.edit(variantThemeJSON)).Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want one containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestApplyVariantDefaultAndFallback(t *testing.T) {
	for _, choice := range []string{"", "one", "missing"} {
		theme := loadVariantTheme(t, variantThemeJSON)
		got, err := theme.ApplyVariant(choice)
		if err != nil || got != "one" {
			t.Fatalf("ApplyVariant(%q) = %q, %v; want the default", choice, got, err)
		}
		if theme.BackgroundSequence.Path != "assets/background" || theme.Assets["hero"].Path != "assets/hero.png" {
			t.Fatalf("default variant changed paths: %+v %+v", theme.BackgroundSequence, theme.Assets["hero"])
		}
	}
}

func TestApplyVariantOverrides(t *testing.T) {
	theme := loadVariantTheme(t, variantThemeJSON)
	original := loadVariantTheme(t, variantThemeJSON)
	got, err := theme.ApplyVariant("two")
	if err != nil || got != "two" {
		t.Fatalf("ApplyVariant = %q, %v", got, err)
	}
	if theme.BackgroundSequence.Path != "assets/two/background" {
		t.Errorf("sequence path = %q", theme.BackgroundSequence.Path)
	}
	// Everything but the path stays as the base theme had it.
	want := *original.BackgroundSequence
	want.Path = "assets/two/background"
	if *theme.BackgroundSequence != want {
		t.Errorf("sequence = %+v, want %+v", *theme.BackgroundSequence, want)
	}
	if a := theme.Assets["hero"]; a.Path != "assets/two/hero.png" || a.Type != "image" {
		t.Errorf("hero = %+v", a)
	}
	for _, id := range []string{"bubble", "font"} {
		if theme.Assets[id] != original.Assets[id] {
			t.Errorf("shared asset %q changed: %+v", id, theme.Assets[id])
		}
	}
}

func TestApplyVariantWithoutVariantsChangesNothing(t *testing.T) {
	doc := strings.Replace(variantThemeJSON, `"variants"`, `"x-ignored"`, 1)
	theme := loadVariantTheme(t, doc)
	before := loadVariantTheme(t, doc)
	got, err := theme.ApplyVariant("two")
	if err != nil || got != "" {
		t.Fatalf("ApplyVariant = %q, %v", got, err)
	}
	if !reflect.DeepEqual(theme, before) {
		t.Fatal("a theme without variants was modified")
	}
	if theme.VariantIDs() != nil || theme.HasVariant("two") {
		t.Fatal("a theme without variants reports variants")
	}
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestApplyVariantRejectsInvalidBlock(t *testing.T) {
	theme := loadVariantTheme(t, strings.Replace(variantThemeJSON, `"default": "one"`, `"default": "gone"`, 1))
	if _, err := theme.ApplyVariant("two"); err == nil {
		t.Fatal("an invalid variants block was applied")
	}
}

func writePNG(t *testing.T, path string, c color.Color) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			img.Set(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func writeFrames(t *testing.T, dir string, n int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("frame_%04d.jpg", i)))
		if err != nil {
			t.Fatal(err)
		}
		if err := jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
}

func TestVariantOverridesReachTheRenderer(t *testing.T) {
	base := t.TempDir()
	red, blue := color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}
	writePNG(t, filepath.Join(base, "assets", "hero.png"), red)
	writePNG(t, filepath.Join(base, "assets", "bubble.png"), red)
	writePNG(t, filepath.Join(base, "assets", "two", "hero.png"), blue)
	writeFrames(t, filepath.Join(base, "assets", "background"), 1)
	writeFrames(t, filepath.Join(base, "assets", "two", "background"), 3)
	// The font asset is not needed for this test.
	doc := strings.Replace(variantThemeJSON, `"font": {"type": "font", "path": "assets/f.ttf"},`, "", 1)

	for choice, want := range map[string]struct {
		frames int
		hero   color.RGBA
	}{"one": {1, red}, "two": {3, blue}} {
		theme := loadVariantTheme(t, doc)
		if _, err := theme.ApplyVariant(choice); err != nil {
			t.Fatal(err)
		}
		r := New(theme, 8, 8)
		if err := r.LoadBackgroundSequence(base); err != nil {
			t.Fatal(err)
		}
		if err := r.LoadAssets(base); err != nil {
			t.Fatal(err)
		}
		if n := r.BackgroundFrameCount(); n != want.frames {
			t.Errorf("%s: %d frames, want %d", choice, n, want.frames)
		}
		if got := r.assetImages["hero"].RGBAAt(0, 0); got != want.hero {
			t.Errorf("%s: hero pixel %v, want %v", choice, got, want.hero)
		}
		if got := r.assetImages["bubble"].RGBAAt(0, 0); got != red {
			t.Errorf("%s: shared bubble pixel %v, want %v", choice, got, red)
		}
		_ = r.Close()
	}
}

// The committed Night Flight theme must keep its default look and offer the
// Wanderer variant with every file in place.
func TestNightFlightVariants(t *testing.T) {
	dir := filepath.Join("..", "..", "themes", "night-flight")
	base, err := Load(filepath.Join(dir, "native.theme.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	if base.Variants == nil || base.Variants.Default != "aviator" || !base.HasVariant("wanderer") {
		t.Fatalf("variants = %+v", base.Variants)
	}
	defaults, _ := Load(filepath.Join(dir, "native.theme.json"))
	if got, err := defaults.ApplyVariant(""); err != nil || got != "aviator" {
		t.Fatalf("default = %q, %v", got, err)
	}
	if !reflect.DeepEqual(defaults, base) {
		t.Fatal("the default variant changed the theme")
	}
	if base.BackgroundSequence.Path != "assets/background" || base.Assets["idle-background"].Path != "assets/idle-background.jpg" {
		t.Fatal("Aviator's paths moved")
	}

	wanderer, _ := Load(filepath.Join(dir, "native.theme.json"))
	if _, err := wanderer.ApplyVariant("wanderer"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		wanderer.Assets["idle-background"].Path,
		filepath.Join(wanderer.BackgroundSequence.Path, "frame_0001.jpg"),
		filepath.Join(wanderer.BackgroundSequence.Path, "frame_0144.jpg"),
	} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("wanderer file missing: %v", err)
		}
	}
	sprites := 0
	for id, asset := range base.Assets {
		if !strings.HasPrefix(id, "sprite-") {
			continue
		}
		sprites++
		if wanderer.Assets[id] != asset {
			t.Errorf("%s is not shared", id)
		}
		if _, err := os.Stat(filepath.Join(dir, asset.Path)); err != nil {
			t.Errorf("sprite missing: %v", err)
		}
	}
	if sprites == 0 {
		t.Error("the theme has no sprites")
	}
}
