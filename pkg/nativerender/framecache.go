package nativerender

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"time"

	"github.com/oae/sensorpanel/pkg/jpegcodec"
)

// FrameCache produces the JPEG of an animated frame (the background loop
// under the overlay) without decoding, compositing and encoding the whole
// frame every time. Its output is, byte for byte, what the plain path
// (RenderBackgroundInto, Composite, then the encoder) produces.
//
// A loop repeats: the frame shown now was shown one loop ago, and nearly all
// of it looked the same then, because the overlay changes in a few places a
// second. The cache keeps, for every loop frame, the entropy-coded bits of
// each MCU of the JPEG it last sent, and remembers which overlay content each
// was made with. To send the frame again it handles only the MCUs whose
// overlay changed since:
//
//   - their background pixels are decoded from a small JPEG spliced together
//     from the loop frame's own bits for those MCUs,
//   - the overlay is blended over them and the result encoded, as a small
//     atlas image,
//   - and the atlas's bits are spliced between the kept ones.
//
// See jpegcodec.Splicer for why the pieces fit. Neither the decoder nor the
// encoder is trusted to allow this: NewFrameCache checks both on real data
// and refuses the cache when the results differ.
type FrameCache struct {
	renderer *Renderer
	encoder  jpegcodec.SizedEncoder
	decoder  jpegcodec.SizedDecoder
	splicer  *jpegcodec.Splicer
	header   []byte
	grid     jpegcodec.MCUGrid
	class    []uint8 // per MCU

	overlay   *image.RGBA // the overlay the versions describe
	version   []uint32    // per MCU: stamp of the overlay update that last changed it
	changedAt []int64     // per MCU: time of that update in Unix nanoseconds, 0 for never
	stamp     uint32
	hot       int       // MCUs whose overlay changed within the last loop
	hotAt     time.Time // when hot was counted

	frames []cachedFrame
	spare  jpegcodec.MCUIndex
	before []uint32 // a frame's versions before a clip

	scratch      *image.RGBA // a decoded loop frame
	atlas        [jpegcodec.MCUClasses]image.RGBA
	atlasOverlay [jpegcodec.MCUClasses]image.RGBA
	atlasIndex   [jpegcodec.MCUClasses]jpegcodec.MCUIndex
	dirty        [jpegcodec.MCUClasses][]int32 // MCUs to produce, those a clip covers last
	fromLoop     [jpegcodec.MCUClasses]int     // how many of them show the loop frame
	covered      []bool                        // per MCU: hidden by a clip's tile
	atlasSlot    []int32                       // per dirty MCU: its place in its class's atlas
	sourceBits   jpegcodec.MCUIndex
	sourceJPEG   []byte
	out          []byte

	stats FrameCacheStats
}

// FrameCacheStats counts the work a FrameCache did.
type FrameCacheStats struct {
	Frames     uint64 // frames produced
	MCUs       uint64 // MCUs decoded, composited and encoded
	FullFrames uint64 // frames produced the plain way
}

type cachedFrame struct {
	index   jpegcodec.MCUIndex // the JPEG last sent for this loop frame
	version []uint32           // per MCU: overlay version its bits were made with

	// The loop frame's own JPEG, taken apart on first use.
	source       jpegcodec.MCUIndex
	sourceSplice *jpegcodec.Splicer
	sourceHeader []byte
	sourceState  int8 // 0 not prepared, 1 ready, -1 cannot be taken apart
}

// ErrNoFrameCache is returned by NewFrameCache for a renderer whose frames
// cannot be cached: no animated wire-orientation background, or a codec
// whose streams cannot be spliced.
var ErrNoFrameCache = errors.New("frame cache unavailable")

