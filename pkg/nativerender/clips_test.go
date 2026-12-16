package nativerender

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oae/sensorpanel/pkg/jpegcodec"
)

// The clip tests use a small loop of their own, whose width ends in a cut MCU
// like the panel's does.
const (
	clipWidth  = 78
	clipHeight = 160
	clipLoop   = 24
)

var clipEpoch = time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC) // shows loop frame 0

// clipFixture is a clip of the test loop: what its frames draw inside one
// rectangle per start.
type clipFixture struct {
	ManifestClip
	rects []Rect
}

// "odd" does not fill whole tiles, "vibe" needs more than one sheet, and the
// first and last frame of "wave" are the loop's.
var clipFixtures = []clipFixture{
	{ManifestClip{ID: "wave", Frames: 8, Starts: []int{0, 12}}, []Rect{{32, 16, 46, 64}, {16, 16, 62, 64}}},
	{ManifestClip{ID: "blink", Frames: 3, Starts: []int{0, 6, 12, 18}}, []Rect{{16, 32, 32, 16}, {16, 32, 32, 16}, {16, 32, 32, 16}, {16, 32, 32, 16}}},
	{ManifestClip{ID: "vibe", Frames: 16, Starts: []int{0, 12}}, []Rect{{0, 0, 78, 112}, {0, 0, 78, 112}}},
	{ManifestClip{ID: "odd", Frames: 5, Starts: []int{0}}, []Rect{{5, 7, 21, 35}}},
	{ManifestClip{ID: "talk", Frames: clipLoop, Track: true, Starts: []int{0}}, []Rect{{32, 64, 16, 16}}},
}

func clipLoopImage(frame int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, clipWidth, clipHeight))
	for y := 0; y < clipHeight; y++ {
		for x := 0; x < clipWidth; x++ {
			texture := uint8(((x+frame*5)^(y-frame*3))&0x1f) * 4
			img.SetRGBA(x, y, color.RGBA{uint8(40 + y), uint8(30 + x*2), 60 + texture, 255})
		}
	}
	return img
}

// clipImage is the loop's picture with a gesture drawn inside the rectangle of
// the clip's start.
func clipImage(clip clipFixture, start, frame int) *image.RGBA {
	img := clipLoopImage((clip.Starts[start] + frame) % clipLoop)
	if clip.ID == "wave" && (frame == 0 || frame == clip.Frames-1) {
		return img
	}
	area := clip.rects[start]
	rect := image.Rect(area.X, area.Y, area.X+area.Width, area.Y+area.Height)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			if (x*3+y*2+frame*7)%23 < 12 {
				img.SetRGBA(x, y, color.RGBA{uint8(255 - frame*5), uint8(len(clip.ID) * 30), uint8(x * 3), 255})
			}
		}
	}
	return img
}

func encodeClipJPEG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 88}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func writeFile(t testing.TB, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeManifest(t testing.TB, dir string, manifest ClipManifest) {
	t.Helper()
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "clips", "clips.json"), data)
}

