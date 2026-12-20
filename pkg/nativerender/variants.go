package nativerender

import (
	"fmt"
	"log"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Variants lets a theme ship alternative art that the user picks from. A
// variant never changes the layout: it only points the background sequence,
// its clips and individual image assets at other files inside the theme directory.
type Variants struct {
	// Default is the variant used when the user has not chosen one, or chose
	// one the theme no longer has.
	Default string             `json:"default"`
	Options map[string]Variant `json:"options"`
}

// Variant is one selectable look of a theme.
type Variant struct {
	Label string `json:"label,omitempty"`
	// BackgroundSequencePath replaces background_sequence.path.
	BackgroundSequencePath string `json:"background_sequence_path,omitempty"`
	// SleepSequencePath replaces sleep.background_sequence.path.
	SleepSequencePath string `json:"sleep_sequence_path,omitempty"`
	// ClipsManifest replaces clips.manifest. Clips are stored as differences from
	// one background loop, so a variant with its own loop and no manifest has no clips.
	ClipsManifest string `json:"clips_manifest,omitempty"`
	// Assets replaces the path of assets by asset id.
	Assets map[string]string `json:"assets,omitempty"`
}

var variantIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// unsafeRelPath reports whether path would leave the theme directory. Theme
// files write paths with forward slashes, so "/etc/x" is rooted on every OS,
// Windows included, where filepath.IsAbs alone would accept it.
func unsafeRelPath(path string) bool {
	return !filepath.IsLocal(filepath.FromSlash(path)) || strings.HasPrefix(path, "/")
}

// validateVariants checks the variants block against the rest of the theme.
func (t *Theme) validateVariants() error {
	v := t.Variants
	if v == nil {
		return nil
	}
	if len(v.Options) == 0 {
		return fmt.Errorf("variants need at least one option")
	}
	if _, ok := v.Options[v.Default]; !ok {
		return fmt.Errorf("variants default %q is not one of the options", v.Default)
	}
	for id, option := range v.Options {
		if !variantIDPattern.MatchString(id) {
			return fmt.Errorf("variant id %q must be 1-32 lowercase letters, digits, - or _", id)
		}
		if option.BackgroundSequencePath != "" {
			if t.BackgroundSequence == nil {
				return fmt.Errorf("variant %q overrides the background sequence, but the theme has none", id)
			}
			if unsafeRelPath(option.BackgroundSequencePath) {
				return fmt.Errorf("variant %q has an unsafe background sequence path", id)
			}
		}
		if option.SleepSequencePath != "" {
			if !t.HasSleep() {
				return fmt.Errorf("variant %q overrides the sleep sequence, but the theme has no sleep scene", id)
			}
			if unsafeRelPath(option.SleepSequencePath) {
				return fmt.Errorf("variant %q has an unsafe sleep sequence path", id)
			}
		}
		if option.ClipsManifest != "" {
			if t.Clips == nil {
				return fmt.Errorf("variant %q overrides the clip manifest, but the theme has no clips", id)
			}
			if unsafeRelPath(option.ClipsManifest) {
				return fmt.Errorf("variant %q has an unsafe clip manifest path", id)
			}
		}
		for assetID, path := range option.Assets {
			asset, ok := t.Assets[assetID]
			if !ok {
				return fmt.Errorf("variant %q overrides unknown asset %q", id, assetID)
			}
			if asset.Type != "image" {
				return fmt.Errorf("variant %q overrides asset %q, which is not an image", id, assetID)
			}
			if path == "" || unsafeRelPath(path) {
				return fmt.Errorf("variant %q has an unsafe path for asset %q", id, assetID)
			}
		}
	}
	return nil
}

// VariantIDs lists the variant ids, the default first and the rest sorted.
// A theme without variants has none.
func (t *Theme) VariantIDs() []string {
	if t.Variants == nil {
		return nil
	}
	ids := make([]string, 0, len(t.Variants.Options))
	for id := range t.Variants.Options {
		if id != t.Variants.Default {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if _, ok := t.Variants.Options[t.Variants.Default]; ok {
		ids = append([]string{t.Variants.Default}, ids...)
	}
	return ids
}

// HasVariant reports whether the theme has a variant with this id.
func (t *Theme) HasVariant(id string) bool {
	if t.Variants == nil {
		return false
	}
	_, ok := t.Variants.Options[id]
	return ok
}

// ApplyVariant makes the theme use the variant id. An empty or unknown id
// falls back to the theme's default (an unknown, non-empty one with a
// warning). It returns the id that was applied. Call it after Load and
// before LoadAssets and LoadBackgroundSequence. A theme without variants is
// left untouched and "" is returned.
func (t *Theme) ApplyVariant(id string) (string, error) {
	if t.Variants == nil {
		return "", nil
	}
	if err := t.validateVariants(); err != nil {
		return "", fmt.Errorf("variants: %w", err)
	}
	if id == "" {
		id = t.Variants.Default
	} else if !t.HasVariant(id) {
		log.Printf("warning: theme %q has no variant %q; using %q", t.Name, id, t.Variants.Default)
		id = t.Variants.Default
	}
	option := t.Variants.Options[id]
	if option.BackgroundSequencePath != "" {
		seq := *t.BackgroundSequence
		seq.Path = option.BackgroundSequencePath
		t.BackgroundSequence = &seq
	}
	if option.SleepSequencePath != "" {
		sleep := *t.Sleep
		seq := *sleep.BackgroundSequence
		seq.Path = option.SleepSequencePath
		sleep.BackgroundSequence = &seq
		t.Sleep = &sleep
	}
	if t.Clips != nil {
		if option.ClipsManifest != "" {
			clips := *t.Clips
			clips.Manifest = option.ClipsManifest
			t.Clips = &clips
		} else if option.BackgroundSequencePath != "" {
			t.Clips = nil
		}
	}
	if len(option.Assets) > 0 {
		assets := make(map[string]Asset, len(t.Assets))
		for assetID, asset := range t.Assets {
			assets[assetID] = asset
		}
		for assetID, path := range option.Assets {
			asset := assets[assetID]
			asset.Path = path
			assets[assetID] = asset
		}
		t.Assets = assets
	}
	return id, nil
}