// NewFrameCache returns a cache for the renderer's animated background in the
// wire orientation, encoding like a jpegcodec encoder of the given quality
// and backend.
func (r *Renderer) NewFrameCache(quality int, backend string) (*FrameCache, error) {
	if !r.wireOutput || len(r.backgroundPaths) < 2 || r.backgroundFPS <= 0 ||
		r.backgroundDecoder == nil || clamp(r.backgroundOpacity, 0, 1) < 1 {
		return nil, ErrNoFrameCache
	}
	decoder, ok := r.backgroundDecoder.(jpegcodec.SizedDecoder)
	if !ok {
		return nil, ErrNoFrameCache
	}
	// The atlas of a class is never larger than the frame rounded up to whole
	// MCUs, whatever the subsampling.
	codec, err := jpegcodec.NewEncoder(jpegcodec.Config{
		Width: (r.outputWidth + 15) / 16 * 16, Height: (r.outputHeight + 15) / 16 * 16,
		Quality: quality, Backend: backend,
	})
	if err != nil {
		return nil, err
	}
	encoder, ok := codec.(jpegcodec.SizedEncoder)
	if !ok {
		_ = codec.Close()
		return nil, ErrNoFrameCache
	}
	splicer, header, err := jpegcodec.NewVerifiedSplicer(encoder, r.outputWidth, r.outputHeight)
	if err != nil {
		_ = codec.Close()
		return nil, fmt.Errorf("%w: %v", ErrNoFrameCache, err)
	}
	mcuW, mcuH := splicer.MCUSize()
	grid := jpegcodec.NewMCUGrid(r.outputWidth, r.outputHeight, mcuW, mcuH)
	count := grid.Count()
	c := &FrameCache{
		renderer: r, encoder: encoder, decoder: decoder, splicer: splicer,
		header: append([]byte(nil), header...), grid: grid,
		class:     make([]uint8, count),
		version:   make([]uint32, count),
		changedAt: make([]int64, count),
		atlasSlot: make([]int32, count),
		covered:   make([]bool, count),
		frames:    make([]cachedFrame, len(r.backgroundPaths)),
		scratch:   image.NewRGBA(image.Rect(0, 0, r.outputWidth, r.outputHeight)),
	}
	for m := range c.class {
		c.class[m] = uint8(grid.Class(m))
	}
	for i := range c.frames {
		c.frames[i].version = make([]uint32, count)
	}
	if err := c.verifyDecoder(); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("%w: %v", ErrNoFrameCache, err)
	}
	return c, nil
}

// verifyDecoder proves on the first loop frame that decoding MCUs apart, in
// any order, gives the pixels of decoding the whole frame.
func (c *FrameCache) verifyDecoder() error {
	frame := &c.frames[0]
	data, err := c.renderer.backgroundData(0)
	if err != nil {
		return err
	}
	if err := c.renderer.backgroundDecoder.DecodeInto(data, c.scratch); err != nil {
		return err
	}
	if !c.prepareSource(0, frame) {
		return errors.New("the loop's JPEGs cannot be taken apart")
	}
	for class := range c.dirty {
		c.dirty[class] = c.dirty[class][:0]
	}
	for m := len(c.class) - 1; m >= 0; m-- { // not the order of the frame
		c.dirty[c.class[m]] = append(c.dirty[c.class[m]], int32(m))
	}
	rowBytes := c.grid.MCUWidth * 4
	for class, list := range c.dirty {
		if len(list) == 0 {
			continue
		}
		atlas, _, perRow := c.prepareAtlas(class, len(list))
		if err := c.decodeSource(frame, class, list, atlas); err != nil {
			return err
		}
		cellW, cellH := c.grid.Cell(class)
		for place, m := range list {
			at := (place/perRow*cellH)*atlas.Stride + (place%perRow)*cellW*4
			origin := (int(m)/c.grid.Cols*c.grid.MCUHeight)*c.scratch.Stride + (int(m)%c.grid.Cols)*rowBytes
			for y := 0; y < cellH; y++ {
				if !bytes.Equal(atlas.Pix[at+y*atlas.Stride:][:cellW*4], c.scratch.Pix[origin+y*c.scratch.Stride:][:cellW*4]) {
					return errors.New("MCUs decoded apart differ from the decoded frame")
				}
			}
		}
	}
	return nil
}

