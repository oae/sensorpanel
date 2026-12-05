package nativerender

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func TestMetricBarDisplaysLoad(t *testing.T) {
	r := &Renderer{text: color.RGBA{255, 255, 255, 255}, muted: color.RGBA{128, 128, 128, 255}}
	a := image.NewRGBA(image.Rect(0, 0, 220, 100))
	b := image.NewRGBA(a.Bounds())
	accent := color.RGBA{0, 128, 255, 255}
	r.metricBar(a, 10, 10, "LOAD", 50, "50%", accent)
	r.metricBar(b, 10, 10, "LOAD", 0, "0%", accent)
	if bytes.Equal(a.Pix, b.Pix) {
		t.Fatal("metric bar did not reflect changed load")
	}
}
