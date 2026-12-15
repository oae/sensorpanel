package jpegcodec

import (
	"bytes"
	"image"
	"math/rand"
	"testing"
)

// spliceTestImage mixes noise, gradients and flat areas so that the streams
// hold long and short codes, zero runs and large DC steps.
func spliceTestImage(rng *rand.Rand, width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			offset := img.PixOffset(x, y)
			switch (x/48 + y/32) % 4 {
			case 0:
				img.Pix[offset], img.Pix[offset+1], img.Pix[offset+2] = uint8(rng.Intn(256)), uint8(rng.Intn(256)), uint8(rng.Intn(256))
			case 1:
				img.Pix[offset], img.Pix[offset+1], img.Pix[offset+2] = uint8(x*3), uint8(y*5), uint8(x+y)
			case 2:
				img.Pix[offset], img.Pix[offset+1], img.Pix[offset+2] = 20, 30, 80
			default:
				value := uint8(0)
				if (x/3+y/2)%2 == 0 {
					value = 255
				}
				img.Pix[offset], img.Pix[offset+1], img.Pix[offset+2] = value, 255-value, uint8(rng.Intn(40))
			}
			img.Pix[offset+3] = 255
		}
	}
	return img
}

func testSplice(t *testing.T, backend string, width, height int) {
	rng := rand.New(rand.NewSource(int64(width*1000 + height)))
	padW, padH := (width+15)/16*16, (height+15)/16*16
	encoder, err := NewEncoder(Config{Width: padW, Height: padH, Quality: 80, Backend: backend})
	if err != nil {
		t.Fatal(err)
	}
	defer encoder.Close()
	sized := encoder.(SizedEncoder)
	encode := func(img *image.RGBA) []byte {
		t.Helper()
		data, err := sized.EncodeSized(img)
		if err != nil {
			t.Fatal(err)
		}
		return append([]byte(nil), data...)
	}
	current := spliceTestImage(rng, width, height)
	direct := encode(current)
	splicer, header, err := NewVerifiedSplicer(sized, width, height)
	if err != nil {
		t.Fatalf("%s %dx%d: %v", backend, width, height, err)
	}
	mcuW, mcuH := splicer.MCUSize()
	grid := NewMCUGrid(width, height, mcuW, mcuH)
	count := grid.Count()

	cache := &MCUIndex{}
	if err := splicer.Index(direct, count, cache); err != nil {
		t.Fatal(err)
	}
	spare := &MCUIndex{}
	var atlases [MCUClasses]MCUIndex
	var out []byte

	// Rounds of partial changes, each built on the previous spliced stream.
	for round := 0; round < 30; round++ {
		changed := make([]bool, count)
		slotOf := make([]int, count)
		var dirty [MCUClasses][]int
		share := []float64{0.02, 0.1, 0.5, 0.95, 1}[round%5]
		for m := 0; m < count; m++ {
			if rng.Float64() < share || (round%7 == 3 && m/grid.Cols == grid.Rows-1) {
				changed[m] = true
				class := grid.Class(m)
				slotOf[m] = len(dirty[class])
				dirty[class] = append(dirty[class], m)
				x0, y0 := m%grid.Cols*mcuW, m/grid.Cols*mcuH
				flat := rng.Intn(3) == 0
				for y := y0; y < min(y0+mcuH, height); y++ {
					for x := x0; x < min(x0+mcuW, width); x++ {
						offset := current.PixOffset(x, y)
						if flat {
							current.Pix[offset], current.Pix[offset+1], current.Pix[offset+2] = uint8(round*40), 0, 255
						} else {
							current.Pix[offset], current.Pix[offset+1], current.Pix[offset+2] = uint8(rng.Intn(256)), uint8(rng.Intn(256)), uint8(x*y)
						}
					}
				}
			}
		}
		direct = encode(current)
		for class, list := range dirty {
			if len(list) == 0 {
				continue
			}
			atlasW, atlasH, perRow := grid.Atlas(class, len(list))
			cellW, cellH := grid.Cell(class)
			atlas := image.NewRGBA(image.Rect(0, 0, atlasW, atlasH))
			for slot, m := range list {
				for y := 0; y < cellH; y++ {
					copy(atlas.Pix[atlas.PixOffset(slot%perRow*cellW, slot/perRow*cellH+y):][:cellW*4],
						current.Pix[current.PixOffset(m%grid.Cols*mcuW, m/grid.Cols*mcuH+y):])
				}
			}
			if err := splicer.Index(encode(atlas), len(list), &atlases[class]); err != nil {
				t.Fatal(err)
			}
		}
		splicer.Begin(spare, count, len(direct))
		for m := 0; m < count; {
			end := m + 1
			for end < count && changed[end] == changed[m] && (!changed[m] || grid.Class(end) == grid.Class(m)) {
				end++
			}
			if changed[m] {
				splicer.Append(&atlases[grid.Class(m)], slotOf[m], end-m)
			} else {
				splicer.Append(cache, m, end-m)
			}
			m = end
		}
		out = splicer.Finish(header, out)
		if !bytes.Equal(out, direct) {
			t.Fatalf("%s %dx%d round %d: spliced stream differs from the direct encoding", backend, width, height, round)
		}
		cache, spare = spare, cache
		// The spliced index must describe its stream like a fresh one does.
		fresh := &MCUIndex{}
		if err := splicer.Index(direct, count, fresh); err != nil {
			t.Fatal(err)
		}
		for m := 0; m <= count; m++ {
			if cache.Records[m] != fresh.Records[m] {
				t.Fatalf("%s round %d: record %d = %+v, want %+v", backend, round, m, cache.Records[m], fresh.Records[m])
			}
		}
	}
}