// Close releases the cache's encoder.
func (c *FrameCache) Close() error {
	if c == nil || c.encoder == nil {
		return nil
	}
	err := c.encoder.Close()
	c.encoder = nil
	return err
}

// Stats returns the work done so far.
func (c *FrameCache) Stats() FrameCacheStats { return c.stats }

// SetOverlay tells the cache what Encode composites over the background from
// now on. The image is copied. Only MCUs whose overlay pixels differ from the
// previous overlay are encoded again. now is the time of the change.
func (c *FrameCache) SetOverlay(overlay *image.RGBA, now time.Time) error {
	if overlay == nil || overlay.Rect != c.scratch.Rect || overlay.Stride != c.scratch.Stride {
		return fmt.Errorf("frame cache overlay is not a %dx%d wire image", c.grid.Width, c.grid.Height)
	}
	first := c.overlay == nil
	if first {
		c.overlay = image.NewRGBA(overlay.Rect)
	}
	c.stamp++
	stride, mcuBytes := overlay.Stride, c.grid.MCUWidth*4
	for row := 0; row < c.grid.Rows; row++ {
		top := row * c.grid.MCUHeight
		bottom := min(top+c.grid.MCUHeight, c.grid.Height)
		if !first && bytes.Equal(overlay.Pix[top*stride:bottom*stride], c.overlay.Pix[top*stride:bottom*stride]) {
			continue
		}
		for col := 0; col < c.grid.Cols; col++ {
			left := col * mcuBytes
			right := min(left+mcuBytes, c.grid.Width*4)
			differs := first
			for y := top; y < bottom && !differs; y++ {
				differs = !bytes.Equal(overlay.Pix[y*stride+left:y*stride+right], c.overlay.Pix[y*stride+left:y*stride+right])
			}
			if !differs {
				continue
			}
			for y := top; y < bottom; y++ {
				copy(c.overlay.Pix[y*stride+left:y*stride+right], overlay.Pix[y*stride+left:y*stride+right])
			}
			m := row*c.grid.Cols + col
			c.version[m] = c.stamp
			if !first { // the first overlay is not a change
				c.changedAt[m] = now.UnixNano()
			}
		}
	}
	c.hotAt = time.Time{}
	return nil
}

// Worthwhile reports whether caching currently saves work. When most of the
// overlay keeps changing, nearly every MCU is new in every frame and the
// plain path is cheaper; the caller should then use it.
func (c *FrameCache) Worthwhile(now time.Time) bool {
	if c.overlay == nil {
		return false
	}
	if since := now.Sub(c.hotAt); since < 0 || since >= time.Second {
		// An MCU costs work in every frame of the loop after its overlay
		// changed, so the MCUs changed within one loop are the load.
		loop := time.Duration(float64(len(c.frames)) / c.renderer.backgroundFPS * float64(time.Second))
		nanos := now.UnixNano()
		c.hot, c.hotAt = 0, now
		for _, at := range c.changedAt {
			if at != 0 && nanos-at < int64(loop) && nanos >= at {
				c.hot++
			}
		}
	}
	return c.hot*2 <= len(c.version)
}

// Encode returns the JPEG of the loop frame for now under the current
// overlay. The slice is valid until the next call.
func (c *FrameCache) Encode(now time.Time) ([]byte, error) { return c.EncodeClip(now, nil) }

