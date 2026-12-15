package jpegcodec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"math/bits"
)

// This file reassembles baseline JPEG streams MCU by MCU without touching
// their DCT coefficients.
//
// A baseline encoder with fixed Huffman tables turns every MCU (minimum coded
// unit: 16x16 pixels with 4:2:0 subsampling) into a bit string that depends
// only on that MCU's pixels and on the DC values of the MCU before it. A
// frame that differs from an earlier one in a few MCUs can therefore be built
// from the earlier frame's bits and the bits of the changed MCUs alone, which
// the encoder produces from a small image holding just those MCUs. Only the
// DC differences at the seams are coded again. The result is, byte for byte,
// what the encoder writes for the whole frame.

// ErrUnsupportedJPEG is returned for streams the splicer cannot take apart:
// anything but a baseline, single-scan, Huffman-coded JPEG without restart
// markers and with at most three components.
var ErrUnsupportedJPEG = errors.New("unsupported JPEG stream")

const spliceSlack = 16 // readable and writable bytes kept after the bits

// MCURecord locates one MCU in an unstuffed entropy-coded segment.
type MCURecord struct {
	Off   uint32    // bit offset of the MCU
	Start [3]uint16 // bit offset, from Off, of each component's first block
	DCLen [3]uint8  // bits of that block's DC difference (code and value)
	First [3]int16  // DC value of each component's first block
	Last  [3]int16  // DC value of each component's last block
}

// MCUIndex is an entropy-coded segment with byte stuffing removed and the
// position of every MCU in it. Records holds one more entry than there are
// MCUs; the last one's Off is the end of the data.
type MCUIndex struct {
	Bits    []byte
	Records []MCURecord
}

// MCUs returns the number of MCUs in the index.
func (x *MCUIndex) MCUs() int {
	if len(x.Records) == 0 {
		return 0
	}
	return len(x.Records) - 1
}

type huffDecoder struct {
	fast    [512]uint16 // (length << 8 | symbol) for codes of up to 9 bits
	maxCode [18]int32   // largest code of each length, -1 when there is none
	valPtr  [17]int32
	minCode [17]int32
	values  []byte
	code    [256]uint16 // encoder side: code and size per symbol
	size    [256]uint8
}

func newHuffDecoder(counts []byte, values []byte) (*huffDecoder, error) {
	h := &huffDecoder{values: append([]byte(nil), values...)}
	code, index := 0, 0
	for length := 1; length <= 16; length++ {
		n := int(counts[length-1])
		h.valPtr[length] = int32(index)
		h.minCode[length] = int32(code)
		if n == 0 {
			h.maxCode[length] = -1
		} else {
			h.maxCode[length] = int32(code + n - 1)
		}
		for i := 0; i < n; i++ {
			if index >= len(values) || code >= 1<<length {
				return nil, ErrUnsupportedJPEG
			}
			symbol := values[index]
			h.code[symbol], h.size[symbol] = uint16(code), uint8(length)
			if length <= 9 {
				first := code << (9 - length)
				for fill := 0; fill < 1<<(9-length); fill++ {
					h.fast[first+fill] = uint16(length)<<8 | uint16(symbol)
				}
			}
			code++
			index++
		}
		code <<= 1
	}
	h.maxCode[17] = 1 << 30
	return h, nil
}

// decode returns the symbol and code length at the top of window.
func (h *huffDecoder) decode(window uint64) (symbol uint8, length uint, ok bool) {
	if entry := h.fast[window>>55]; entry != 0 {
		return uint8(entry), uint(entry >> 8), true
	}
	for length = 10; length <= 16; length++ {
		code := int32(window >> (64 - length))
		if h.maxCode[length] >= 0 && code <= h.maxCode[length] {
			return h.values[h.valPtr[length]+code-h.minCode[length]], length, true
		}
	}
	return 0, 0, false
}

type spliceComponent struct {
	blocks int // blocks of this component in an MCU
	dc, ac *huffDecoder
}

// Splicer takes apart and reassembles the streams of one encoder
// configuration. It is not safe for concurrent use.
type Splicer struct {
	components []spliceComponent
	tables     []byte // the header's table segments, to recognise foreign streams
	mcuWidth   int
	mcuHeight  int

	// Assembly state.
	dst  *MCUIndex
	pos  uint64
	pred [3]int16
}

// MCUSize returns the MCU dimensions in pixels.
func (s *Splicer) MCUSize() (width, height int) { return s.mcuWidth, s.mcuHeight }

