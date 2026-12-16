package nativerender

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"

	"github.com/oae/sensorpanel/pkg/jpegcodec"
)

// A clip's pictures are stored as tiles of 16x16 pixels, the MCU of a 4:2:0
// JPEG, on a grid that starts at the canvas's top left corner. A tile is stored
// only where a clip frame differs from its loop frame, and only once, however
// many frames and starts show it. Because a JPEG codes every MCU on its own,
// the tiles decode to the pixels a JPEG of the whole clip frame would have.
//
// The clip's directory holds
//
//   - sheet_0000.jpg, sheet_0001.jpg, ...: the distinct tiles, sheetTiles to a
//     sheet, sheetCols to a row, numbered from 0 across the sheets in the order
//     in which the frames first use them. The last sheet has only as many rows
//     as it needs. Tiles cut by the edge of the canvas are filled up to 16x16.
//   - tiles.gz: which tiles each frame shows, for each start in the manifest's
//     order, frame by frame. A frame is the number of its tiles and, for each in
//     the order of the grid's cells (row by row), two numbers: how many cells
//     were skipped since the previous tile, and the tile's number minus the
//     expected one, zigzag coded (0, -1, 1, -2, ... as 0, 1, 2, 3, ...).
//     Expected is the number after the previous tile's and, for the first tile
//     of a frame, the lowest number not used so far. All numbers are unsigned
//     varints (LEB128), and the whole file is compressed with gzip.
const (
	clipTileSize = 16
	sheetCols    = 32
	sheetRows    = 16
	sheetTiles   = sheetCols * sheetRows

	maxClipTiles  = 1 << 22
	maxTileListed = 64 << 20 // bytes of an uncompressed tiles.gz
)

// maxClipSheets bounds the decoded sheets kept in memory (512 KB each). A large
// gesture uses tiles of up to about 35 sheets in one frame; a talk track fits
// in two and is then shown without decoding anything.
const maxClipSheets = 64

// clipSet is the loaded manifest.
type clipSet struct {
	decoder jpegcodec.SizedDecoder // the loop's own, so that equal data gives equal pixels
	dir     string                 // of the manifest
	clips   map[string]*loadedClip
	sheets  map[sheetKey]*clipSheet
	limit   int         // sheets to keep
	turn    uint64      // counts the pictures made
	picture ClipPicture // the last one
	listed  []tileAt    // its scratch
}

type loadedClip struct {
	*ManifestClip
	tiles *clipTiles
}

// clipTiles is a clip's uncompressed tiles.gz and where its frames are in it.
type clipTiles struct {
	data   []byte
	frames []tileListPos
}

type tileListPos struct {
	offset int
	seen   int // tiles used by the frames before
}

type tileAt struct{ cell, tile int }

type sheetKey struct {
	clip   string
	number int
}

// clipSheet is a decoded sheet in the output orientation.
type clipSheet struct {
	image.RGBA
	turn uint64 // when it was last used
}

// ClipFrame names one picture of a clip.
type ClipFrame struct {
	Clip  string
	Start int // the loop frame the clip started at
	Frame int // counted from 0
}

// ClipPicture is what a clip frame changes on its loop frame, in the output
// orientation.
type ClipPicture struct {
	frame  ClipFrame
	valid  bool
	bounds image.Rectangle // of the output it belongs on
	tiles  []placedTile
}

// placedTile is one tile of a picture: rect of the output shows the part of
// sheet that begins at from.
type placedTile struct {
	rect  image.Rectangle
	sheet *clipSheet
	from  image.Point
}

// copyTo copies the tile's pixels for part of its rectangle to dst, moved by
// offset.
func (t *placedTile) copyTo(dst *image.RGBA, part image.Rectangle, offset image.Point) {
	width := part.Dx() * 4
	from := t.sheet.PixOffset(t.from.X+part.Min.X-t.rect.Min.X, t.from.Y+part.Min.Y-t.rect.Min.Y)
	to := dst.PixOffset(part.Min.X+offset.X, part.Min.Y+offset.Y)
	for range part.Dy() {
		copy(dst.Pix[to:to+width], t.sheet.Pix[from:from+width])
		from += t.sheet.Stride
		to += dst.Stride
	}
}