// EncodeClip is Encode with a clip picture laid over the loop frame (nil for
// none). The MCUs the picture changes are produced anew and never reused: the
// cache either keeps what it had for the loop frame, or takes the new frame but
// forgets those MCUs, whichever leaves less to do when the frame comes round.
func (c *FrameCache) EncodeClip(now time.Time, clip *ClipPicture) ([]byte, error) {
	if c.overlay == nil {
		return nil, errors.New("frame cache has no overlay")
	}
	r := c.renderer
	frameNumber := r.backgroundIndex(now)
	frame := &c.frames[frameNumber]
	c.stats.Frames++
	if clip != nil && (clip.bounds != c.scratch.Rect || (clip.frame.Start+clip.frame.Frame)%len(c.frames) != frameNumber) {
		return nil, fmt.Errorf("clip frame %+v does not belong over loop frame %d", clip.frame, frameNumber)
	}
	keep := c.beginClip(frame, clip)

	count := len(c.version)
	for class := range c.dirty {
		c.dirty[class] = c.dirty[class][:0]
	}
	total := 0
	collect := func(covered bool) {
		for m, version := range c.version {
			if frame.version[m] != version && c.covered[m] == covered {
				class := c.class[m]
				c.atlasSlot[m] = int32(len(c.dirty[class]))
				c.dirty[class] = append(c.dirty[class], int32(m))
				total++
			}
		}
	}
	collect(false)
	for class := range c.dirty {
		c.fromLoop[class] = len(c.dirty[class])
	}
	if clip != nil {
		collect(true)
	}

	if total*4 >= count*3 || (total > 0 && !c.prepareSource(frameNumber, frame)) {
		// Nearly everything is new (or this loop frame cannot be taken
		// apart): produce the frame the plain way and index the result.
		data, err := r.backgroundData(frameNumber)
		if err != nil {
			return nil, err
		}
		if err := r.backgroundDecoder.DecodeInto(data, c.scratch); err != nil {
			return nil, err
		}
		r.DrawClip(c.scratch, clip)
		blendRGBA(c.scratch.Pix, c.overlay.Pix)
		encoded, err := c.encoder.EncodeSized(c.scratch)
		if err != nil {
			return nil, err
		}
		c.out = append(c.out[:0], encoded...)
		c.stats.FullFrames++
		c.stats.MCUs += uint64(count)
		if keep {
			copy(frame.version, c.before)
			return c.out, nil
		}
		clear(frame.version)
		if err := c.splicer.Index(encoded, count, &frame.index); err != nil {
			return nil, err
		}
		copy(frame.version, c.version)
		if clip != nil {
			c.forget(frame, clip)
		}
		return c.out, nil
	}

	for class, list := range c.dirty {
		if len(list) == 0 {
			continue
		}
		if err := c.encodeDirty(frame, clip, class, list); err != nil {
			return nil, err
		}
	}
	c.splicer.Begin(&c.spare, count, len(c.out))
	for m := 0; m < count; {
		end := m + 1
		if frame.version[m] == c.version[m] {
			for end < count && frame.version[end] == c.version[end] {
				end++
			}
			c.splicer.Append(&frame.index, m, end-m)
		} else {
			class := c.class[m]
			for end < count && frame.version[end] != c.version[end] && c.class[end] == class &&
				c.atlasSlot[end] == c.atlasSlot[m]+int32(end-m) {
				end++
			}
			c.splicer.Append(&c.atlasIndex[class], int(c.atlasSlot[m]), end-m)
		}
		m = end
	}
	c.out = c.splicer.Finish(c.header, c.out)
	c.stats.MCUs += uint64(total)
	if keep {
		copy(frame.version, c.before)
		return c.out, nil
	}
	frame.index, c.spare = c.spare, frame.index
	if total > 0 {
		copy(frame.version, c.version)
	}
	if clip != nil {
		c.forget(frame, clip)
	}
	return c.out, nil
}

