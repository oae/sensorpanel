package nativerender

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/oae/sensorpanel/pkg/jpegcodec"
)

// Clips lets a theme with an animated background replace part of the loop for
// a moment: short gestures, and tracks that run for as long as something is
// true. The pictures come from a manifest that the theme's render script
// writes; the triggers are part of the theme and shared by its variants.
type Clips struct {
	// Manifest is the path of the clip manifest inside the theme directory.
	Manifest string `json:"manifest"`
	// Idle lists pools of gestures played at random while nothing else plays.
	// Every pool has its own timer.
	Idle []IdleClips `json:"idle,omitempty"`
	// Reaction plays a clip that the data names.
	Reaction *ReactionClips `json:"reaction,omitempty"`
	// Tracks play while a binding is truthy; the first such track wins.
	Tracks []TrackClip `json:"tracks,omitempty"`
	// Wake plays a clip when the panel leaves idle mode.
	Wake *WakeClip `json:"wake,omitempty"`
}

// IdleClips is a pool of gestures. One of them, picked by weight, is played a
// random time within IntervalSeconds ([least, most]) after the previous one.
type IdleClips struct {
	IntervalSeconds []float64  `json:"interval_seconds"`
	Clips           []IdleClip `json:"clips"`
}

// IdleClip is one gesture of a pool.
type IdleClip struct {
	Clip   string  `json:"clip"`
	Weight float64 `json:"weight,omitempty"` // default 1
	// Hours limits the gesture to a time of day, "22:00-06:00" for example.
	Hours string `json:"hours,omitempty"`
}

// ReactionClips plays the clip named by Clip whenever the value of Sequence
// changes.
type ReactionClips struct {
	Clip     Binding `json:"clip"`
	Sequence Binding `json:"sequence"`
}

// TrackClip plays a track while a binding is truthy.
type TrackClip struct {
	Clip  string  `json:"clip"`
	While Binding `json:"while"`
}

// WakeClip plays a clip when the panel leaves idle mode, if it was idle for at
// least MinIdleSeconds.
type WakeClip struct {
	Clip           string  `json:"clip"`
	MinIdleSeconds float64 `json:"min_idle_seconds,omitempty"`
}

// parseHours reads "HH:MM-HH:MM" as minutes of the day. An empty string is the
// whole day. The end is not included, and may be earlier than the start.
func parseHours(hours string) (from, to int, err error) {
	if hours == "" {
		return 0, 24 * 60, nil
	}
	var h1, m1, h2, m2 int
	if n, scanErr := fmt.Sscanf(hours, "%d:%d-%d:%d", &h1, &m1, &h2, &m2); scanErr != nil || n != 4 ||
		fmt.Sprintf("%02d:%02d-%02d:%02d", h1, m1, h2, m2) != hours ||
		h1 < 0 || h1 > 23 || h2 < 0 || h2 > 24 || m1 < 0 || m1 > 59 || m2 < 0 || m2 > 59 || h2*60+m2 > 24*60 {
		return 0, 0, fmt.Errorf("hours %q must look like 22:00-06:00", hours)
	}
	from, to = h1*60+m1, h2*60+m2
	if from == to {
		return 0, 0, fmt.Errorf("hours %q are empty", hours)
	}
	return from, to, nil
}

func inHours(from, to int, now time.Time) bool {
	minute := now.Hour()*60 + now.Minute()
	if from < to {
		return minute >= from && minute < to
	}
	return minute >= from || minute < to
}