type jpegLayout struct {
	width, height int
	size          int // offset of the frame header's height and width
	entropy       int // offset of the entropy-coded data
	tables        []byte
	components    []spliceComponent
	mcuWidth      int
	mcuHeight     int
}

// parseLayout reads the headers of a JPEG. With tables false it only locates
// the entropy-coded data and collects the table segments.
func parseLayout(data []byte, tables bool) (*jpegLayout, error) {
	if len(data) < 4 || data[0] != 0xff || data[1] != 0xd8 {
		return nil, ErrUnsupportedJPEG
	}
	layout := &jpegLayout{}
	type frameComponent struct{ id, h, v byte }
	var frame []frameComponent
	var dcTables, acTables [4]*huffDecoder
	offset := 2
	for {
		if offset+4 > len(data) || data[offset] != 0xff {
			return nil, ErrUnsupportedJPEG
		}
		marker := data[offset+1]
		length := int(binary.BigEndian.Uint16(data[offset+2:]))
		if length < 2 || offset+2+length > len(data) {
			return nil, ErrUnsupportedJPEG
		}
		segment := data[offset+4 : offset+2+length]
		switch {
		case marker == 0xc0: // baseline frame
			if len(segment) < 6 || segment[0] != 8 {
				return nil, ErrUnsupportedJPEG
			}
			layout.size = offset + 5
			layout.height = int(binary.BigEndian.Uint16(segment[1:]))
			layout.width = int(binary.BigEndian.Uint16(segment[3:]))
			count := int(segment[5])
			if count < 1 || count > 3 || len(segment) < 6+3*count {
				return nil, ErrUnsupportedJPEG
			}
			for i := 0; i < count; i++ {
				sampling := segment[7+3*i]
				frame = append(frame, frameComponent{segment[6+3*i], sampling >> 4, sampling & 15})
			}
		case marker >= 0xc1 && marker <= 0xcf && marker != 0xc4 && marker != 0xc8:
			return nil, ErrUnsupportedJPEG // progressive, lossless, arithmetic
		case marker == 0xdd: // restart interval
			if len(segment) < 2 || binary.BigEndian.Uint16(segment) != 0 {
				return nil, ErrUnsupportedJPEG
			}
		case marker == 0xc4:
			layout.tables = append(layout.tables, data[offset:offset+2+length]...)
			for tables && len(segment) > 0 {
				if len(segment) < 17 {
					return nil, ErrUnsupportedJPEG
				}
				class, id := segment[0]>>4, segment[0]&15
				total := 0
				for _, n := range segment[1:17] {
					total += int(n)
				}
				if class > 1 || id > 3 || len(segment) < 17+total {
					return nil, ErrUnsupportedJPEG
				}
				table, err := newHuffDecoder(segment[1:17], segment[17:17+total])
				if err != nil {
					return nil, err
				}
				if class == 0 {
					dcTables[id] = table
				} else {
					acTables[id] = table
				}
				segment = segment[17+total:]
			}
		case marker == 0xdb:
			layout.tables = append(layout.tables, data[offset:offset+2+length]...)
		case marker == 0xda:
			layout.entropy = offset + 2 + length
			if !tables {
				return layout, nil
			}
			if len(frame) == 0 || len(segment) < 1 || int(segment[0]) != len(frame) ||
				len(segment) != 1+2*len(frame)+3 {
				return nil, ErrUnsupportedJPEG
			}
			tail := segment[1+2*len(frame):]
			if tail[0] != 0 || tail[1] != 63 || tail[2] != 0 {
				return nil, ErrUnsupportedJPEG
			}
			maxH, maxV := byte(1), byte(1)
			for _, component := range frame {
				if component.h < 1 || component.h > 2 || component.v < 1 || component.v > 2 {
					return nil, ErrUnsupportedJPEG
				}
				maxH, maxV = max(maxH, component.h), max(maxV, component.v)
			}
			for i, component := range frame {
				if segment[1+2*i] != component.id {
					return nil, ErrUnsupportedJPEG
				}
				selector := segment[2+2*i]
				dc, ac := dcTables[(selector>>4)&3], acTables[selector&3]
				if selector>>4 > 3 || selector&15 > 3 || dc == nil || ac == nil {
					return nil, ErrUnsupportedJPEG
				}
				blocks := int(component.h) * int(component.v)
				if len(frame) == 1 {
					blocks = 1 // a single-component scan is not interleaved
				}
				layout.components = append(layout.components, spliceComponent{blocks: blocks, dc: dc, ac: ac})
			}
			layout.mcuWidth, layout.mcuHeight = 8*int(maxH), 8*int(maxV)
			if len(frame) == 1 {
				layout.mcuWidth, layout.mcuHeight = 8, 8
			}
			return layout, nil
		}
		offset += 2 + length
	}
}