// prepareSource takes the loop frame's own JPEG apart, once. It reports
// whether single MCUs of it can be decoded.
func (c *FrameCache) prepareSource(frameNumber int, frame *cachedFrame) bool {
	if frame.sourceState != 0 {
		return frame.sourceState > 0
	}
	frame.sourceState = -1
	data, err := c.renderer.backgroundData(frameNumber)
	if err != nil {
		return false
	}
	// Loop frames usually share their tables, and then one splicer serves all.
	splicer := c.frames[0].sourceSplice
	header, err := []byte(nil), jpegcodec.ErrUnsupportedJPEG
	if splicer != nil {
		header, err = splicer.Header(data)
	}
	if err != nil {
		if splicer, err = jpegcodec.NewSplicer(data); err != nil {
			return false
		}
		if header, err = splicer.Header(data); err != nil {
			return false
		}
	}
	if mcuW, mcuH := splicer.MCUSize(); mcuW != c.grid.MCUWidth || mcuH != c.grid.MCUHeight {
		return false // the atlas layout assumes the encoder's MCU size
	}
	if err := splicer.Index(data, len(c.class), &frame.source); err != nil {
		frame.source = jpegcodec.MCUIndex{}
		return false
	}
	frame.sourceSplice, frame.sourceHeader = splicer, append([]byte(nil), header...)
	frame.sourceState = 1
	return true
}

// prepareAtlas sizes a class's atlas images for n MCUs.
func (c *FrameCache) prepareAtlas(class, n int) (atlas, overlay *image.RGBA, perRow int) {
	width, height, perRow := c.grid.Atlas(class, n)
	atlas, overlay = &c.atlas[class], &c.atlasOverlay[class]
	size := width * height * 4
	if cap(atlas.Pix) < size {
		full := c.grid.Cols * c.grid.MCUWidth * c.grid.Rows * c.grid.MCUHeight * 4
		atlas.Pix, overlay.Pix = make([]byte, full), make([]byte, full)
	}
	atlas.Pix, overlay.Pix = atlas.Pix[:size], overlay.Pix[:size]
	atlas.Stride, overlay.Stride = width*4, width*4
	atlas.Rect, overlay.Rect = image.Rect(0, 0, width, height), image.Rect(0, 0, width, height)
	return atlas, overlay, perRow
}

// decodeSource decodes the listed MCUs (all of one class) of a loop frame
// into atlas, in list order.
func (c *FrameCache) decodeSource(frame *cachedFrame, class int, list []int32, atlas *image.RGBA) error {
	cellW, cellH := c.grid.Cell(class)
	cells := atlas.Rect.Dx() / cellW * (atlas.Rect.Dy() / cellH)
	splicer := frame.sourceSplice
	splicer.Begin(&c.sourceBits, cells, len(c.sourceJPEG))
	for i := 0; i < len(list); {
		end := i + 1
		for end < len(list) && list[end] == list[end-1]+1 {
			end++
		}
		splicer.Append(&frame.source, int(list[i]), end-i)
		i = end
	}
	for i := len(list); i < cells; i++ { // a JPEG has no empty cells
		splicer.Append(&frame.source, int(list[len(list)-1]), 1)
	}
	if err := jpegcodec.SetHeaderSize(frame.sourceHeader, atlas.Rect.Dx(), atlas.Rect.Dy()); err != nil {
		return err
	}
	c.sourceJPEG = splicer.Finish(frame.sourceHeader, c.sourceJPEG)
	return c.decoder.DecodeSized(c.sourceJPEG, atlas)
}

// beginClip marks the MCUs a clip picture changes as not cached, so that they
// are produced. It reports whether the loop frame's cached data is to be kept
// as it is, with the versions in c.before, instead of being replaced: that
// loses the MCUs outside the clip that are about to be produced, while
// replacing it loses the MCUs under the clip that are current.
func (c *FrameCache) beginClip(frame *cachedFrame, clip *ClipPicture) bool {
	clear(c.covered)
	if clip == nil {
		return false
	}
	for i := range clip.tiles {
		rect := clip.tiles[i].rect
		touched := c.clipMCUs(&clip.tiles[i])
		m := touched.Min.Y*c.grid.Cols + touched.Min.X
		c.covered[m] = touched.Dx()*touched.Dy() == 1 && rect.Size() == image.Pt(c.grid.Cell(int(c.class[m])))
	}
	c.before = append(c.before[:0], frame.version...)
	covered := c.forget(frame, clip)
	current, stale := 0, 0
	for m, version := range c.version {
		if c.before[m] == version && frame.version[m] != version {
			current++
		}
		if frame.version[m] != version {
			stale++
		}
	}
	return current > stale-covered
}