// validateClips checks the clips block against the rest of the theme. Clip ids
// are not checked: they are defined by the manifest, and a variant's may lack
// some of them.
func (t *Theme) validateClips() error {
	c := t.Clips
	if c == nil {
		return nil
	}
	if t.BackgroundSequence == nil {
		return errors.New("clips need a background_sequence")
	}
	if c.Manifest == "" || unsafeRelPath(c.Manifest) {
		return errors.New("manifest must be a path inside the theme directory")
	}
	for i, pool := range c.Idle {
		if len(pool.IntervalSeconds) != 2 || !(pool.IntervalSeconds[0] > 0) ||
			!(pool.IntervalSeconds[1] >= pool.IntervalSeconds[0]) || pool.IntervalSeconds[1] > 24*3600 {
			return fmt.Errorf("idle[%d]: interval_seconds must be [least, most], above 0 and at most a day", i)
		}
		if len(pool.Clips) == 0 {
			return fmt.Errorf("idle[%d] has no clips", i)
		}
		for _, entry := range pool.Clips {
			if entry.Clip == "" {
				return fmt.Errorf("idle[%d]: clip id is required", i)
			}
			if entry.Weight < 0 || math.IsInf(entry.Weight, 0) || math.IsNaN(entry.Weight) {
				return fmt.Errorf("idle[%d]: weight of %q must not be negative", i, entry.Clip)
			}
			if _, _, err := parseHours(entry.Hours); err != nil {
				return fmt.Errorf("idle[%d]: %q: %w", i, entry.Clip, err)
			}
		}
	}
	if c.Reaction != nil {
		if err := validateBinding(c.Reaction.Clip); err != nil {
			return fmt.Errorf("reaction clip: %w", err)
		}
		if err := validateBinding(c.Reaction.Sequence); err != nil {
			return fmt.Errorf("reaction sequence: %w", err)
		}
	}
	for i, track := range c.Tracks {
		if track.Clip == "" {
			return fmt.Errorf("tracks[%d]: clip id is required", i)
		}
		if err := validateBinding(track.While); err != nil {
			return fmt.Errorf("tracks[%d]: %w", i, err)
		}
	}
	if c.Wake != nil {
		if c.Wake.Clip == "" {
			return errors.New("wake: clip id is required")
		}
		if c.Wake.MinIdleSeconds < 0 || math.IsNaN(c.Wake.MinIdleSeconds) {
			return errors.New("wake: min_idle_seconds must not be negative")
		}
	}
	return nil
}

// bindings returns the bindings that trigger clips.
func (c *Clips) bindings() []Binding {
	if c == nil {
		return nil
	}
	var result []Binding
	if c.Reaction != nil {
		result = append(result, c.Reaction.Clip, c.Reaction.Sequence)
	}
	for _, track := range c.Tracks {
		result = append(result, track.While)
	}
	return result
}

const clipManifestVersion = 2

// ClipManifest lists the clips of one background loop. Frame i (from 0) of a
// clip that starts at loop frame S is drawn over loop frame (S+i) mod
// LoopFrames. Only the 16x16 tiles that differ from that loop frame are stored;
// see clippictures.go for the files.
type ClipManifest struct {
	Version    int            `json:"version"`
	Width      int            `json:"width"`
	Height     int            `json:"height"`
	LoopFrames int            `json:"loop_frames"`
	Clips      []ManifestClip `json:"clips"`
}

// ManifestClip is one clip of a manifest.
type ManifestClip struct {
	ID     string `json:"id"`
	Frames int    `json:"frames"`
	// Track marks a full-loop alternative that can be entered and left at any
	// frame. It has one start and as many frames as the loop.
	Track  bool   `json:"track"`
	Starts []int  `json:"starts"` // the loop frames it can start at
	Dir    string `json:"dir"`    // of its tiles, relative to the manifest
	Tiles  int    `json:"tiles"`  // number of distinct tiles
}

// Validate checks a manifest on its own.
func (m *ClipManifest) Validate() error {
	if m.Version != clipManifestVersion {
		return fmt.Errorf("version is %d, expected %d", m.Version, clipManifestVersion)
	}
	if m.Width <= 0 || m.Height <= 0 || m.LoopFrames <= 1 {
		return errors.New("width, height and loop_frames are required")
	}
	ids := map[string]bool{}
	for _, clip := range m.Clips {
		if !variantIDPattern.MatchString(clip.ID) {
			return fmt.Errorf("clip id %q must be 1-32 lowercase letters, digits, - or _", clip.ID)
		}
		if ids[clip.ID] {
			return fmt.Errorf("duplicate clip %q", clip.ID)
		}
		ids[clip.ID] = true
		if clip.Frames <= 0 || clip.Frames > 100*m.LoopFrames {
			return fmt.Errorf("clip %q has %d frames", clip.ID, clip.Frames)
		}
		if len(clip.Starts) == 0 {
			return fmt.Errorf("clip %q has no starts", clip.ID)
		}
		if clip.Track && (len(clip.Starts) != 1 || clip.Frames != m.LoopFrames) {
			return fmt.Errorf("track %q needs one start and %d frames", clip.ID, m.LoopFrames)
		}
		if clip.Dir == "" || unsafeRelPath(clip.Dir) {
			return fmt.Errorf("clip %q has an unsafe directory", clip.ID)
		}
		if clip.Tiles <= 0 || clip.Tiles > maxClipTiles {
			return fmt.Errorf("clip %q has %d tiles", clip.ID, clip.Tiles)
		}
		starts := map[int]bool{}
		for _, start := range clip.Starts {
			if start < 0 || start >= m.LoopFrames || starts[start] {
				return fmt.Errorf("clip %q has an invalid or repeated start %d", clip.ID, start)
			}
			starts[start] = true
		}
	}
	return nil
}