// packTiles writes the sheets and the tile list of a clip, as the render script
// does, and returns the clip's entry in the manifest. picture draws a clip
// frame and loop a loop frame.
func packTiles(t testing.TB, dir string, clip ManifestClip, loop func(frame int) *image.RGBA, picture func(start, frame int) *image.RGBA) ManifestClip {
	t.Helper()
	tileAt := func(img *image.RGBA, cell int) string {
		cols := clipCols(img.Rect.Dx())
		pixels := make([]byte, 0, clipTileSize*clipTileSize*4)
		for y := cell / cols * clipTileSize; y < (cell/cols+1)*clipTileSize; y++ {
			for x := cell % cols * clipTileSize; x < (cell%cols+1)*clipTileSize; x++ {
				at := img.PixOffset(min(x, img.Rect.Dx()-1), min(y, img.Rect.Dy()-1))
				pixels = append(pixels, img.Pix[at:at+4]...)
			}
		}
		return string(pixels)
	}
	var tiles []string
	numbers := map[string]int{}
	var list []byte
	for index, start := range clip.Starts {
		for frame := 0; frame < clip.Frames; frame++ {
			under, img := loop((start+frame)%clipLoop), picture(index, frame)
			count, last, expected := 0, -1, len(tiles)
			var entries []byte
			for cell := 0; cell < clipCols(img.Rect.Dx())*clipCols(img.Rect.Dy()); cell++ {
				tile := tileAt(img, cell)
				if tile == tileAt(under, cell) {
					continue
				}
				number, ok := numbers[tile]
				if !ok {
					number = len(tiles)
					numbers[tile] = number
					tiles = append(tiles, tile)
				}
				delta := (number - expected) * 2
				if delta < 0 {
					delta = -delta - 1
				}
				entries = binary.AppendUvarint(entries, uint64(cell-last-1))
				entries = binary.AppendUvarint(entries, uint64(delta))
				count, last, expected = count+1, cell, number+1
			}
			list = append(binary.AppendUvarint(list, uint64(count)), entries...)
		}
	}
	clip.Dir, clip.Tiles = clip.ID, len(tiles)
	for number := 0; number*sheetTiles < len(tiles); number++ {
		width, height := sheetSize(len(tiles), number)
		sheet := image.NewRGBA(image.Rect(0, 0, width, height))
		for place, tile := range tiles[number*sheetTiles : min((number+1)*sheetTiles, len(tiles))] {
			for y := 0; y < clipTileSize; y++ {
				copy(sheet.Pix[sheet.PixOffset(place%sheetCols*clipTileSize, place/sheetCols*clipTileSize+y):], tile[y*clipTileSize*4:][:clipTileSize*4])
			}
		}
		writeFile(t, sheetPath(filepath.Join(dir, clip.Dir), number), encodeClipJPEG(t, sheet))
	}
	writeTileList(t, filepath.Join(dir, clip.Dir), list)
	return clip
}

func writeTileList(t testing.TB, dir string, list []byte) {
	t.Helper()
	var packed bytes.Buffer
	writer := gzip.NewWriter(&packed)
	_, _ = writer.Write(list)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "tiles.gz"), packed.Bytes())
}

func testManifest() ClipManifest {
	manifest := ClipManifest{Version: 2, Width: clipWidth, Height: clipHeight, LoopFrames: clipLoop}
	for _, fixture := range clipFixtures {
		clip := fixture.ManifestClip
		clip.Starts = append([]int(nil), clip.Starts...)
		clip.Dir, clip.Tiles = clip.ID, 1
		manifest.Clips = append(manifest.Clips, clip)
	}
	return manifest
}

// clipThemeDir renders the loop and its clips into a directory of the test.
func clipThemeDir(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	for frame := 0; frame < clipLoop; frame++ {
		writeFile(t, filepath.Join(dir, "loop", fmt.Sprintf("frame_%04d.jpg", frame+1)), encodeClipJPEG(t, clipLoopImage(frame)))
	}
	manifest := testManifest()
	for i, fixture := range clipFixtures {
		manifest.Clips[i] = packTiles(t, filepath.Join(dir, "clips"), manifest.Clips[i], clipLoopImage,
			func(start, frame int) *image.RGBA { return clipImage(fixture, start, frame) })
	}
	writeManifest(t, dir, manifest)
	return dir
}

func external(field string) Binding { return Binding{Provider: "external", Field: field} }

func clipTriggers() *Clips {
	return &Clips{
		Manifest: "clips/clips.json",
		Idle: []IdleClips{
			{IntervalSeconds: []float64{0.5, 1}, Clips: []IdleClip{{Clip: "blink"}}},
			{IntervalSeconds: []float64{2, 3}, Clips: []IdleClip{{Clip: "odd", Weight: 2}, {Clip: "vibe"}}},
		},
		Reaction: &ReactionClips{Clip: external("react"), Sequence: external("react_seq")},
		Tracks:   []TrackClip{{Clip: "talk", While: external("talking")}},
		Wake:     &WakeClip{Clip: "wave"},
	}
}

