package panel

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestEncodeRGBAJPEGReusesRotationBuffer(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 8, 4))
	src.SetRGBA(0, 0, color.RGBA{255, 0, 0, 255})
	reuse := image.NewRGBA(image.Rect(0, 0, 4, 8))
	encoded, rotated, err := encodeRGBAJPEG(src, 4, 8, 90, 90, "stdlib", reuse)
	if err != nil {
		t.Fatal(err)
	}
	if rotated != reuse {
		t.Fatal("rotation buffer was not reused")
	}
	decoded, err := jpeg.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Bounds().Dx() != 4 || decoded.Bounds().Dy() != 8 {
		t.Fatalf("unexpected JPEG bounds: %v", decoded.Bounds())
	}
	if _, _, err := encodeRGBAJPEG(src, 8, 4, 90, 90, "stdlib", reuse); err == nil {
		t.Fatal("mismatched physical dimensions were accepted")
	}
}

func TestRGB888ToRGBAMatchesUnrotatedConversion(t *testing.T) {
	rgb := []byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 255, 255, 255}
	got := rgb888ToRGBA(rgb, 2, 2)
	want := rgb888ToRotatedRGBA(rgb, 2, 2, 0)
	if !bytes.Equal(got.Pix, want.Pix) {
		t.Fatal("RGB conversion differs from unrotated conversion")
	}
	for i := 3; i < len(got.Pix); i += 4 {
		if got.Pix[i] != 255 {
			t.Fatal("RGB conversion must be opaque")
		}
	}
}