// clipCols is how many tiles cover a length in pixels.
func clipCols(length int) int { return (length + clipTileSize - 1) / clipTileSize }

func sheetPath(dir string, number int) string {
	return filepath.Join(dir, fmt.Sprintf("sheet_%04d.jpg", number))
}

// loadClipTiles reads and checks a clip's tiles.gz, for a canvas of the given
// number of cells, and checks that its sheets exist.
func loadClipTiles(dir string, clip *ManifestClip, cells int) (*clipTiles, error) {
	packed, err := os.ReadFile(filepath.Join(dir, "tiles.gz"))
	if err != nil {
		return nil, err
	}
	reader, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return nil, fmt.Errorf("tiles.gz: %w", err)
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxTileListed+1))
	if err != nil {
		return nil, fmt.Errorf("tiles.gz: %w", err)
	}
	if len(data) > maxTileListed {
		return nil, errors.New("tiles.gz is too large")
	}
	tiles := &clipTiles{data: data, frames: make([]tileListPos, 0, len(clip.Starts)*clip.Frames)}
	var list []tileAt
	at := tileListPos{}
	for range cap(tiles.frames) {
		tiles.frames = append(tiles.frames, at)
		if list, at, err = tiles.read(list[:0], at, cells, clip.Tiles); err != nil {
			return nil, fmt.Errorf("tiles.gz: frame %d: %w", len(tiles.frames)-1, err)
		}
	}
	if at.offset != len(data) || at.seen != clip.Tiles {
		return nil, errors.New("tiles.gz does not fit the manifest")
	}
	for number := 0; number*sheetTiles < clip.Tiles; number++ {
		if _, err := os.Stat(sheetPath(dir, number)); err != nil {
			return nil, err
		}
	}
	return tiles, nil
}

// read appends the tiles of the frame at a position to list and returns the
// position of the next frame. The numbers are checked against the number of
// cells and tiles there are.
func (t *clipTiles) read(list []tileAt, at tileListPos, cells, tiles int) ([]tileAt, tileListPos, error) {
	bad := false
	next := func() int {
		value, n := binary.Uvarint(t.data[at.offset:])
		if n <= 0 || value > 1<<31 {
			bad = true
			return 0
		}
		at.offset += n
		return int(value)
	}
	count, cell, expected := next(), -1, at.seen
	for i := 0; i < count && !bad; i++ {
		cell += 1 + next()
		delta := next()
		tile := expected + (delta>>1 ^ -(delta & 1))
		if bad || cell >= cells || tile < 0 || tile > at.seen || tile >= tiles {
			return list, at, errors.New("invalid tile")
		}
		list = append(list, tileAt{cell, tile})
		expected = tile + 1
		at.seen = max(at.seen, expected)
	}
	if bad {
		return list, at, errors.New("invalid number")
	}
	return list, at, nil
}

// ClipPicture returns one clip frame for DrawClip and FrameCache.EncodeClip.
// The picture is valid until the next call.
func (r *Renderer) ClipPicture(frame ClipFrame) (*ClipPicture, error) {
	set := r.clips
	if set == nil || set.clips[frame.Clip] == nil {
		return nil, fmt.Errorf("no clip %q", frame.Clip)
	}
	picture := &set.picture
	if picture.valid && picture.frame == frame {
		return picture, nil
	}
	clip := set.clips[frame.Clip]
	if frame.Frame < 0 || frame.Frame >= clip.Frames {
		return nil, fmt.Errorf("clip %q has frames 0-%d, not %d", frame.Clip, clip.Frames-1, frame.Frame)
	}
	index := -1
	for i, start := range clip.Starts {
		if start == frame.Start {
			index = i*clip.Frames + frame.Frame
		}
	}
	if index < 0 {
		return nil, fmt.Errorf("clip %q does not start at loop frame %d", frame.Clip, frame.Start)
	}
	set.turn++
	picture.valid = false
	picture.tiles = picture.tiles[:0]
	picture.bounds = image.Rect(0, 0, r.outputWidth, r.outputHeight)
	cols := clipCols(r.width)
	var err error
	if set.listed, _, err = clip.tiles.read(set.listed[:0], clip.tiles.frames[index], cols*clipCols(r.height), clip.Tiles); err != nil {
		return nil, fmt.Errorf("clip %q: %w", frame.Clip, err)
	}
	canvas := image.Rect(0, 0, r.width, r.height)
	for _, listed := range set.listed {
		number, place := listed.tile/sheetTiles, listed.tile%sheetTiles
		sheet, err := r.clipSheet(clip, number)
		if err != nil {
			return nil, fmt.Errorf("clip %q sheet %d: %w", frame.Clip, number, err)
		}
		corner := image.Pt(listed.cell%cols, listed.cell/cols).Mul(clipTileSize)
		rect := image.Rectangle{Min: corner, Max: corner.Add(image.Pt(clipTileSize, clipTileSize))}.Intersect(canvas)
		corner = image.Pt(place%sheetCols, place/sheetCols).Mul(clipTileSize)
		from := image.Rectangle{Min: corner, Max: corner.Add(rect.Size())}
		if r.wireOutput {
			width, height := sheetSize(clip.Tiles, number)
			rect = rotateRect(rect, r.width, r.height, r.wireAngle)
			from = rotateRect(from, width, height, r.wireAngle)
		}
		picture.tiles = append(picture.tiles, placedTile{rect: rect, sheet: sheet, from: from.Min})
	}
	picture.frame, picture.valid = frame, true
	return picture, nil
}