func clipTheme() *Theme {
	number := external("n")
	return &Theme{
		SchemaVersion: 2, Layout: "freeform_v2", Width: clipWidth, Height: clipHeight, Background: "#050a18",
		Text: "#ffffff", BlendMode: "accurate", Canvas: &Canvas{Width: clipWidth, Height: clipHeight},
		Performance: &Performance{TargetFPS: 24, JPEGQuality: 80},
		BackgroundSequence: &BackgroundSequence{Path: "loop", Pattern: "frame_%04d.jpg", Frames: clipLoop,
			FPS: 24, Opacity: 1, Cache: "memory"},
		Widgets: []Widget{
			// Both lie partly over the clips.
			{ID: "card", Type: "panel", Rect: Rect{X: 8, Y: 40, Width: 40, Height: 30}, Style: WidgetStyle{Background: "#2040ff80"}},
			{ID: "n", Type: "value", Rect: Rect{X: 10, Y: 60, Width: 60, Height: 20}, Binding: &number, Style: WidgetStyle{FontSize: 16}},
		},
		Clips: clipTriggers(),
	}
}

func newClipRenderer(t testing.TB, theme *Theme, dir string, wireAngle int) *Renderer {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := theme.Validate(); err != nil {
		t.Fatal(err)
	}
	r := New(theme, clipWidth, clipHeight)
	t.Cleanup(func() { _ = r.Close() })
	if wireAngle >= 0 {
		width, height := clipWidth, clipHeight
		if wireAngle%180 != 0 {
			width, height = height, width
		}
		if err := r.ConfigureWire(width, height, wireAngle); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.LoadBackgroundSequence(dir); err != nil {
		t.Fatal(err)
	}
	if err := r.LoadClips(dir); err != nil {
		t.Fatal(err)
	}
	if err := r.LoadAssets(dir); err != nil {
		t.Fatal(err)
	}
	return r
}

func decodeWhole(t testing.TB, data []byte, r *Renderer) *image.RGBA {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
	if err := r.clips.decoder.DecodeSized(data, img); err != nil {
		t.Fatal(err)
	}
	return img
}

// The tiles laid over the loop frame give exactly the pixels of the whole clip
// frame stored as one JPEG: no seam, and the right place in either orientation,
// even when the sheets do not all fit in memory.
func TestClipPictureEqualsTheWholeFrame(t *testing.T) {
	dir := clipThemeDir(t)
	for _, angle := range []int{-1, 90} {
		for _, limit := range []int{maxClipSheets, 1} {
			t.Run(fmt.Sprint(angle, limit), func(t *testing.T) {
				r := newClipRenderer(t, clipTheme(), dir, angle)
				r.clips.limit = limit
				for _, clip := range clipFixtures {
					for index, start := range clip.Starts {
						for frame := 0; frame < clip.Frames; frame++ {
							picture, err := r.ClipPicture(ClipFrame{clip.ID, start, frame})
							if err != nil {
								t.Fatal(err)
							}
							got := r.RenderBackground(r.LoopFrameTime(clipEpoch, start+frame))
							r.DrawClip(got, picture)
							data := encodeClipJPEG(t, clipImage(clip, index, frame))
							if angle >= 0 {
								if data, err = jpegcodec.RotateJPEG(data, angle); err != nil {
									t.Fatal(err)
								}
							}
							want := decodeWhole(t, data, r)
							if angle >= 0 && r.backgroundDecoder == nil {
								// Without TurboJPEG a JPEG is turned by coding it
								// again, which is not exact for tiles cut by the
								// edge: leave those out.
								whole := clipWidth / clipTileSize * clipTileSize * got.Stride
								got.Pix, want.Pix = got.Pix[:whole], want.Pix[:whole]
							}
							if !bytes.Equal(got.Pix, want.Pix) {
								t.Fatalf("%s start %d frame %d differs from the whole frame", clip.ID, start, frame)
							}
						}
					}
				}
				if sheets := len(r.clips.sheets); (limit == 1) != (sheets <= 2) {
					t.Errorf("%d sheets in memory with a limit of %d", sheets, limit)
				}
			})
		}
	}
}

// Only tiles that differ from the loop are stored, and equal ones once.
func TestClipTilesAreShared(t *testing.T) {
	r := newClipRenderer(t, clipTheme(), clipThemeDir(t), -1)
	for id, want := range map[string]int{"wave": 0, "blink": 2, "odd": 6, "talk": 1} {
		picture, err := r.ClipPicture(ClipFrame{Clip: id})
		if err != nil {
			t.Fatal(err)
		}
		if len(picture.tiles) != want {
			t.Errorf("%s shows %d tiles in its first frame, want %d", id, len(picture.tiles), want)
		}
	}
	// A picture that does not move, at two starts over a loop that does not
	// either, needs each tile once.
	still := func() *image.RGBA { return image.NewRGBA(image.Rect(0, 0, clipWidth, clipHeight)) }
	clip := packTiles(t, t.TempDir(), ManifestClip{ID: "still", Frames: 4, Starts: []int{0, 12}},
		func(int) *image.RGBA { return still() },
		func(_, _ int) *image.RGBA {
			img := still()
			img.Set(3, 3, color.White)
			img.Set(40, 100, color.White)
			return img
		})
	if clip.Tiles != 2 {
		t.Errorf("%d tiles, want 2", clip.Tiles)
	}
}

func TestLoadClipTilesRejectsBadLists(t *testing.T) {
	clip := &ManifestClip{ID: "x", Frames: 2, Starts: []int{0}, Dir: "x", Tiles: 2}
	for name, test := range map[string]struct {
		list []byte
		ok   bool
	}{
		"good":            {[]byte{2, 0, 0, 3, 0, 1, 1, 3}, true}, // tiles 0 and 1, then 0 again
		"cut":             {[]byte{2, 0, 0, 3, 0, 1, 1}, false},
		"longer":          {[]byte{2, 0, 0, 3, 0, 1, 1, 3, 0}, false},
		"unused tile":     {[]byte{1, 0, 0, 1, 1, 1}, false},
		"unknown tile":    {[]byte{2, 0, 0, 3, 0, 1, 1, 0}, false},
		"skipped tile":    {[]byte{2, 0, 2, 3, 0, 1, 1, 3}, false},
		"negative tile":   {[]byte{2, 0, 0, 3, 0, 1, 1, 5}, false},
		"outside":         {[]byte{2, 0, 0, 9, 0, 1, 1, 3}, false},
		"oversized count": {[]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x7f}, false},
		"empty":           {nil, false},
	} {
		dir := t.TempDir()
		writeFile(t, sheetPath(dir, 0), nil)
		writeTileList(t, dir, test.list)
		if _, err := loadClipTiles(dir, clip, 6); (err == nil) != test.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "tiles.gz"), []byte("not gzip"))
	if _, err := loadClipTiles(dir, clip, 6); err == nil {
		t.Error("a file that is not gzip was accepted")
	}
}

