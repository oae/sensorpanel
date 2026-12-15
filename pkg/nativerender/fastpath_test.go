package nativerender

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"math/rand"
	"testing"
)

// The reference functions below are the straightforward per-pixel versions
// that the optimised drawImageCover and roundedBorder replaced. The optimised
// ones must paint the same pixels.

func referenceImageCover(r *Renderer, dst *image.RGBA, rect image.Rectangle, src *image.RGBA, opacity float64) {
	rect = rect.Intersect(dst.Bounds())
	if rect.Empty() || src.Bounds().Empty() {
		return
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	scale := math.Max(float64(rect.Dx())/float64(sw), float64(rect.Dy())/float64(sh))
	scaledW, scaledH := float64(sw)*scale, float64(sh)*scale
	offsetX, offsetY := (scaledW-float64(rect.Dx()))/2, (scaledH-float64(rect.Dy()))/2
	alpha := clamp(opacity, 0, 1)
	fade := uint32(alpha*255 + 0.5)
	for y := 0; y < rect.Dy(); y++ {
		sy := min(sh-1, max(0, int((float64(y)+offsetY)/scale)))
		for x := 0; x < rect.Dx(); x++ {
			sx := min(sw-1, max(0, int((float64(x)+offsetX)/scale)))
			source := src.RGBAAt(sx, sy)
			if !r.accurateBlend {
				source.A = uint8(float64(source.A) * alpha)
				blendPixel(dst, rect.Min.X+x, rect.Min.Y+y, source)
				continue
			}
			if fade != 255 {
				source = color.RGBA{
					R: uint8((uint32(source.R)*fade + 127) / 255), G: uint8((uint32(source.G)*fade + 127) / 255),
					B: uint8((uint32(source.B)*fade + 127) / 255), A: uint8((uint32(source.A)*fade + 127) / 255),
				}
			}
			switch source.A {
			case 0:
				continue
			case 255:
				dst.SetRGBA(rect.Min.X+x, rect.Min.Y+y, source)
				continue
			}
			target := dst.RGBAAt(rect.Min.X+x, rect.Min.Y+y)
			inverse := 255 - uint32(source.A)
			over := func(top, under uint8) uint8 {
				return uint8(min(255, uint32(top)+(uint32(under)*inverse+127)/255))
			}
			dst.SetRGBA(rect.Min.X+x, rect.Min.Y+y, color.RGBA{
				R: over(source.R, target.R), G: over(source.G, target.G), B: over(source.B, target.B),
				A: uint8(min(255, uint32(source.A)+(uint32(target.A)*inverse+127)/255)),
			})
		}
	}
}

func referenceRoundedBorder(r *Renderer, img *image.RGBA, rect image.Rectangle, radius, width int, stroke color.RGBA) {
	rect = rect.Intersect(img.Bounds())
	if rect.Empty() || width <= 0 {
		return
	}
	radius = min(max(0, radius), min(rect.Dx(), rect.Dy())/2)
	width = min(width, min(rect.Dx(), rect.Dy())/2)
	inner := image.Rect(rect.Min.X+width, rect.Min.Y+width, rect.Max.X-width, rect.Max.Y-width)
	innerRadius := max(0, radius-width)
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			if insideRoundedRect(x, y, rect, radius) && !insideRoundedRect(x, y, inner, innerRadius) {
				r.blend(img, x, y, stroke)
			}
		}
	}
}

func noiseRGBA(rng *rand.Rand, rect image.Rectangle) *image.RGBA {
	img := image.NewRGBA(rect)
	for i := 0; i < len(img.Pix); i += 4 {
		// Premultiplied, with fully opaque and fully transparent pixels.
		alpha := []int{0, 255, rng.Intn(256), rng.Intn(256)}[rng.Intn(4)]
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] =
			uint8(rng.Intn(alpha+1)), uint8(rng.Intn(alpha+1)), uint8(rng.Intn(alpha+1)), uint8(alpha)
	}
	return img
}

func TestOptimisedDrawingMatchesReference(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for _, accurate := range []bool{true, false} {
		r := &Renderer{accurateBlend: accurate}
		for round := 0; round < 400; round++ {
			base := noiseRGBA(rng, image.Rect(0, 0, 90, 70))
			got, want := image.NewRGBA(base.Rect), image.NewRGBA(base.Rect)
			copy(got.Pix, base.Pix)
			copy(want.Pix, base.Pix)
			x, y := rng.Intn(110)-15, rng.Intn(90)-15
			rect := image.Rect(x, y, x+rng.Intn(100), y+rng.Intn(80))
			name := ""
			if round%2 == 0 {
				name = "image"
				srcRect := image.Rect(0, 0, 1+rng.Intn(120), 1+rng.Intn(90))
				if round%8 == 0 {
					srcRect = srcRect.Add(image.Pt(3, 2)) // not at the origin
				}
				src := noiseRGBA(rng, srcRect)
				opacity := []float64{1, 1, 0.5, 0, rng.Float64()}[rng.Intn(5)]
				r.drawImageCover(got, rect, src, opacity)
				referenceImageCover(r, want, rect, src, opacity)
			} else {
				name = "border"
				radius, width := rng.Intn(30), rng.Intn(12)
				stroke := color.RGBA{uint8(rng.Intn(256)), uint8(rng.Intn(256)), uint8(rng.Intn(256)), uint8([]int{255, 128, rng.Intn(256)}[rng.Intn(3)])}
				r.roundedBorder(got, rect, radius, width, stroke)
				referenceRoundedBorder(r, want, rect, radius, width, stroke)
			}
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("%s (accurate %v, round %d, rect %v) differs from the reference", name, accurate, round, rect)
			}
		}
	}
}