// NewSplicer prepares a splicer from any JPEG written by the encoder whose
// streams it will handle.
func NewSplicer(reference []byte) (*Splicer, error) {
	layout, err := parseLayout(reference, true)
	if err != nil {
		return nil, err
	}
	return &Splicer{
		components: layout.components,
		tables:     layout.tables,
		mcuWidth:   layout.mcuWidth,
		mcuHeight:  layout.mcuHeight,
	}, nil
}

// Header returns the bytes of a JPEG before its entropy-coded data.
func (s *Splicer) Header(data []byte) ([]byte, error) {
	layout, err := parseLayout(data, false)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(layout.tables, s.tables) {
		return nil, fmt.Errorf("%w: tables differ from the reference", ErrUnsupportedJPEG)
	}
	return data[:layout.entropy], nil
}

// SetHeaderSize rewrites the image size in a header returned by Header, so
// that it can head a stream of another number of MCUs.
func SetHeaderSize(header []byte, width, height int) error {
	layout, err := parseLayout(header, false)
	if err != nil {
		return err
	}
	if layout.size == 0 || width < 1 || height < 1 || width > 0xffff || height > 0xffff {
		return ErrUnsupportedJPEG
	}
	binary.BigEndian.PutUint16(header[layout.size:], uint16(height))
	binary.BigEndian.PutUint16(header[layout.size+2:], uint16(width))
	return nil
}

// Index removes the byte stuffing of a JPEG's entropy-coded data and records
// where each of its first count MCUs lies. into is reused.
func (s *Splicer) Index(data []byte, count int, into *MCUIndex) error {
	header, err := s.Header(data)
	if err != nil {
		return err
	}
	source := data[len(header):]
	if len(source) < 2 || source[len(source)-2] != 0xff || source[len(source)-1] != 0xd9 {
		return fmt.Errorf("%w: no end marker", ErrUnsupportedJPEG)
	}
	source = source[:len(source)-2]
	out := into.Bits[:0]
	if cap(out) < len(source)+spliceSlack {
		out = make([]byte, 0, len(source)+len(source)/8+spliceSlack)
	}
	for {
		i := bytes.IndexByte(source, 0xff)
		if i < 0 {
			out = append(out, source...)
			break
		}
		if i+1 >= len(source) || source[i+1] != 0 {
			return fmt.Errorf("%w: marker in the entropy-coded data", ErrUnsupportedJPEG)
		}
		out = append(out, source[:i+1]...)
		source = source[i+2:]
	}
	size := uint64(len(out)) * 8
	out = append(out, make([]byte, spliceSlack)...)
	into.Bits = out

	if cap(into.Records) < count+1 {
		into.Records = make([]MCURecord, count+1)
	}
	records := into.Records[:count+1]
	into.Records = records
	var pred [3]int16
	pos := uint64(0)
	for m := 0; m < count; m++ {
		record := &records[m]
		start := pos
		record.Off = uint32(start)
		for c := range s.components {
			component := &s.components[c]
			for block := 0; block < component.blocks; block++ {
				if pos >= size {
					return fmt.Errorf("%w: data ends in MCU %d", ErrUnsupportedJPEG, m)
				}
				window := binary.BigEndian.Uint64(out[pos>>3:]) << (pos & 7)
				category, length, ok := component.dc.decode(window)
				if !ok || category > 11 {
					return fmt.Errorf("%w: bad DC code in MCU %d", ErrUnsupportedJPEG, m)
				}
				diff := int32(0)
				if category > 0 {
					value := int32((window << length) >> (64 - uint(category)))
					if value < 1<<(category-1) {
						value -= 1<<category - 1
					}
					diff = value
				}
				value := int16(int32(pred[c]) + diff)
				pred[c] = value
				if block == 0 {
					record.Start[c] = uint16(pos - start)
					record.DCLen[c] = uint8(length + uint(category))
					record.First[c] = value
				}
				pos += uint64(length) + uint64(category)
				for k := 1; k < 64; {
					window = binary.BigEndian.Uint64(out[pos>>3:]) << (pos & 7)
					symbol, length, ok := component.ac.decode(window)
					if !ok {
						return fmt.Errorf("%w: bad AC code in MCU %d", ErrUnsupportedJPEG, m)
					}
					extra := uint64(symbol & 15)
					pos += uint64(length) + extra
					if pos > size {
						return fmt.Errorf("%w: data ends in MCU %d", ErrUnsupportedJPEG, m)
					}
					if extra == 0 {
						if symbol != 0xf0 {
							break // end of block
						}
						k += 16
						continue
					}
					k += int(symbol>>4) + 1
				}
			}
			record.Last[c] = pred[c]
		}
		if pos-start > 0xffff {
			return fmt.Errorf("%w: oversized MCU", ErrUnsupportedJPEG)
		}
	}
	records[count] = MCURecord{Off: uint32(pos)}
	return nil
}

