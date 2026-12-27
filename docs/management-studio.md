# Management Studio

SensorPanel Studio is an embedded visual editor for native themes. It runs in
the same process as the USB render loop, previews through the native Go
renderer, and applies a validated theme at a frame boundary without restarting
the service.

## Start it

Select a theme with `native.theme.json`, then run:

```bash
sensorpanel run --renderer native
sensorpanel ui
```

The default address is `http://127.0.0.1:19848`. The run process must remain
active because it owns both the USB device and Studio server. To disable the
server use `--management=false`.

The persistent settings are:

```json
{
  "management": {
    "enabled": true,
    "address": "127.0.0.1:19848"
  }
}
```

Only `localhost`, `127.0.0.1`, or `::1` may be used. The UI is intentionally
not exposed to the LAN. Mutating API calls require a per-process session token.

## Editing workflow

1. Choose or clone a theme in the header.
2. Add a widget or click a numeric sensor to create a bound value widget.
3. Drag or resize on the 4-pixel snapping canvas.
4. Edit frame, layer, rotation, visibility, lock, opacity, style, font, and
   sensor transformation in the inspector.
5. Use **Native preview** to render a PNG with the real Go renderer.
6. Use **Apply to panel** to validate, save, and hot-reload the physical panel.

Edits remain browser-side until Apply. The server writes a draft first,
validates all widget and asset paths, atomically replaces
`native.theme.json`, and restores the previous file if the runtime reload
fails. Undo/redo keeps up to 100 local layout states.

Legacy `trofeo_vertical_v1` themes are protected as read-only sources. Clone
one in the header to create a separate schema V2 theme: the clone operation
copies all assets and expands the procedural V1 dashboard into editable
layers. The source `native.theme.json` is never rewritten, and Apply rejects a
V1 destination. The migrated native overlay is regression-tested against V1
at the pixel level.

The interactive browser canvas favors easy selection and dragging, so browser
font rasterization and gauge CSS can look slightly different from the panel.
Use **Native preview** for the authoritative output; it uses the same Go
renderer, bitmap font, sensor fallbacks, formatters, and compositing path as
the physical device.

The canvas inspector can resize the complete layout. Widget positions, sizes,
and font sizes are scaled proportionally. Reprocess a video background after
changing the canvas dimensions.

## Sensors and charts

The Sensors tab shows registered providers, availability, numeric fields, and
provider-specific options. Providers can be enabled or disabled while the
service is running. Sensor collection is independent from render FPS, so a
24 FPS background does not execute hardware probes 24 times per second.

Available native widgets:

- text, value, and clock
- bar and gauge
- line, area, and sparkline charts with bounded RAM history
- panel and image layers

Bindings support `scale`, `offset`, `min`, `max`, clamping, formatting,
fallback sensor fields/providers, best-item array selection, dynamic maximums,
and native unit formatters. Text layers may combine several named bindings.
History is sampled at sensor cadence and capped at three hours (`history_seconds` up to
10800) and 1800 points per binding; longer windows average samples into buckets.

## Images, videos, and fonts

The Assets tab accepts PNG, JPEG, WebP, GIF, MP4, WebM, TTF, and OTF inputs
after server-side type validation. An uploaded image may be used directly as a
full-canvas background or selected by an image widget.

Image and video uploads open a crop editor. The crop region is locked to the
canvas aspect ratio. Videos also support start/end trimming. Processing uses
FFmpeg to produce exact canvas-sized JPEG frames:

- one media job at a time
- at most two FFmpeg threads
- lower process priority on Linux
- output promoted atomically only after successful completion

Video is pre-rendered rather than decoded by a browser on every dashboard
frame. In ultra-low-power idle mode the video is omitted and the native theme
is rendered monochrome.

### Cleaning up

Studio removes what it made and no longer needs, when the server starts and
every six hours after that:

- Processed media under `assets/generated` that no JSON file in the theme's
  directory mentions, a day after they were made or replaced. Until then undo
  can bring them back. Apply or save a layout you want to keep for longer.
- The remains of interrupted uploads and processing jobs, after a day.
- Copies of background frames in the panel's orientation, in the cache
  directory, when no theme with them was loaded for a week. They are made
  again when needed.

Uploaded originals under `assets/source` are never removed, because they may be
the only copy. Uploading the same file to a theme again reuses the one that is
there.

## Theme packages

**Export** downloads the selected theme as a ZIP including assets and generated
media. Build dependencies, drafts, and `node_modules` are excluded.

**Import** accepts a ZIP under a new safe theme name. Archive traversal and
absolute paths are rejected, upload/extraction sizes are bounded, and the
result must contain a valid native theme. Use clone before a large experiment
to preserve a known-good version.

## Resource behavior

Animated backgrounds use the theme's active FPS while desktop input is
detected. After `idle_timeout_seconds`, SensorPanel switches to the idle FPS,
removes video, and renders monochrome. Static scenes are capped to the sensor
sampling rate automatically.

For the Thermalright LY panel, each presented frame is still a full JPEG USB
transfer because the firmware has no rectangular update command. TurboJPEG
builds minimize encode/decode cost:

```bash
go build -tags turbojpeg -o sensorpanel .
```

See [Native renderer performance](performance.md) for benchmark and profiling
commands.

## Developing the Studio

The production UI is embedded from `pkg/management/web/dist`, so rebuild it
after changing React/TypeScript sources:

```bash
cd pkg/management/web
npm ci
npm test
npm run build
```

Then run the Go validation suite with `go test -tags turbojpeg ./...`.
