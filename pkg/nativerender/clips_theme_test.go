package nativerender

import (
	"bytes"
	"image"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oae/sensorpanel/pkg/jpegcodec"
)

// clipThemeRenderer loads a full-size theme with rendered clips: Night Flight,
// or the theme directory in SENSORPANEL_BENCH_THEME.
func clipThemeRenderer(tb testing.TB) *Renderer {
	tb.Helper()
	dir := os.Getenv("SENSORPANEL_BENCH_THEME")
	if dir == "" {
		dir = filepath.Join("..", "..", "themes", "night-flight")
	}
	theme, err := Load(filepath.Join(dir, "native.theme.json"))
	if err != nil {
		tb.Skip("no theme")
	}
	if theme.Clips == nil {
		tb.Skip("the theme has no clips")
	}
	if _, err := os.Stat(filepath.Join(dir, theme.Clips.Manifest)); err != nil {
		tb.Skip("the theme's clips are not rendered")
	}
	tb.Setenv("XDG_CACHE_HOME", tb.TempDir())
	r := newLoopRenderer(tb, theme, dir)
	if r.backgroundDecoder == nil {
		tb.Skip("the renderer has no background decoder in this build")
	}
	if err := r.LoadClips(dir); err != nil {
		tb.Fatal(err)
	}
	return r
}

// Every clip of the real theme, over a moving dashboard, against the plain
// path.
func TestFrameCacheThemeClips(t *testing.T) {
	r := clipThemeRenderer(t)
	cache, err := r.NewFrameCache(80, "auto")
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	plain, err := jpegcodec.NewEncoder(jpegcodec.Config{Width: r.OutputWidth(), Height: r.OutputHeight(), Quality: 80, Backend: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	overlay := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
	canvas := image.NewRGBA(overlay.Rect)
	rng := rand.New(rand.NewSource(7))
	now, frame := clipEpoch, 0
	show := func(clip *ClipFrame) {
		if frame%24 == 0 {
			r.RenderOutputOverlayInto(overlay, frameCacheData(rng, frame/24), now)
			if err := cache.SetOverlay(overlay, now); err != nil {
				t.Fatal(err)
			}
		}
		frame++
		var picture *ClipPicture
		if clip != nil {
			if picture, err = r.ClipPicture(*clip); err != nil {
				t.Fatal(err)
			}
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
			t.Fatalf("frame %d (%+v): cached JPEG differs from the plain one", frame, clip)
		}
	}
	for id, clip := range r.clips.clips {
		start := clip.Starts[len(clip.Starts)-1].Frame
		now = r.LoopFrameTime(now, start)
		for i := 0; i < clip.Frames; i++ {
			show(&ClipFrame{Clip: id, Start: start, Frame: i})
			now = r.LoopFrameTime(now.Add(time.Millisecond), start+i+1)
		}
		for i := 0; i < 12; i++ { // and the loop after it
			show(nil)
			now = now.Add(time.Second / loopFPS)
		}
	}
}

// BenchmarkLoopClips is BenchmarkLoopPresentedCached with clips: none, the
// track for as long as it runs, one gesture after the other, and the theme's
// own triggers. The loop's first pass is not counted.
func BenchmarkLoopClips(b *testing.B) {
	for _, mode := range []string{"none", "track", "gestures", "triggers"} {
		b.Run(mode, func(b *testing.B) {
			r := clipThemeRenderer(b)
			prime(r, clipEpoch)
			cache, err := r.NewFrameCache(80, "auto")
			if err != nil {
				b.Fatal(err)
			}
			defer cache.Close()
			player := r.NewClipPlayer(rand.New(rand.NewSource(1)))
			if mode == "gestures" {
				for i := range player.pools {
					player.pools[i].least, player.pools[i].most = time.Millisecond, 2*time.Millisecond
				}
				player.pools = player.pools[len(player.pools)-1:]
			}
			overlay := image.NewRGBA(image.Rect(0, 0, r.OutputWidth(), r.OutputHeight()))
			playing := 0
			show := func(i int) {
				now := clipEpoch.Add(time.Duration(i) * time.Second / loopFPS)
				data := loopBenchLiveData(i / loopFPS)
				values := map[string]interface{}{"talking": mode == "track"}
				for key, value := range data["external"].(map[string]interface{}) {
					values[key] = value
				}
				data["external"] = values
				if i%loopFPS == 0 {
					r.RecordSnapshot(data, now)
					r.RenderOutputOverlayInto(overlay, data, now)
					if err := cache.SetOverlay(overlay, now); err != nil {
						b.Fatal(err)
					}
				}
				var picture *ClipPicture
				if clip, ok := player.Next(now, data, true); ok && mode != "none" {
					playing++
					if picture, err = r.ClipPicture(clip); err != nil {
						b.Fatal(err)
					}
				}
				if _, err := cache.EncodeClip(now, picture); err != nil {
					b.Fatal(err)
				}
			}
			for i := 0; i < 2*loopFrames; i++ {
				show(i)
			}
			playing = 0
			before := cache.Stats()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				show(2*loopFrames + i)
			}
			b.StopTimer()
			stats := cache.Stats()
			b.ReportMetric(float64(stats.MCUs-before.MCUs)/float64(b.N), "MCUs/frame")
			b.ReportMetric(100*float64(playing)/float64(b.N), "%playing")
			b.ReportMetric(b.Elapsed().Seconds()/float64(b.N)*loopFPS*100, "%core")
		})
	}
}