// Begin starts assembling a stream into dst, which is reused.
func (s *Splicer) Begin(dst *MCUIndex, mcus int, sizeHint int) {
	if cap(dst.Bits) < sizeHint+spliceSlack {
		dst.Bits = make([]byte, sizeHint+sizeHint/4+spliceSlack)
	}
	dst.Bits = dst.Bits[:cap(dst.Bits)]
	dst.Bits[0] = 0
	if cap(dst.Records) < mcus+1 {
		dst.Records = make([]MCURecord, 0, mcus+1)
	}
	dst.Records = dst.Records[:0]
	s.dst, s.pos, s.pred = dst, 0, [3]int16{}
}

func (s *Splicer) grow(bits uint64) {
	need := int((s.pos+bits)>>3) + spliceSlack
	if need <= len(s.dst.Bits) {
		return
	}
	grown := make([]byte, need+need/4)
	copy(grown, s.dst.Bits[:(s.pos>>3)+1])
	s.dst.Bits = grown
}

// put appends the low n bits of value (n <= 56). The caller has grown dst.
func (s *Splicer) put(value uint64, n uint) {
	buffer := s.dst.Bits[s.pos>>3:]
	shift := uint(s.pos & 7)
	binary.BigEndian.PutUint64(buffer, uint64(buffer[0])<<56|value<<(64-shift-n))
	s.pos += uint64(n)
}

// copyBits appends n bits of source starting at bit offset from.
func (s *Splicer) copyBits(source []byte, from, n uint64) {
	if n == 0 {
		return
	}
	s.grow(n)
	if n >= 128 {
		// Bring the destination to a byte boundary, then move whole words:
		// each is the end of one source word and the start of the next.
		if head := uint(8-s.pos&7) & 7; head > 0 {
			s.put(binary.BigEndian.Uint64(source[from>>3:])<<(from&7)>>(64-head), head)
			from += uint64(head)
			n -= uint64(head)
		}
		out := s.dst.Bits[s.pos>>3:]
		in := source[from>>3:]
		words := int(n >> 6)
		if shift := uint(from & 7); shift == 0 {
			copy(out, in[:words*8])
		} else {
			in, out = in[:words*8+8], out[:words*8]
			carry := binary.BigEndian.Uint64(in)
			for i := 0; i < len(out); i += 8 {
				next := binary.BigEndian.Uint64(in[i+8:])
				binary.BigEndian.PutUint64(out[i:], carry<<shift|next>>(64-shift))
				carry = next
			}
		}
		s.pos += uint64(words) << 6
		s.dst.Bits[s.pos>>3] = 0
		from += uint64(words) << 6
		n &= 63
	}
	for n >= 56 {
		value := binary.BigEndian.Uint64(source[from>>3:]) << (from & 7) >> 8
		s.put(value, 56)
		from += 56
		n -= 56
	}
	if n > 0 {
		value := binary.BigEndian.Uint64(source[from>>3:]) << (from & 7) >> (64 - n)
		s.put(value, uint(n))
	}
}

