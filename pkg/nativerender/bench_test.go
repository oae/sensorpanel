package nativerender

import (
	"image"
	"path/filepath"
	"testing"
	"time"
)

func caelestiaBenchData() map[string]interface{} {
	return map[string]interface{}{
		"cpu": map[string]interface{}{"name": "AMD Ryzen 9 7950X3D", "load": 37.0, "temperature": 64.0},
		"nvidia_gpu": map[string]interface{}{
			"name": "NVIDIA GeForce RTX 4090", "load": 18.0, "temperature": 48.0, "power": 49.0,
		},
		"memory": map[string]interface{}{"percent": 11.0, "used": 10342.4, "total": 95232.0},
		"disk":   map[string]interface{}{"_items": []interface{}{map[string]interface{}{"mount": "/", "label": "System", "used": 810.0, "total": 931.5, "percent": 87.0}}},
		"network": map[string]interface{}{"_items": []interface{}{
			map[string]interface{}{"interface": "eth0", "rx_rate": 1536.0, "tx_rate": 2_621_440.0},
		}},
	}
}

// newCaelestiaRenderer loads the repository theme, optionally in the panel's
// wire orientation as the run command configures it.
func newCaelestiaRenderer(tb testing.TB, wire bool) *Renderer {
	tb.Helper()
	dir := filepath.Join("..", "..", "themes", "caelestia")
	theme, err := Load(filepath.Join(dir, "native.theme.json"))
	if err != nil {
		tb.Fatal(err)
	}
	r := New(theme, theme.Width, theme.Height)
	tb.Cleanup(func() { _ = r.Close() })
	if wire {
		if err := r.ConfigureWire(theme.Height, theme.Width, 90); err != nil {
			tb.Fatal(err)
		}
	}
	if err := r.LoadAssets(dir); err != nil {
		tb.Fatal(err)
	}
	return r
}

func BenchmarkCaelestiaOverlay(b *testing.B) {
	r := newCaelestiaRenderer(b, true)
	data := caelestiaBenchData()
	now := time.Now()
	for i := 0; i < 5; i++ {
		r.RecordSnapshot(data, now.Add(time.Duration(i)*time.Second))
	}
	dst := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
	b.Run("active", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			r.RenderOutputOverlayInto(dst, data, now)
		}
	})
	b.Run("lowpower", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			r.RenderLowPowerInto(dst, data, now)
		}
	})
}

func BenchmarkCaelestiaBackground(b *testing.B) {
	r := newCaelestiaRenderer(b, true)
	dst := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		r.RenderBackgroundInto(dst, time.Now())
	}
}