// rotateRect agrees with rotateRGBAInto for every right angle.
func TestRotateRect(t *testing.T) {
	rect := image.Rect(3, 5, 9, 17)
	src := image.NewRGBA(image.Rect(0, 0, 20, 30))
	fillRect(src, rect, color.RGBA{255, 255, 255, 255})
	for _, angle := range []int{0, 90, 180, 270} {
		size := image.Rect(0, 0, 20, 30)
		if angle%180 != 0 {
			size = image.Rect(0, 0, 30, 20)
		}
		turned, want := image.NewRGBA(size), image.NewRGBA(size)
		rotateRGBAInto(turned, src, angle)
		fillRect(want, rotateRect(rect, 20, 30, angle), color.RGBA{255, 255, 255, 255})
		if !bytes.Equal(turned.Pix, want.Pix) {
			t.Fatalf("%d degrees: wrong rectangle %v", angle, rotateRect(rect, 20, 30, angle))
		}
	}
}

// A dimmed loop dims its clips too.
func TestClipFollowsBackgroundOpacity(t *testing.T) {
	theme := clipTheme()
	theme.BackgroundSequence.Opacity = 0.5
	r := newClipRenderer(t, theme, clipThemeDir(t), -1)
	picture, err := r.ClipPicture(ClipFrame{"wave", 0, 1})
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(picture.bounds)
	r.DrawClip(img, picture)
	if len(picture.tiles) == 0 {
		t.Fatal("no tiles")
	}
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 128 {
			t.Fatal("the clip is brighter than the dimmed loop can be")
		}
	}
}