// Append adds count MCUs of source, starting at its MCU first, to the stream
// being assembled.
func (s *Splicer) Append(source *MCUIndex, first, count int) {
	if count <= 0 {
		return
	}
	records := source.Records[first : first+count+1]
	var before [3]int16
	if first > 0 {
		before = source.Records[first-1].Last
	}
	if before != s.pred {
		// The MCU before this one is not the one the source was coded
		// after: code its DC differences against the new neighbour.
		record := records[0]
		length := uint64(records[1].Off - record.Off)
		s.grow(length + 3*32)
		out := MCURecord{Off: uint32(s.pos), First: record.First, Last: record.Last}
		start := uint64(record.Off)
		cursor := uint64(0)
		for c := range s.components {
			at := uint64(record.Start[c])
			s.copyBits(source.Bits, start+cursor, at-cursor)
			out.Start[c] = uint16(s.pos - uint64(out.Off))
			diff := int32(record.First[c]) - int32(s.pred[c])
			magnitude := diff
			if magnitude < 0 {
				magnitude = -magnitude
				diff--
			}
			category := uint(bits.Len32(uint32(magnitude)))
			table := s.components[c].dc
			s.put(uint64(table.code[category]), uint(table.size[category]))
			if category > 0 {
				s.put(uint64(diff)&(1<<category-1), category)
			}
			out.DCLen[c] = table.size[category] + uint8(category)
			cursor = at + uint64(record.DCLen[c])
		}
		s.copyBits(source.Bits, start+cursor, length-cursor)
		s.dst.Records = append(s.dst.Records, out)
		s.pred = record.Last
		records = records[1:]
		count--
		if count == 0 {
			return
		}
	}
	shift := uint32(s.pos) - records[0].Off
	s.copyBits(source.Bits, uint64(records[0].Off), uint64(records[count].Off-records[0].Off))
	at := len(s.dst.Records)
	s.dst.Records = append(s.dst.Records, records[:count]...)
	if shift != 0 {
		added := s.dst.Records[at:]
		for i := range added {
			added[i].Off += shift
		}
	}
	s.pred = records[count-1].Last
}

// Finish completes the assembled stream and writes the JPEG made of header,
// the stream and the end marker to out, which is reused.
func (s *Splicer) Finish(header []byte, out []byte) []byte {
	dst := s.dst
	dst.Records = append(dst.Records, MCURecord{Off: uint32(s.pos)})
	if pad := uint(8-s.pos&7) & 7; pad > 0 {
		s.grow(8)
		s.put(1<<pad-1, pad)
	}
	data := dst.Bits[:s.pos>>3]
	s.grow(0)
	dst.Bits = dst.Bits[:(s.pos>>3)+spliceSlack]
	out = append(out[:0], header...)
	for {
		i := bytes.IndexByte(data, 0xff)
		if i < 0 {
			out = append(out, data...)
			break
		}
		out = append(out, data[:i+1]...)
		out = append(out, 0)
		data = data[i+1:]
	}
	s.dst = nil
	return append(out, 0xff, 0xd9)
}

// MCUGrid is the MCU layout of an image. An MCU cut by the right or bottom
// edge of the image is completed by the encoder in ways that depend on how
// much of it lies inside, so MCUs are encoded apart only together with MCUs
// cut the same way: Class tells the four kinds apart, and an atlas of one
// class keeps the cut edge on its own edge.
type MCUGrid struct {
	Width, Height       int // image size in pixels
	MCUWidth, MCUHeight int
	Cols, Rows          int
}

// MCU classes: whole MCUs, and those cut by the right edge, the bottom edge
// or both.
const (
	MCUWhole = iota
	MCUCutRight
	MCUCutBottom
	MCUCutBoth
	MCUClasses
)

// NewMCUGrid returns the layout of a width x height image.
func NewMCUGrid(width, height, mcuWidth, mcuHeight int) MCUGrid {
	return MCUGrid{
		Width: width, Height: height, MCUWidth: mcuWidth, MCUHeight: mcuHeight,
		Cols: (width + mcuWidth - 1) / mcuWidth, Rows: (height + mcuHeight - 1) / mcuHeight,
	}
}

// Count returns the number of MCUs.
func (g MCUGrid) Count() int { return g.Cols * g.Rows }

// Class returns the class of MCU m (numbered row by row).
func (g MCUGrid) Class(m int) int {
	class := MCUWhole
	if m%g.Cols == g.Cols-1 && g.Width%g.MCUWidth != 0 {
		class |= MCUCutRight
	}
	if m/g.Cols == g.Rows-1 && g.Height%g.MCUHeight != 0 {
		class |= MCUCutBottom
	}
	return class
}

// Cell returns the size in pixels of the part of a class's MCUs that lies
// inside the image.
func (g MCUGrid) Cell(class int) (width, height int) {
	width, height = g.MCUWidth, g.MCUHeight
	if class&MCUCutRight != 0 {
		width = g.Width % g.MCUWidth
	}
	if class&MCUCutBottom != 0 {
		height = g.Height % g.MCUHeight
	}
	return width, height
}

