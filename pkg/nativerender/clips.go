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

const clipManifestVersion = 1

// ClipManifest lists the clips of one background loop. Frame i (from 0) of a
// clip that starts at loop frame S is drawn over loop frame (S+i) mod
// LoopFrames. It is the file frame_<i, four digits>.jpg in the start's
// directory, a picture of the start's Rect of the canvas.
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
	Track  bool        `json:"track"`
	Starts []ClipStart `json:"starts"`
}

// ClipStart is the pictures of a clip for one of the loop frames it can start
// at.
type ClipStart struct {
	Frame int    `json:"frame"`
	Dir   string `json:"dir"` // relative to the manifest
	Rect  Rect   `json:"rect"`
}

// Validate checks a manifest on its own.
func (m *ClipManifest) Validate() error {
	if m.Version != clipManifestVersion {
		return fmt.Errorf("version is %d, expected %d", m.Version, clipManifestVersion)
	}
	if m.Width <= 0 || m.Height <= 0 || m.LoopFrames <= 1 {
		return errors.New("width, height and loop_frames are required")
	}
	canvas := image.Rect(0, 0, m.Width, m.Height)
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
		starts := map[int]bool{}
		for _, start := range clip.Starts {
			if start.Frame < 0 || start.Frame >= m.LoopFrames || starts[start.Frame] {
				return fmt.Errorf("clip %q has an invalid or repeated start %d", clip.ID, start.Frame)
			}
			starts[start.Frame] = true
			if start.Dir == "" || unsafeRelPath(start.Dir) {
				return fmt.Errorf("clip %q has an unsafe directory", clip.ID)
			}
			rect := start.Rect
			if rect.Width <= 0 || rect.Height <= 0 || rect.Width > m.Width || rect.Height > m.Height ||
				!image.Rect(rect.X, rect.Y, rect.X+rect.Width, rect.Y+rect.Height).In(canvas) {
				return fmt.Errorf("clip %q start %d: rect is outside the canvas", clip.ID, start.Frame)
			}
		}
	}
	return nil
}

// clipSet is the loaded manifest.
type clipSet struct {
	decoder jpegcodec.SizedDecoder // the loop's own, so that equal data gives equal pixels
	dir     string                 // of the manifest
	clips   map[string]*ManifestClip
	encoded map[ClipFrame][]byte // pictures in the output orientation
	bytes   int
	changes map[ClipFrame]*clipChanges
	picture ClipPicture // the last one decoded
	pixels  []byte      // its buffer
}

// maxClipBytes bounds the compressed pictures kept in memory. A running track
// is read from there instead of from disk, at 24 pictures a second.
const maxClipBytes = 16 << 20

// ClipFrame names one picture of a clip.
type ClipFrame struct {
	Clip  string
	Start int // the loop frame the clip started at
	Frame int // counted from 0
}

// ClipPicture is a decoded clip frame, in the output orientation.
type ClipPicture struct {
	frame ClipFrame
	rect  image.Rectangle // its place on the output
	img   image.RGBA      // starts at 0,0
	// Shared by all decodings of this clip frame.
	changes *clipChanges
}

// clipChanges remembers which MCUs of a clip frame differ from its loop frame.
// Much of a crop does not, and the frame cache need not produce that part. The
// cache finds out by comparing pixels the first time the clip frame is shown.
type clipChanges struct {
	known bool
	mcus  []bool
}

// Rect is the part of the output the picture replaces.
func (p *ClipPicture) Rect() image.Rectangle { return p.rect }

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
	set := &clipSet{decoder: decoder, dir: filepath.Dir(path), clips: map[string]*ManifestClip{}, encoded: map[ClipFrame][]byte{}, changes: map[ClipFrame]*clipChanges{}}
	for i := range manifest.Clips {
		clip := &manifest.Clips[i]
		for _, start := range clip.Starts {
			for frame := 0; frame < clip.Frames; frame++ {
				if _, err := os.Stat(set.path(start, frame)); err != nil {
					return fmt.Errorf("clip %q: %w", clip.ID, err)
				}
			}
		}
		set.clips[clip.ID] = clip
	}
	r.clips = set
	return nil
}

func (s *clipSet) path(start ClipStart, frame int) string {
	return filepath.Join(s.dir, start.Dir, fmt.Sprintf("frame_%04d.jpg", frame))
}

// ClipStarts returns the loop frames a clip can start at and its length, and
// whether the clip exists.
func (r *Renderer) ClipStarts(id string) (starts []int, frames int, ok bool) {
	if r.clips == nil || r.clips.clips[id] == nil {
		return nil, 0, false
	}
	clip := r.clips.clips[id]
	for _, start := range clip.Starts {
		starts = append(starts, start.Frame)
	}
	return starts, clip.Frames, true
}