func TestLoopFrameTime(t *testing.T) {
	r := newClipRenderer(t, clipTheme(), clipThemeDir(t), -1)
	for offset := 0; offset < 2000; offset += 37 {
		now := clipEpoch.Add(time.Duration(offset) * time.Millisecond)
		for frame := 0; frame < 2*clipLoop; frame++ {
			at := r.LoopFrameTime(now, frame)
			if r.backgroundIndex(at) != frame%clipLoop || at.Before(now) || at.Sub(now) > time.Second {
				t.Fatalf("%v, frame %d: got %v showing %d", now, frame, at, r.backgroundIndex(at))
			}
		}
	}
}

// Every frame the cache makes, with clips coming and going by themselves, is
// the plain path's JPEG byte for byte, and no clip leaves traces in the loop
// frames that later passes reuse.
func TestFrameCacheWithClips(t *testing.T) {
	dir := clipThemeDir(t)
	for _, backend := range frameCacheBackends() {
		testFrameCacheWithClips(t, dir, backend, 90)
		// The cut edge of the canvas comes first, so tiles straddle MCUs.
		testFrameCacheWithClips(t, dir, backend, 270)
	}
}

func testFrameCacheWithClips(t *testing.T, dir, backend string, angle int) {
	t.Run(fmt.Sprint(backend, angle), func(t *testing.T) {
		r := newClipRenderer(t, clipTheme(), dir, angle)
		if r.backgroundDecoder == nil {
			t.Skip("the renderer has no background decoder in this build")
		}
		cache, err := r.NewFrameCache(80, backend)
		if err != nil {
			t.Fatal(err)
		}
		defer cache.Close()
		plain, err := jpegcodec.NewEncoder(jpegcodec.Config{Width: r.OutputWidth(), Height: r.OutputHeight(), Quality: 80, Backend: backend})
		if err != nil {
			t.Fatal(err)
		}
		defer plain.Close()
		rng := rand.New(rand.NewSource(3))
		player := r.NewClipPlayer(rand.New(rand.NewSource(4)))
		overlay := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
		canvas := image.NewRGBA(overlay.Rect)
		values := map[string]interface{}{"react_seq": 0, "react": "", "talking": false, "n": 0}
		data := map[string]interface{}{"external": values}
		now, played, without := clipEpoch, map[string]int{}, 0
		for frame := 0; frame < 3000; frame++ {
			if frame%24 == 0 {
				values["n"] = frame / 72 // the overlay changes under the clips
				r.RenderOutputOverlayInto(overlay, data, now)
				if err := cache.SetOverlay(overlay, now); err != nil {
					t.Fatal(err)
				}
			}
			if rng.Intn(60) == 0 {
				values["talking"] = !values["talking"].(bool)
			}
			if rng.Intn(80) == 0 {
				values["react_seq"] = frame
				values["react"] = []string{"wave", "vibe", "odd", "nonsense"}[rng.Intn(4)]
			}
			var picture *ClipPicture
			if clip, ok := player.Next(now, data, true); ok {
				if (clip.Start+clip.Frame)%clipLoop != r.backgroundIndex(now) {
					t.Fatalf("frame %d: %+v over loop frame %d", frame, clip, r.backgroundIndex(now))
				}
				if picture, err = r.ClipPicture(clip); err != nil {
					t.Fatal(err)
				}
				played[clip.Clip]++
			} else {
				without++
			}
			got, err := cache.EncodeClip(now, picture)
			if err != nil {
				t.Fatal(err)
			}
			r.RenderBackgroundInto(canvas, now)
			r.DrawClip(canvas, picture)
			r.Composite(canvas, overlay)
			want, err := plain.Encode(canvas)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("frame %d, clips so far %v: cached JPEG differs from the plain one", frame, played)
			}
			step := 1
			if choice := rng.Intn(20); choice < 2 {
				step = choice * 2 // the same frame again, or a skipped one
			}
			now = now.Add(time.Duration(step) * time.Second / 24)
		}
		for _, clip := range clipFixtures {
			if played[clip.ID] == 0 {
				t.Errorf("%s never played: %v", clip.ID, played)
			}
		}
		stats := cache.Stats()
		if without == 0 || stats.FullFrames*4 > stats.Frames {
			t.Errorf("the mix does not test splicing: %d frames without a clip, %+v", without, stats)
		}
	})
}