// LoadClips loads the theme's clip manifest. Call it after ConfigureWire and
// LoadBackgroundSequence. A theme without clips, or whose clips have not been
// rendered, simply has none; an error means the manifest does not fit, and
// leaves the renderer usable without clips.
func (r *Renderer) LoadClips(baseDir string) error {
	r.clips = nil
	if r.theme.Clips == nil || len(r.backgroundPaths) < 2 {
		return nil
	}
	path := filepath.Join(baseDir, r.theme.Clips.Manifest)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		log.Printf("warning: no clip manifest at %s; playing the background loop only", path)
		return nil
	}
	if err != nil {
		return err
	}
	var manifest ClipManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	if err := manifest.Validate(); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if manifest.Width != r.width || manifest.Height != r.height || manifest.LoopFrames != len(r.backgroundPaths) {
		return fmt.Errorf("%s is for a %dx%d loop of %d frames, the theme's is %dx%d with %d",
			path, manifest.Width, manifest.Height, manifest.LoopFrames, r.width, r.height, len(r.backgroundPaths))
	}
	first, err := r.backgroundData(0)
	if err != nil {
		return err
	}
	if size, _, err := image.DecodeConfig(bytes.NewReader(first)); err != nil ||
		size.Width != r.outputWidth || size.Height != r.outputHeight {
		// The loop is scaled to the canvas, so the pictures would not line up.
		return errors.New("clips need loop frames of the canvas's size")
	}
	decoder, ok := r.backgroundDecoder.(jpegcodec.SizedDecoder)
	if !ok {
		// Without a reusable decoder the loop is decoded by image/jpeg.
		fallback, err := jpegcodec.NewDecoder(jpegcodec.Config{Width: r.outputWidth, Height: r.outputHeight, Backend: "stdlib"})
		if err != nil {
			return err
		}
		if decoder, ok = fallback.(jpegcodec.SizedDecoder); !ok {
			return errors.New("no decoder for clips")
		}
	}
	set := &clipSet{decoder: decoder, dir: filepath.Dir(path), clips: map[string]*loadedClip{}, sheets: map[sheetKey]*clipSheet{}, limit: maxClipSheets}
	cells := clipCols(r.width) * clipCols(r.height)
	for i := range manifest.Clips {
		clip := &manifest.Clips[i]
		tiles, err := loadClipTiles(filepath.Join(set.dir, clip.Dir), clip, cells)
		if err != nil {
			return fmt.Errorf("clip %q: %w", clip.ID, err)
		}
		set.clips[clip.ID] = &loadedClip{ManifestClip: clip, tiles: tiles}
	}
	r.clips = set
	return nil
}

// ClipStarts returns the loop frames a clip can start at and its length, and
// whether the clip exists.
func (r *Renderer) ClipStarts(id string) (starts []int, frames int, ok bool) {
	if r.clips == nil || r.clips.clips[id] == nil {
		return nil, 0, false
	}
	clip := r.clips.clips[id]
	return append(starts, clip.Starts...), clip.Frames, true
}

// loopPosition counts loop frames since the epoch; the loop frame shown at now
// is its remainder by the length of the loop.
func (r *Renderer) loopPosition(now time.Time) int64 {
	return int64(math.Floor(float64(now.UnixMilli()) / 1000 * r.backgroundFPS))
}

// LoopFrameTime returns the first time from now on that shows the given loop
// frame.
func (r *Renderer) LoopFrameTime(now time.Time, frame int) time.Time {
	count := int64(len(r.backgroundPaths))
	if count == 0 || r.backgroundFPS <= 0 {
		return now
	}
	position := r.loopPosition(now)
	wait := ((int64(frame)-position)%count + count) % count
	if wait == 0 {
		return now
	}
	at := time.UnixMilli(int64(float64(position+wait) / r.backgroundFPS * 1000)).In(now.Location())
	for r.loopPosition(at) < position+wait {
		at = at.Add(time.Millisecond)
	}
	return at
}