func TestSpliceMatchesDirectEncoding(t *testing.T) {
	backends := []string{"stdlib"}
	if turboAvailable() {
		backends = append(backends, "turbo")
	}
	for _, backend := range backends {
		for _, size := range [][2]int{{208, 96}, {204, 90}, {200, 90}, {1920, 462}, {462, 1920}, {16, 16}, {33, 17}, {31, 7}} {
			testSplice(t, backend, size[0], size[1])
		}
	}
}

func TestSplicerRejectsOtherStreams(t *testing.T) {
	if _, err := NewSplicer([]byte("not a jpeg")); err == nil {
		t.Fatal("accepted garbage")
	}
	encoder, _ := NewEncoder(Config{Width: 64, Height: 64, Quality: 80, Backend: "stdlib"})
	other, _ := NewEncoder(Config{Width: 64, Height: 64, Quality: 30, Backend: "stdlib"})
	img := spliceTestImage(rand.New(rand.NewSource(1)), 64, 64)
	reference, _ := encoder.Encode(img)
	splicer, err := NewSplicer(append([]byte(nil), reference...))
	if err != nil {
		t.Fatal(err)
	}
	foreign, _ := other.Encode(img)
	if err := splicer.Index(foreign, 16, &MCUIndex{}); err == nil {
		t.Fatal("indexed a stream with other quantisation tables")
	}
	truncated := append(append([]byte(nil), reference[:len(reference)/2]...), 0xff, 0xd9)
	if err := splicer.Index(truncated, 16, &MCUIndex{}); err == nil {
		t.Fatal("indexed a truncated stream")
	}
}

func TestSizedDecoders(t *testing.T) {
	backends := []string{"stdlib"}
	if turboAvailable() {
		backends = append(backends, "turbo")
	}
	img := spliceTestImage(rand.New(rand.NewSource(3)), 48, 32)
	encoder, _ := NewEncoder(Config{Width: 48, Height: 32, Quality: 90, Backend: "stdlib"})
	data, err := encoder.Encode(img)
	if err != nil {
		t.Fatal(err)
	}
	for _, backend := range backends {
		decoder, err := NewDecoder(Config{Width: 1920, Height: 462, Backend: backend})
		if err != nil {
			t.Fatal(err)
		}
		sized := decoder.(SizedDecoder)
		got := image.NewRGBA(image.Rect(0, 0, 48, 32))
		if err := sized.DecodeSized(data, got); err != nil {
			t.Fatalf("%s: %v", backend, err)
		}
		if got.Pix[3] != 255 || got.Pix[len(got.Pix)-1] != 255 {
			t.Fatalf("%s: image not filled", backend)
		}
		if err := sized.DecodeSized(data, image.NewRGBA(image.Rect(0, 0, 32, 32))); err == nil {
			t.Fatalf("%s: decoded into an image of another size", backend)
		}
		_ = decoder.Close()
	}
}