func TestLoadClips(t *testing.T) {
	load := func(t *testing.T, change func(dir string, theme *Theme)) (*Renderer, error) {
		dir, theme := clipThemeDir(t), clipTheme()
		if change != nil {
			change(dir, theme)
		}
		r := New(theme, clipWidth, clipHeight)
		t.Cleanup(func() { _ = r.Close() })
		if err := r.LoadBackgroundSequence(dir); err != nil {
			t.Fatal(err)
		}
		return r, r.LoadClips(dir)
	}
	r, err := load(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if starts, frames, ok := r.ClipStarts("wave"); !ok || frames != 8 || fmt.Sprint(starts) != "[0 12]" {
		t.Fatalf("wave: %v %d %t", starts, frames, ok)
	}
	for _, bad := range []ClipFrame{{"none", 0, 0}, {"wave", 5, 0}, {"wave", 0, 8}, {"wave", 0, -1}} {
		if _, err := r.ClipPicture(bad); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}

	// Clips that were not rendered are not an error.
	r, err = load(t, func(dir string, _ *Theme) { _ = os.RemoveAll(filepath.Join(dir, "clips")) })
	if err != nil || r.NewClipPlayer(rand.New(rand.NewSource(1))) != nil {
		t.Fatalf("without a manifest: %v", err)
	}
	if _, ok := r.NewClipPlayer(nil).Next(clipEpoch, nil, true); ok {
		t.Fatal("a nil player plays")
	}
	for name, change := range map[string]func(string, *Theme){
		"missing sheet": func(dir string, _ *Theme) {
			_ = os.Remove(filepath.Join(dir, "clips", "wave", "sheet_0000.jpg"))
		},
		"missing tile list": func(dir string, _ *Theme) { _ = os.Remove(filepath.Join(dir, "clips", "wave", "tiles.gz")) },
		"not JSON":          func(dir string, _ *Theme) { writeFile(t, filepath.Join(dir, "clips", "clips.json"), []byte("{")) },
		"other loop": func(dir string, _ *Theme) {
			writeManifest(t, dir, ClipManifest{Version: 2, Width: clipWidth, Height: clipHeight, LoopFrames: 12})
		},
	} {
		r, err := load(t, change)
		if err == nil {
			t.Errorf("%s: no error", name)
		}
		if r.NewClipPlayer(rand.New(rand.NewSource(1))) != nil {
			t.Errorf("%s: clips are loaded anyway", name)
		}
	}
}

func TestClipManifestValidate(t *testing.T) {
	valid := testManifest()
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for want, change := range map[string]func(*ClipManifest){
		"version":          func(m *ClipManifest) { m.Version = 1 },
		"required":         func(m *ClipManifest) { m.LoopFrames = 0 },
		"clip id":          func(m *ClipManifest) { m.Clips[0].ID = "../x" },
		"duplicate":        func(m *ClipManifest) { m.Clips[1].ID = "wave" },
		"0 frames":         func(m *ClipManifest) { m.Clips[0].Frames = 0 },
		"no starts":        func(m *ClipManifest) { m.Clips[0].Starts = nil },
		"one start":        func(m *ClipManifest) { m.Clips[4].Frames = 12 },
		"repeated start":   func(m *ClipManifest) { m.Clips[0].Starts[1] = 0 },
		"invalid":          func(m *ClipManifest) { m.Clips[0].Starts[0] = clipLoop },
		"unsafe directory": func(m *ClipManifest) { m.Clips[0].Dir = "../other" },
		"0 tiles":          func(m *ClipManifest) { m.Clips[0].Tiles = 0 },
	} {
		manifest := testManifest()
		change(&manifest)
		if err := manifest.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error with %q, got %v", want, err)
		}
	}
}

