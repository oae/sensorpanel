# Native renderer performance

The Trofeo native renderer is designed around the LY panel's actual protocol:
each update is a complete JPEG delivered as 512-byte records in one USB bulk
transfer. The firmware does not expose rectangular framebuffer updates, so the
host must reduce work before the final full-frame transfer.

## Pipeline

At theme load, SensorPanel rotates source JPEGs into the panel's physical
orientation and stores them in the application cache. TurboJPEG builds use a
lossless DCT transform; the portable fallback performs a one-time high-quality
re-encode. The cache key includes
source path, size, modification time, output dimensions, rotation, and cache
format version. Changing the video invalidates the cache automatically.

During active playback the plain path does this for every frame:

1. A persistent TurboJPEG decoder writes the selected background directly into
   a reusable physical RGBA canvas.
2. The sensor overlay is rendered and rotated only when its formatted values
   change, normally once per second.
3. The cached overlay is composited by the optimized native blender.
4. A persistent TurboJPEG encoder writes into a preallocated output buffer.
5. The LY packetizer fills a reusable packet buffer and sends it in one bulk
   transfer. (4096-byte writes cost about forty libusb round trips per frame,
   close to 2% of a core at 24 FPS, for the same packets on the wire.)

### Frame cache

Steps 1, 3 and 4 touch the whole frame, and on a profile of a 24 FPS theme
they were 79% of the CPU, although little of a frame is new: the animation is
a loop, so the frame shown now was shown one loop ago, and the overlay changes
in a few places a second.

`nativerender.FrameCache` therefore keeps, for every loop frame, the JPEG last
sent for it, taken apart into its MCUs (16x16 pixel units), and remembers which
overlay content each MCU was made with. When the frame comes round again, only
the MCUs whose overlay pixels changed since are produced:

- their background pixels are decoded from a small JPEG spliced together from
  the loop frame's own data for those MCUs,
- the overlay is blended over them and the result is encoded as a small atlas
  image,
- and the atlas's entropy-coded bits are spliced between the kept ones
  (`jpegcodec.Splicer`), coding again only the DC differences at the seams.

The result is byte for byte the JPEG the plain path produces. That rests on
the encoder and decoder treating each MCU on its own, which is checked rather
than assumed: when the cache is created it encodes a test image whole and from
scrambled MCUs, decodes the first loop frame whole and from scrambled MCUs, and
refuses to work unless both pairs match. MCUs cut by the right or bottom edge
of the frame are handled in atlases of their own, because encoders complete
them differently.

The run loop falls back to the plain path when the cache is refused, while
more than half of the frame keeps changing, or with `--frame-cache=false`. The
first pass through a loop costs slightly more than the plain path, since every
frame is produced whole and then indexed. The cache costs memory: the process
with a 144-frame 1920x462 loop grew by about 55 MB.

Prepared frames stay for as long as the theme runs, and little is allocated on
top of them. Native themes therefore let the heap grow by 10% before Go
collects it, instead of the default 100%, which let as much garbage pile up as
there was live data. With Night Flight that took the process
from 317 to 249 MB, six minutes after its start, for a collection of 2 to 7 ms
of CPU time about every 30 seconds. Set `GOGC` to choose another value.

### Clips

A [clip](creating-themes.md#clips) frame is a list of 16x16 px tiles laid over the
loop frame before the overlay. The frame cache treats the MCUs under them like
MCUs with a new overlay, so frames with a clip are as exact as the others. What
keeps that cheap:

- Only tiles that differ from the loop frame are stored, so only their MCUs are
  produced, and the loop's own pixels under them are not decoded.
- The result never enters the cached loop frame as reusable data. The cache
  either keeps the frame's old JPEG untouched, or stores the new one without the
  MCUs under the clip, whichever leaves less to redo on the next pass.
- Tiles are shared between frames and starts. A sheet of 512 is read, rotated and
  decoded when a frame first needs it, and up to 64 decoded sheets (32 MB) stay
  in memory, so a running track decodes nothing.

`BenchmarkLoopClips` measures everything from the overlay to the finished JPEG
(no sensors, no USB) for a theme with rendered clips, Night Flight or the one in
`SENSORPANEL_BENCH_THEME`. On a Ryzen 9 7950X3D at 24 FPS:

| Playing | CPU, one core |
|---|---:|
| Nothing | 0.65% |
| The talk track (48x48 px), all the time | 0.75% |
| Night Flight's own triggers (a clip 13% of the time) | 1.00% |
| Large gestures (up to 462x432 px) 59% of the time | 2.36% |

A frame that needs several new sheets at once takes longer: 10 ms at most in
Night Flight, where a frame lasts 42 ms.

### Sensor collection

A V2 theme tells the collector which readings it binds. Providers it does not
use are collected at the idle cadence, and the NVIDIA fan speed (about 2 ms of
CPU per NVML query, five times the rest of the GPU query together) is read
every 30 s when nothing shows it. A request for the sensor snapshot through
the management API makes every reading wanted for a minute, so Studio sees
fresh values while it is open.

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
encode, packetization, USB write, and ACK latency. For frames from the frame
cache, `background` is the cache's whole cost and `composite` and `encode` are
zero.

Useful flags for an animated theme:

- `--live` draws what the dashboard draws: its saved chart history and
  external data.
- `--settle 10s` runs unmeasured first, so that the first pass through the
  loop is not counted.
- `--frame-cache=false` measures the plain path.
- `--verify-frames` also produces every cached frame the plain way and fails
  if a single byte differs (it costs the CPU the cache saves).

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

An animated V2 theme of about ninety widgets over a 144-frame loop (JPEG
quality 80, sensors every second), same panel, 24.00 FPS delivered in each
case:

| Step | CPU |
|---|---:|
| Plain path, 4096-byte writes | 13.28% |
| Frame cache and one bulk transfer per frame | 2.96% |
| Cheaper overlay redraw | 2.84% |
| Unused sensor readings collected less often | 2.40% |

The first row is a 60 s run, the others 90 s runs after `--settle 10s`. The
bulk transfer on its own was measured in 25 s runs that include the loop's
first pass: 8.18% with 4096-byte writes, 6.24% with one transfer.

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
