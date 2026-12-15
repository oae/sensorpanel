# Native renderer performance

The Trofeo native renderer is designed around the LY panel's actual protocol:
each update is a complete JPEG delivered as 512-byte records in 4096-byte USB
writes. The firmware does not expose rectangular framebuffer updates, so the
host must reduce work before the final full-frame transfer.

## Pipeline

At theme load, SensorPanel rotates source JPEGs into the panel's physical
orientation and stores them in the application cache. TurboJPEG builds use a
lossless DCT transform; the portable fallback performs a one-time high-quality
re-encode. The cache key includes
source path, size, modification time, output dimensions, rotation, and cache
format version. Changing the video invalidates the cache automatically.

During active playback:

1. A persistent TurboJPEG decoder writes the selected background directly into
   a reusable physical RGBA canvas.
2. The sensor overlay is rendered and rotated only when its formatted values
   change, normally once per second.
3. The cached overlay is composited by the optimized native blender.
4. A persistent TurboJPEG encoder writes into a preallocated output buffer.
5. The LY packetizer fills a reusable packet buffer and sends protocol-defined
   4096-byte transfers using one frame deadline.

The scheduler uses monotonic deadlines. If work misses a deadline it drops the
obsolete animation position instead of building a queue.

Input activity resets the idle countdown, but is not a frame clock. Only the
first input while in idle mode requests an immediate active frame. Mouse
movement and scrolling while already active leave the configured frame deadline
unchanged, avoiding bursts of JPEG encoding and USB transfers above the theme's
target FPS.

For a static image or sensor-only V2 scene, the scheduler caps rendering to the
sensor collection cadence. A configured `active_fps: 24` therefore does not
cause 24 identical renders per second when no multi-frame background exists.

A V2 theme with a static wallpaper renders its canvas background once, at
logical size, rotates it into the panel's orientation, and copies the finished
canvas on later calls. Widgets that never change (panels, images and text
without a binding) are painted once per palette into a logical-size layer; each
overlay starts from a copy of that layer and draws only the remaining widgets.
The active and low-power palettes keep separate layers. To keep z order exact,
a static widget is baked only if it cannot touch anything drawn before it that
is left out of the layer, so text, which is not clipped to its rect, claims a
full-width band around its line. Loading assets or configuring the wire
orientation discards both caches. Sequence backgrounds are not affected.

In idle mode the video decoder is not used. The renderer redraws directly with
a monochrome palette only after a visible value/minute change, then resends the
cached pixels at 1 FPS to keep the panel firmware from restoring its splash
screen.

## Measuring the physical device

Stop any service that owns the USB panel, then run:

```bash
sensorpanel benchmark --native-theme trofeo --orientation 90 \
  --mode active --duration 30s

sensorpanel benchmark --native-theme trofeo --orientation 90 \
  --mode idle --duration 60s
```

Use `--json` for machine-readable results. CPU is reported as a percentage of
one logical core using process user+system CPU time, not lifetime `ps` average.
The stage table separates sensor, overlay, background decode, composite, JPEG
encode, packetization, USB write, and ACK latency.

For profiling:

```bash
sensorpanel benchmark --native-theme trofeo --orientation 90 \
  --duration 60s --cpu-profile /tmp/sensorpanel.cpu \
  --heap-profile /tmp/sensorpanel.heap

go tool pprof /path/to/sensorpanel /tmp/sensorpanel.cpu
```

Run a benchmark twice after replacing the source animation. The first run may
include one-time wire-cache creation; subsequent runs represent steady state.

Reference measurements on the development Trofeo panel (1920×462, portrait
theme, JPEG quality 68) were:

| Mode | Before | Optimized | Delivered FPS |
|---|---:|---:|---:|
| Active | 34.8% CPU | 9.44% CPU | 24.00 |
| Idle | 4.43% CPU | 0.45% CPU | 1.00 |

The Trofeo panel itself caps out at about 24 FPS: its firmware acknowledges each
frame roughly every 41 ms regardless of JPEG size, so targets above 24 FPS
cannot be delivered. These percentages represent one logical CPU core. Exact values vary by CPU,
animation complexity, JPEG quality, and USB controller.

## Linux input hotplug and USB KVMs

The idle monitor uses nonblocking evdev reads with epoll. Switching a USB KVM
disconnects its input devices; Linux may assign different event nodes when the
KVM switches back. Disconnected nodes must be unregistered and closed on
hangup, read errors, or EOF. Retrying them leaves epoll immediately ready and
can consume a full CPU core with millions of failed reads per second, even
while the display renders at only 1 FPS.

The monitor rescans input paths once per second and checks device identity so
reconnections and reused event-node names are handled automatically. With no
readable devices it reports active, rather than leaving the dashboard stuck in
idle mode. Shutdown and device cleanup are owned by the watcher goroutine.

Regression tests use pipes and real epoll hangups, without requiring access to
physical input devices:

```bash
go test -race ./pkg/activity
```

## Build requirements

Linux packages and release builds should include `libjpeg-turbo` and use:

```bash
go build -tags turbojpeg .
```

The portable standard-library codec remains available for other platforms and
for explicit `jpeg_encoder: "stdlib"` themes, but consumes more CPU and may
allocate while decoding.