func TestClipsValidate(t *testing.T) {
	for name, change := range map[string]func(*Theme){
		"no loop":          func(th *Theme) { th.BackgroundSequence = nil },
		"no manifest":      func(th *Theme) { th.Clips.Manifest = "" },
		"unsafe manifest":  func(th *Theme) { th.Clips.Manifest = "../clips.json" },
		"one interval":     func(th *Theme) { th.Clips.Idle[0].IntervalSeconds = []float64{3} },
		"interval order":   func(th *Theme) { th.Clips.Idle[0].IntervalSeconds = []float64{3, 2} },
		"zero interval":    func(th *Theme) { th.Clips.Idle[0].IntervalSeconds = []float64{0, 2} },
		"empty pool":       func(th *Theme) { th.Clips.Idle[0].Clips = nil },
		"unnamed clip":     func(th *Theme) { th.Clips.Idle[0].Clips[0].Clip = "" },
		"weight":           func(th *Theme) { th.Clips.Idle[0].Clips[0].Weight = -1 },
		"hours":            func(th *Theme) { th.Clips.Idle[0].Clips[0].Hours = "22-6" },
		"hours range":      func(th *Theme) { th.Clips.Idle[0].Clips[0].Hours = "22:00-25:00" },
		"hours empty":      func(th *Theme) { th.Clips.Idle[0].Clips[0].Hours = "22:00-22:00" },
		"reaction":         func(th *Theme) { th.Clips.Reaction.Sequence.Field = "" },
		"track binding":    func(th *Theme) { th.Clips.Tracks[0].While.Provider = "" },
		"track clip":       func(th *Theme) { th.Clips.Tracks[0].Clip = "" },
		"wake clip":        func(th *Theme) { th.Clips.Wake.Clip = "" },
		"wake idle":        func(th *Theme) { th.Clips.Wake.MinIdleSeconds = -1 },
		"variant manifest": func(th *Theme) { th.Variants = clipVariants("/etc/clips.json") },
		"variant of none":  func(th *Theme) { th.Clips = nil; th.Variants = clipVariants("other.json") },
	} {
		theme := clipTheme()
		if err := theme.Validate(); err != nil {
			t.Fatal(err)
		}
		change(theme)
		if theme.Validate() == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func clipVariants(manifest string) *Variants {
	return &Variants{Default: "a", Options: map[string]Variant{
		"a": {}, "b": {BackgroundSequencePath: "b/loop", ClipsManifest: manifest}, "c": {BackgroundSequencePath: "c/loop"},
	}}
}

func TestVariantChoosesItsClips(t *testing.T) {
	for id, want := range map[string]string{"a": "clips/clips.json", "b": "b/clips.json", "c": ""} {
		theme := clipTheme()
		original := theme.Clips
		theme.Variants = clipVariants("b/clips.json")
		if _, err := theme.ApplyVariant(id); err != nil {
			t.Fatal(err)
		}
		got := ""
		if theme.Clips != nil {
			got = theme.Clips.Manifest
			if len(theme.Clips.Idle) != 2 {
				t.Errorf("%s lost the shared triggers", id)
			}
		}
		if got != want {
			t.Errorf("variant %s plays %q, want %q", id, got, want)
		}
		if original.Manifest != "clips/clips.json" {
			t.Error("the theme's own clips were changed")
		}
	}
}

func TestClipBindingsAreSensorReadings(t *testing.T) {
	theme := clipTheme()
	theme.Clips.Tracks[0].While = Binding{Provider: "cpu", Field: "load"}
	if readings := New(theme, clipWidth, clipHeight).SensorReadings(); !readings["cpu.load"] || !readings["external.react_seq"] {
		t.Fatalf("readings: %v", readings)
	}
}