// sheetSize is the size in pixels of a clip's sheet as it is stored.
func sheetSize(tiles, number int) (width, height int) {
	left := min(tiles-number*sheetTiles, sheetTiles)
	return sheetCols * clipTileSize, (left + sheetCols - 1) / sheetCols * clipTileSize
}

// clipSheet returns a decoded sheet. It is not dropped before the next picture.
func (r *Renderer) clipSheet(clip *loadedClip, number int) (*clipSheet, error) {
	set := r.clips
	key := sheetKey{clip.ID, number}
	if sheet := set.sheets[key]; sheet != nil {
		sheet.turn = set.turn
		return sheet, nil
	}
	data, err := os.ReadFile(sheetPath(filepath.Join(set.dir, clip.Dir), number))
	if err != nil {
		return nil, err
	}
	width, height := sheetSize(clip.Tiles, number)
	if r.wireOutput {
		// Turned exactly like the loop's frames, so that the tiles get the
		// pixels that a turned JPEG of the whole clip frame would have.
		if data, err = jpegcodec.RotateJPEG(data, r.wireAngle); err != nil {
			return nil, err
		}
		if r.wireAngle%180 != 0 {
			width, height = height, width
		}
	}
	sheet := &clipSheet{}
	if len(set.sheets) >= set.limit {
		// Reuse the memory of the sheet that was not needed for the longest
		// time, unless the current picture needs them all.
		var oldest sheetKey
		for key, candidate := range set.sheets {
			if candidate.turn != set.turn && (sheet.Pix == nil || candidate.turn < sheet.turn) {
				oldest, sheet = key, candidate
			}
		}
		delete(set.sheets, oldest)
	}
	size := width * height * 4
	if cap(sheet.Pix) < size {
		sheet.Pix = make([]byte, size, sheetTiles*clipTileSize*clipTileSize*4)
	}
	sheet.RGBA = image.RGBA{Pix: sheet.Pix[:size], Stride: width * 4, Rect: image.Rect(0, 0, width, height)}
	if err := set.decoder.DecodeSized(data, &sheet.RGBA); err != nil {
		return nil, err
	}
	if opacity := clamp(r.backgroundOpacity, 0, 1); opacity < 1 {
		factor := uint16(opacity * 256) // as drawBackgroundSequence dims the loop
		for i := 0; i < size; i += 4 {
			for c := i; c < i+3; c++ {
				sheet.Pix[c] = uint8(uint16(sheet.Pix[c]) * factor >> 8)
			}
		}
	}
	sheet.turn = set.turn
	set.sheets[key] = sheet
	return sheet, nil
}

// DrawClip lays a clip picture over the background that RenderBackgroundInto
// drew for its loop frame, before the overlay is composited.
func (r *Renderer) DrawClip(img *image.RGBA, picture *ClipPicture) {
	if picture == nil || img.Rect != picture.bounds {
		return
	}
	for i := range picture.tiles {
		tile := &picture.tiles[i]
		tile.copyTo(img, tile.rect, image.Point{})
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