// Atlas returns the layout of an image holding n MCUs of one class: its size
// in pixels and the number of MCUs per row. MCU i sits at column i%perRow,
// row i/perRow, in cells of the class's Cell size. The atlas is never larger
// than the image rounded up to whole MCUs.
func (g MCUGrid) Atlas(class, n int) (width, height, perRow int) {
	cellW, cellH := g.Cell(class)
	switch class {
	case MCUWhole:
		rows := (n + g.Cols - 1) / g.Cols
		perRow = (n + rows - 1) / rows
		return perRow * cellW, rows * cellH, perRow
	case MCUCutBottom:
		return n * cellW, cellH, n
	case MCUCutRight:
		return cellW, n * cellH, 1
	}
	return cellW, cellH, 1
}

// NewVerifiedSplicer returns a splicer for width x height images written by
// encoder, together with the header of such an image. It first proves on a
// test image that the encoder's stream can be rebuilt from MCUs encoded apart
// and out of order; for an encoder where that does not hold it returns
// ErrUnsupportedJPEG.
func NewVerifiedSplicer(encoder SizedEncoder, width, height int) (*Splicer, []byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	seed := uint32(0x9e3779b9)
	next := func() uint32 {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		return seed
	}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			offset := y*img.Stride + x*4
			switch (x/40 + y/24) % 3 {
			case 0: // noise: long codes and large DC steps
				value := next()
				img.Pix[offset], img.Pix[offset+1], img.Pix[offset+2] = uint8(value), uint8(value>>8), uint8(value>>16)
			case 1: // gradients
				img.Pix[offset], img.Pix[offset+1], img.Pix[offset+2] = uint8(x*3), uint8(y*5), uint8(x+y)
			default: // flat with sparse detail
				img.Pix[offset], img.Pix[offset+1], img.Pix[offset+2] = 20, 30, uint8(80+next()%3)
			}
			img.Pix[offset+3] = 255
		}
	}
	encoded, err := encoder.EncodeSized(img)
	if err != nil {
		return nil, nil, err
	}
	direct := append([]byte(nil), encoded...)
	splicer, err := NewSplicer(direct)
	if err != nil {
		return nil, nil, err
	}
	header, err := splicer.Header(direct)
	if err != nil {
		return nil, nil, err
	}
	grid := NewMCUGrid(width, height, splicer.mcuWidth, splicer.mcuHeight)
	// Encode the MCUs of each class in reverse order and splice them back.
	var members [MCUClasses][]int
	for m := grid.Count() - 1; m >= 0; m-- {
		class := grid.Class(m)
		members[class] = append(members[class], m)
	}
	var indexes [MCUClasses]MCUIndex
	slotOf := make([]int, grid.Count())
	for class, list := range members {
		if len(list) == 0 {
			continue
		}
		atlasW, atlasH, perRow := grid.Atlas(class, len(list))
		cellW, cellH := grid.Cell(class)
		atlas := image.NewRGBA(image.Rect(0, 0, atlasW, atlasH))
		for slot, m := range list {
			slotOf[m] = slot
			from := img.Pix[(m/grid.Cols*grid.MCUHeight)*img.Stride+(m%grid.Cols*grid.MCUWidth)*4:]
			to := atlas.Pix[(slot/perRow*cellH)*atlas.Stride+(slot%perRow*cellW)*4:]
			for y := 0; y < cellH; y++ {
				copy(to[y*atlas.Stride:][:cellW*4], from[y*img.Stride:])
			}
		}
		if encoded, err = encoder.EncodeSized(atlas); err != nil {
			return nil, nil, err
		}
		if err := splicer.Index(encoded, len(list), &indexes[class]); err != nil {
			return nil, nil, err
		}
	}
	var assembled MCUIndex
	splicer.Begin(&assembled, grid.Count(), len(direct))
	for m := 0; m < grid.Count(); m++ {
		splicer.Append(&indexes[grid.Class(m)], slotOf[m], 1)
	}
	if !bytes.Equal(splicer.Finish(header, nil), direct) {
		return nil, nil, fmt.Errorf("%w: MCUs encoded apart do not rebuild the %dx%d stream", ErrUnsupportedJPEG, width, height)
	}
	return splicer, header, nil
}