// ClipPicture decodes one clip frame for DrawClip and FrameCache.EncodeClip.
// The picture is valid until the next call.
func (r *Renderer) ClipPicture(frame ClipFrame) (*ClipPicture, error) {
	set := r.clips
	if set == nil || set.clips[frame.Clip] == nil {
		return nil, fmt.Errorf("no clip %q", frame.Clip)
	}
	if set.picture.rect != (image.Rectangle{}) && set.picture.frame == frame {
		return &set.picture, nil
	}
	clip := set.clips[frame.Clip]
	var start *ClipStart
	for i := range clip.Starts {
		if clip.Starts[i].Frame == frame.Start {
			start = &clip.Starts[i]
		}
	}
	if start == nil {
		return nil, fmt.Errorf("clip %q does not start at loop frame %d", frame.Clip, frame.Start)
	}
	if frame.Frame < 0 || frame.Frame >= clip.Frames {
		return nil, fmt.Errorf("clip %q has frames 0-%d, not %d", frame.Clip, clip.Frames-1, frame.Frame)
	}
	data := set.encoded[frame]
	if data == nil {
		var err error
		if data, err = os.ReadFile(set.path(*start, frame.Frame)); err != nil {
			return nil, err
		}
		if r.wireOutput {
			// Turned exactly like the loop's frames, so that the parts of the
			// picture that do not move decode to the loop's own pixels.
			if data, err = jpegcodec.RotateJPEG(data, r.wireAngle); err != nil {
				return nil, fmt.Errorf("rotate clip %q: %w", frame.Clip, err)
			}
		}
		if set.bytes+len(data) > maxClipBytes {
			clear(set.encoded)
			set.bytes = 0
		}
		set.encoded[frame] = data
		set.bytes += len(data)
	}
	rect := image.Rect(start.Rect.X, start.Rect.Y, start.Rect.X+start.Rect.Width, start.Rect.Y+start.Rect.Height)
	if r.wireOutput {
		rect = rotateRect(rect, r.width, r.height, r.wireAngle)
	}
	picture := &set.picture
	picture.rect = image.Rectangle{} // not valid unless decoding succeeds
	size := rect.Dx() * rect.Dy() * 4
	if cap(set.pixels) < size {
		set.pixels = make([]byte, size)
	}
	picture.img = image.RGBA{Pix: set.pixels[:size], Stride: rect.Dx() * 4, Rect: image.Rect(0, 0, rect.Dx(), rect.Dy())}
	if err := set.decoder.DecodeSized(data, &picture.img); err != nil {
		return nil, fmt.Errorf("decode clip %q start %d frame %d: %w", frame.Clip, frame.Start, frame.Frame, err)
	}
	if opacity := clamp(r.backgroundOpacity, 0, 1); opacity < 1 {
		factor := uint16(opacity * 256) // as drawBackgroundSequence dims the loop
		for i := 0; i < size; i += 4 {
			for c := i; c < i+3; c++ {
				picture.img.Pix[c] = uint8(uint16(picture.img.Pix[c]) * factor >> 8)
			}
		}
	}
	if set.changes[frame] == nil {
		set.changes[frame] = &clipChanges{}
	}
	picture.frame, picture.rect, picture.changes = frame, rect, set.changes[frame]
	return picture, nil
}

// DrawClip lays a clip picture over a background drawn by
// RenderBackgroundInto, before the overlay is composited.
func (r *Renderer) DrawClip(img *image.RGBA, picture *ClipPicture) {
	if picture == nil || !picture.rect.In(img.Rect) {
		return
	}
	width := picture.rect.Dx() * 4
	for y := 0; y < picture.rect.Dy(); y++ {
		copy(img.Pix[img.PixOffset(picture.rect.Min.X, picture.rect.Min.Y+y):][:width], picture.img.Pix[y*picture.img.Stride:])
	}
}

// rotateRect is where a rectangle of a width x height image ends up when the
// image is turned clockwise, as rotateRGBAInto turns it.
func rotateRect(rect image.Rectangle, width, height, degrees int) image.Rectangle {
	switch degrees {
	case 90:
		return image.Rect(height-rect.Max.Y, rect.Min.X, height-rect.Min.Y, rect.Max.X)
	case 180:
		return image.Rect(width-rect.Max.X, height-rect.Max.Y, width-rect.Min.X, height-rect.Min.Y)
	case 270:
		return image.Rect(rect.Min.Y, width-rect.Max.X, rect.Max.Y, width-rect.Min.X)
	}
	return rect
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