// clipMCUs is the block of MCUs a tile touches: one, unless the canvas is
// turned so that its cut edge comes first and shifts the tiles off the grid.
func (c *FrameCache) clipMCUs(tile *placedTile) image.Rectangle {
	return image.Rect(tile.rect.Min.X/c.grid.MCUWidth, tile.rect.Min.Y/c.grid.MCUHeight,
		(tile.rect.Max.X-1)/c.grid.MCUWidth+1, (tile.rect.Max.Y-1)/c.grid.MCUHeight+1)
}

// forget marks the MCUs that a clip picture changes as not cached for a loop
// frame and returns their number. Overlay versions start at 1, so version 0 is
// never current.
func (c *FrameCache) forget(frame *cachedFrame, clip *ClipPicture) int {
	count := 0
	for i := range clip.tiles {
		touched := c.clipMCUs(&clip.tiles[i])
		for row := touched.Min.Y; row < touched.Max.Y; row++ {
			for col := touched.Min.X; col < touched.Max.X; col++ {
				frame.version[row*c.grid.Cols+col] = 0
				count++
			}
		}
	}
	return count
}

// drawClip lays a clip picture over the MCUs of one class in their atlas, which
// holds the loop frame's pixels. All MCUs the picture touches are in an atlas,
// because forget marked them.
func (c *FrameCache) drawClip(atlas *image.RGBA, perRow, class int, clip *ClipPicture) {
	if clip == nil {
		return
	}
	cellW, cellH := c.grid.Cell(class)
	for i := range clip.tiles {
		tile := &clip.tiles[i]
		touched := c.clipMCUs(tile)
		for row := touched.Min.Y; row < touched.Max.Y; row++ {
			for col := touched.Min.X; col < touched.Max.X; col++ {
				m := row*c.grid.Cols + col
				if int(c.class[m]) != class {
					continue
				}
				origin := image.Pt(col*c.grid.MCUWidth, row*c.grid.MCUHeight)
				place := int(c.atlasSlot[m])
				slot := image.Pt(place%perRow*cellW, place/perRow*cellH)
				part := image.Rectangle{Min: origin, Max: origin.Add(image.Pt(cellW, cellH))}.Intersect(tile.rect)
				tile.copyTo(atlas, part, slot.Sub(origin))
			}
		}
	}
}

// encodeDirty decodes, composites and encodes the listed MCUs of one class
// as an atlas and indexes the result.
func (c *FrameCache) encodeDirty(frame *cachedFrame, clip *ClipPicture, class int, list []int32) error {
	atlas, over, perRow := c.prepareAtlas(class, len(list))
	cellW, cellH := c.grid.Cell(class)
	if count := c.fromLoop[class]; count > 0 {
		top := *atlas // the rows that hold loop pixels
		top.Rect.Max.Y = (count + perRow - 1) / perRow * cellH
		top.Pix = top.Pix[:top.Rect.Max.Y*top.Stride]
		if err := c.decodeSource(frame, class, list[:count], &top); err != nil {
			return err
		}
	}
	rowBytes := c.grid.MCUWidth * 4
	for place, m := range list {
		to := (place/perRow*cellH)*over.Stride + (place%perRow)*cellW*4
		origin := (int(m)/c.grid.Cols*c.grid.MCUHeight)*c.overlay.Stride + (int(m)%c.grid.Cols)*rowBytes
		for y := 0; y < cellH; y++ {
			copy(over.Pix[to+y*over.Stride:][:cellW*4], c.overlay.Pix[origin+y*c.overlay.Stride:])
		}
	}
	c.drawClip(atlas, perRow, class, clip)
	// Cells past the last MCU blend stale overlay pixels; their bits are not used.
	blendRGBA(atlas.Pix, over.Pix)
	encoded, err := c.encoder.EncodeSized(atlas)
	if err != nil {
		return err
	}
	return c.splicer.Index(encoded, len(list), &c.atlasIndex[class])
}
