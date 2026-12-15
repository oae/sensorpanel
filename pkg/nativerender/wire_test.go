package nativerender

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWireBackgroundCacheAndRender(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	themeDir := t.TempDir()
	backgroundDir := filepath.Join(themeDir, "background")
	if err := os.MkdirAll(backgroundDir, 0o755); err != nil {
		t.Fatal(err)
	}
	src := image.NewRGBA(image.Rect(0, 0, 32, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 32; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 13), B: 60, A: 255})
		}
	}
	file, err := os.Create(filepath.Join(backgroundDir, "frame_0001.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(file, src, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	render := New(&Theme{
		Layout:     "unsupported",
		Background: "#000000",
		BackgroundSequence: &BackgroundSequence{
			Path: "background", Pattern: "frame_%04d.jpg", Frames: 1,
			FPS: 1, Opacity: 1,
		},
		Performance: &Performance{},
	}, 32, 16)
	defer render.Close()
	if err := render.ConfigureWire(16, 32, 90); err != nil {
		t.Fatal(err)
	}
	if err := render.LoadBackgroundSequence(themeDir); err != nil {
		t.Fatal(err)
	}
	if render.OutputWidth() != 16 || render.OutputHeight() != 32 || !render.WireOutput() {
		t.Fatalf("wire output = %dx%d enabled=%v", render.OutputWidth(), render.OutputHeight(), render.WireOutput())
	}
	dst := image.NewRGBA(image.Rect(0, 0, 16, 32))
	render.RenderBackgroundInto(dst, time.Now())
	if dst.RGBAAt(8, 16).A != 255 {
		t.Fatal("wire background was not rendered")
	}
}

// rotateRGBAReference is the plain per-pixel rotation rotateRGBAInto has to
// match.
func rotateRGBAReference(dst, src *image.RGBA, degrees int) {
	width, height := src.Bounds().Dx(), src.Bounds().Dy()
	for dy := 0; dy < dst.Bounds().Dy(); dy++ {
		for dx := 0; dx < dst.Bounds().Dx(); dx++ {
			sx, sy := dx, dy
			switch degrees {
			case 90:
				sx, sy = dy, height-1-dx
			case 180:
				sx, sy = width-1-dx, height-1-dy
			case 270:
				sx, sy = width-1-dy, dx
			}
			dst.SetRGBA(dx, dy, src.RGBAAt(sx, sy))
		}
	}
}

func TestRotateRGBAIntoMatchesReference(t *testing.T) {
	for _, size := range [][2]int{{462, 1920}, {1920, 462}, {1, 1}, {65, 3}, {7, 200}} {
		src := image.NewRGBA(image.Rect(0, 0, size[0], size[1]))
		for i := range src.Pix {
			src.Pix[i] = uint8(i*31 + i/7)
		}
		for _, degrees := range []int{0, 90, 180, 270} {
			w, h := size[0], size[1]
			if degrees == 90 || degrees == 270 {
				w, h = h, w
			}
			got, want := image.NewRGBA(image.Rect(0, 0, w, h)), image.NewRGBA(image.Rect(0, 0, w, h))
			rotateRGBAInto(got, src, degrees)
			rotateRGBAReference(want, src, degrees)
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("%dx%d rotated by %d differs from the reference", size[0], size[1], degrees)
			}
		}
	}
}

func BenchmarkRotateWire(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 462, 1920))
	dst := image.NewRGBA(image.Rect(0, 0, 1920, 462))
	for i := 0; i < b.N; i++ {
		rotateRGBAInto(dst, src, 90)
	}
}
