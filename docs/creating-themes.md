# Creating Themes

Themes can be React + TypeScript applications rendered by headless Chrome, or
native JSON themes rendered directly by SensorPanel without Chrome.

## Quick Start

```bash
# Create a new theme
./sensorpanel theme create my-theme

# Start development (opens browser with hot reload)
./sensorpanel theme dev my-theme

# Build for production
./sensorpanel theme build my-theme

# Use with your panel
./sensorpanel theme select my-theme
./sensorpanel run
```

## Theme Structure

```
my-theme/
├── package.json
├── native.theme.json     # Optional native renderer theme
├── tsconfig.json
├── vite.config.ts
├── eslint.config.js
├── index.html
├── src/
│   ├── main.tsx      # Entry point
│   ├── App.tsx       # Main component
│   ├── App.css       # Styles
│   └── vite-env.d.ts
├── lib/
│   └── sensorpanel/  # SDK (auto-generated)
│       ├── index.ts
│       ├── client.ts
│       ├── hooks.ts
│       └── types.ts
└── dist/             # Built output
```

## Renderer Modes

SensorPanel supports three renderer modes for normal sensor dashboards:

```bash
sensorpanel run --renderer auto    # Native if native.theme.json exists, else Chrome
sensorpanel run --renderer native  # Native Go renderer, no browser process
sensorpanel run --renderer chrome  # Existing web theme renderer
```

`--renderer` does not affect GIF, image, or music modes. The music dashboard
still uses the browser path because it depends on artwork, lyrics layout, and
dynamic media UI code.

Native themes are intended for low CPU/RAM dashboards on USB panels. They trade
CSS/React flexibility for predictable rendering cost and fewer moving parts.

### Native theme file

The recommended way to build a native theme is `sensorpanel ui`. The Studio
writes schema V2 and uses the same Go renderer for its **Native preview** and
the physical panel. The JSON remains portable and hand-editable.

Add `native.theme.json` to the theme directory:

```json
{
  "schema_version": 2,
  "name": "my-native-theme",
  "layout": "freeform_v2",
  "background": "#000000",
  "accent": "#2de2ff",
  "canvas": {
    "width": 462,
    "height": 1920,
    "background": "wallpaper"
  },
  "assets": {
    "wallpaper": {"type": "image", "path": "assets/wallpaper.jpg"},
    "display-font": {"type": "font", "path": "assets/display.ttf"}
  },
  "widgets": [
    {
      "id": "cpu-value",
      "type": "value",
      "rect": {"x": 24, "y": 100, "width": 180, "height": 64},
      "binding": {
        "provider": "cpu",
        "field": "load",
        "min": 0,
        "max": 100,
        "clamp": true,
        "format": "%.0f%%"
      },
      "style": {
        "color": "#f8fbff",
        "font_size": 44,
        "font": "display-font"
      }
    }
  ],
  "performance": {
    "profile": "balanced",
    "target_fps": 8,
    "active_fps": 24,
    "idle_fps": 1,
    "idle_timeout_seconds": 20,
    "jpeg_quality": 78,
    "prefetch_frames": 10,
    "jpeg_encoder": "auto"
  }
}
```

Bindings address sensor data by `provider` (the sensor ID: `cpu`, `memory`,
`disk`, `network`, `nvidia_gpu`, `amd_gpu`, `motherboard`, `hostname`) and
`field` (the snake_case JSON name, for example `load`, `temperature`,
`memory_used`, `rx_rate`, `cpu_fan`, `dimm1_temp`). Run
`sensorpanel sensor read --json` to see the exact names and shapes on your
machine, or `sensorpanel sensor list` for the field counts. `disk` and `network`
hold one entry per mount point or interface: use `"select": "best"` to take the
busiest one, or `item_key`/`item_value` (for example `"item_key": "mount",
"item_value": "/home"`) to pick one. Use a `fallbacks` list to try another
provider, such as `amd_gpu` after `nvidia_gpu`.

Schema V2 widget types are `text`, `value`, `clock`, `bar`, `gauge`, `ring`,
`line`, `area`, `sparkline`, `panel`, and `image`. Every widget has an exact pixel
rectangle and may specify `z_index`, `rotation` (0/90/180/270), `opacity`,
`visible`, and `locked`. Numeric bindings support provider/field selection,
fallback bindings, best-item or explicit array item selection, dynamic maximum
bindings, scale, offset, min/max clamping, printf-style formatting, and native
formatters for clock, RPM, VRAM, and transfer-rate values. Text widgets can
combine named `bindings` in templates such as `{used} / {total} GB`. Charts
keep bounded history in RAM and can use `series` for multiple bindings.

`performance.profile` accepts `power-saver` (6 FPS, JPEG quality 72), `balanced`
(8 FPS, quality 78), or `smooth` (12 FPS, quality 80). `target_fps`,
`jpeg_quality`, and `prefetch_frames` override the profile defaults. The Trofeo pipeline keeps compressed source frames in a
bounded cache and reuses a small decoded-frame ring; it never retains the whole
animation as raw RGBA. On LY panels, background JPEGs are rotated once into
`$XDG_CACHE_HOME/sensorpanel/native-background/` and reused on later starts.
`jpeg_encoder: "auto"` uses libjpeg-turbo only when SensorPanel was built with
`go build -tags turbojpeg`; otherwise it safely falls back to Go's standard
JPEG implementation.

On Linux, `active_fps` and `idle_fps` enable adaptive rendering from local
keyboard and mouse events: SensorPanel uses `active_fps` while the desktop
receives input, then switches to `idle_fps` after `idle_timeout_seconds`. This
requires read access to `/dev/input` (normally membership in the `input`
group); without it, SensorPanel safely remains active.

`idle_fps` is both the idle scheduler cadence and the panel keepalive cadence.
A theme with a `sleep` scene (see below) plays its sleep loop at that loop's
own fps instead.
In idle mode the native renderer omits video and redraws the monochrome frame
only when formatted on-screen values change. It resends the cached pixels at
the configured cadence (1 FPS in the Trofeo theme) so the panel firmware does
not restore its splash screen.

The original `trofeo_vertical_v1` layout remains supported. Studio exposes an
exact in-memory V2 representation for inspection, but treats the installed V1
definition as read-only. Use **Clone active theme** to create a separate V2
copy with all assets and 75 editable layers. Applying directly over a V1 theme
is rejected, so the known-good source cannot be accidentally replaced.
Existing React themes continue to work through `--renderer chrome`.

### Bundled themes

`caelestia` and `trofeo` ship inside the sensorpanel binary (their source is in
`themes/` in the repository) and are installed into your themes directory the
first time they are selected or loaded; an installed theme is never
overwritten. `sensorpanel theme list` shows bundled themes that are not
installed. They make good starting points: install one, then clone it in
Management Studio or copy its directory. `neonpulse` is a web theme that is not
bundled; build it with `npm install && npm run build` in `themes/neonpulse`.

The `trofeo` background video frames (`assets/background/`) are gitignored and
not bundled, so a fresh install renders the plain background and logs one
warning until frames are added.

### Groups, visibility, and idle layout

- `visible_if`: a binding on any widget; the widget draws only when the value
  is truthy (non-zero number, `true`, or a non-empty string).
  With `"equals": "<text>"` in the binding the condition is instead that the
  value, as text, is exactly that: a string as it is (case matters), a boolean
  as `true` or `false`, a number in its shortest form (`3`, `2.5`). A value
  that is missing matches nothing. Use it to pick one of several widgets by a
  state:

  ```json
  {"id": "pill-ok", "type": "image", "asset": "pill-ok", "rect": {"x": 350, "y": 612, "width": 95, "height": 27},
   "visible_if": {"provider": "external", "field": "banner_state", "equals": "ok"}}
  ```

  `equals` works wherever a condition is read: a widget's or a group's
  `visible_if` and a clip track's `while`.
- `groups`: `{ "name": { "visible_if": <binding> } }` at theme level; a widget
  with `"group": "name"` follows its group's condition. A group needs
  `visible_if`; an unknown group name is a validation error.
- `idle`: `{ "background": "<image asset id>", "widgets": [...] }`. When the
  panel is idle (after `idle_timeout_seconds`) this block is drawn in full
  colour instead of the monochrome low-power frame. Idle widgets use the same
  schema as normal ones.
- `sleep`: the idle screen as the active dashboard asleep. While idle, the
  theme's own widgets are drawn over another background loop, with every
  widget colour mapped through a tint, so nothing moves when the panel falls
  asleep and the art can still breathe. It replaces `idle` (which stays the
  fallback if the sleep frames cannot be loaded):

  ```json
  "sleep": {"background_sequence": {"path": "assets/sleep", "frames": 36, "fps": 6},
            "hide": ["next-episode-show", "next-episode"],
            "tint": {"dark": "#06070e", "light": "#bec4d6", "gamma": 1.1}}
  ```

  - `background_sequence` is like the theme's (defaults: `frame_%04d.jpg`, 6
    fps, opacity 1, memory cache). Its frames are shown as they are: tint them
    when you render them. The panel plays the loop at its `fps` while idle,
    instead of `idle_fps`, through the same frame cache as the active loop;
    only the pixels the widgets change are encoded.
  - `hide` lists widget ids not drawn while asleep, for places the sleep art
    uses.
  - `tint` maps each widget colour by its luma (the ITU-R 601 weights, as
    Pillow's `L` mode) to `dark + (light - dark) * luma^gamma`, giving a
    monochrome picture. Use the same mapping on the frames. Without `tint`
    the widgets keep their colours.
  - Clips do not play while asleep. Charts keep their history.
  - `sensorpanel theme snapshot-native --idle` draws it; `--time` picks the
    loop frame.
- `blend_mode`: `"legacy"` (default) or `"accurate"`. Legacy keeps the
  original compositing of translucent colours, which looks brighter on the
  transparent overlay; `accurate` blends them correctly. Use `accurate` for new
  themes.

Widgets with `visible_if` or `group` are never baked into the static layer.

### Variants

A theme can offer alternative art the user chooses between, for example another
character. `variants` is optional and sits at the top level:

```json
"variants": {"default": "aviator", "options": {
  "aviator": {"label": "Aviator"},
  "wanderer": {"label": "Wanderer",
               "background_sequence_path": "assets/variants/wanderer/background",
               "assets": {"idle-background": "assets/variants/wanderer/idle-background.jpg"}}
}}
```

- `default` names the option used when the user has not chosen one (or chose one
  the theme no longer has, which logs a warning). It must be one of `options`.
- Option ids are 1-32 lowercase letters, digits, `-` or `_`. `label` is the
  human-readable name.
- An option may replace `background_sequence.path` (`background_sequence_path`,
  the theme needs a `background_sequence`) and the path of any `image` asset by
  asset id (`assets`). Everything else, including widgets, fonts and the
  sequence's frame count, FPS and pattern, stays the theme's. Keep the default
  option's overrides empty so the base paths are its art.
- An option may replace `sleep.background_sequence.path`
  (`sleep_sequence_path`, the theme needs a `sleep`).
- An option may replace `clips.manifest` (`clips_manifest`, see
  [Clips](#clips)). Clips are stored as differences from one background loop, so an option with its
  own loop and no `clips_manifest` plays no clips.
- All paths stay inside the theme directory; absolute paths and `..` are
  rejected by validation, as is an override of an unknown or non-image asset.
- A theme without `variants` behaves exactly as before.

The user's choice is stored per theme in the config file as
`"theme_variants": {"night-flight": "wanderer"}`, and is set with
`sensorpanel theme variant [theme] [name]`: without a name it lists the variants
and marks the selected one; with a name it saves the choice and, if a dashboard
is running, makes it switch. `theme snapshot-native --variant <name>` renders a
variant without changing the saved choice.

### Clips

A theme with an animated background can play **clips** over it: short gestures
that replace part of the loop for a moment, and **tracks**, full-loop
alternatives (a talking mouth) that run for as long as something is true. Clips
are drawn under the widgets, only on the active dashboard, never on the idle
screen.

The triggers are part of the theme and shared by its variants:

```json
"clips": {
  "manifest": "assets/clips/clips.json",
  "idle": [
    {"interval_seconds": [5, 14], "clips": [{"clip": "blink"}]},
    {"interval_seconds": [8, 25], "clips": [
      {"clip": "glance", "weight": 4},
      {"clip": "stretch"},
      {"clip": "yawn", "weight": 3, "hours": "22:00-06:00"}
    ]}
  ],
  "reaction": {
    "clip": {"provider": "external", "field": "react"},
    "sequence": {"provider": "external", "field": "react_seq"}
  },
  "tracks": [{"clip": "talk", "while": {"provider": "external", "field": "talking"}}],
  "wake": {"clip": "wave", "min_idle_seconds": 600}
}
```

- `idle`: pools of random gestures, each with its own timer. A random time within
  `interval_seconds` (`[least, most]`) after a pool's last gesture ended, one of
  its clips is picked by `weight` (default 1). `hours` limits a clip to a time of
  day (local time, the end excluded, may span midnight). Gestures never overlap
  each other, a reaction or a track.
- `reaction`: when the value of `sequence` changes, the clip named by `clip`
  plays once. Change both in one push. The first value seen after the dashboard
  starts plays nothing, it belongs to an old reaction; so do changes that arrive
  while the panel is idle. Names that are not a clip are ignored.
- `tracks`: the first track whose `while` is truthy plays, entered and left at
  any frame.
- `wake`: plays when the panel leaves idle mode after at least
  `min_idle_seconds` there (default 0: every time).

A clip begins at the next loop frame it has pictures for. A reaction takes the
place of a waiting gesture, plays over a track (which resumes afterwards), and
cuts off a clip that is still running at its start frame, so it never waits
longer than the distance between two starts. The newest reaction wins.

The manifest lists the clips. Render scripts generate it, one per background loop:

```json
{
  "version": 2, "width": 462, "height": 1920, "loop_frames": 144,
  "clips": [
    {"id": "wave", "frames": 48, "track": false, "starts": [0, 72], "dir": "wave", "tiles": 26817}
  ]
}
```

- Frame `i` (from 0) of a clip started at loop frame `S` is drawn over loop frame
  `(S + i) mod loop_frames`.
- A track has one start and exactly `loop_frames` frames.
- `width`, `height` and `loop_frames` must match the theme's canvas and loop, and
  the loop frames must have the canvas's size. A manifest that does not fit, or
  files that are missing, disable the clips with a warning; a manifest that does
  not exist does the same, so art can be added later.

The pictures are stored as 16x16 px tiles, on a grid from the canvas's top left
corner: only where a clip frame differs from its loop frame, and each distinct
tile only once per clip, however many frames and starts show it. `dir`, relative
to the manifest, holds:

- `sheet_0000.jpg`, `sheet_0001.jpg`, ...: the `tiles` distinct tiles, 32 to a row
  and 512 to a sheet, in the order in which the frames first use them. The last
  sheet has only the rows it needs. A tile cut by the canvas's right or bottom
  edge is filled up by repeating its last column or row.
- `tiles.gz`: for each start, frame by frame, which tiles the frame shows and
  where. The comment at the top of `pkg/nativerender/clippictures.go` defines the
  bytes.

Store the sheets with the quality and 4:2:0 subsampling of the loop. A JPEG codes
every 16 px block on its own, so the tiles decode to the pixels a JPEG of the
whole frame would have, and no seam can show. Tiles that are left out show the
loop frame, so clips have to be rendered again when the loop changes.

For Night Flight, `scripts/render-night-flight --only clips` renders the clips
that the source page lists in `window.NF_CLIPS` and writes the manifest (add
`--clip wave` to redo one). It refuses to when the loop frames in `background/`
are not the ones the page gives. The script's header describes what a page has to
provide.

Check a frame without a panel with `theme snapshot-native`:

```bash
sensorpanel theme snapshot-native night-flight --clip wave --clip-start 72 --clip-frame 24
sensorpanel theme snapshot-native night-flight --talking --clip-frame 30
```

### Bars, text, and charts

- Bar `style`: `segments` (0-200; 0 is a solid bar), `segment_gap` (pixels,
  at least 0), `direction` (`"right"` default or `"up"`).
- Bar marker: a bar with `marker_binding` (a binding like `max_binding`; same
  `min`/`max` as the bar's own binding) draws a tick at that value, after the
  fill. Style `marker_color` (default the text color), `marker_width` (pixels,
  0-32, default 2) and `marker_overhang` (0-64 pixels the tick sticks out past
  the bar on both sides, default 0). The tick stays inside the bar's length.
  Use it for a target or an even-pace position. A marker whose value is
  missing is not drawn.
- Text `style`: `shadow_color`, `shadow_dx`, `shadow_dy` (offsets within +-64),
  `stroke_color`, `stroke_width` (0-8), `ellipsis` (true cuts text wider than
  the widget's rect and ends it with "…", measured in pixels with the widget's
  font; unlike `max_length` it keeps non-ASCII text and needs no character
  count), `shrink_to_fit` (true draws text wider than the rect at a smaller
  font size on the same baseline, for example a 3-digit "100" in a box sized
  for two digits; needs a `font`).
- Charts: `history_seconds` up to 10800 (3 h; default 300). History is stored
  at most 1800 points per series, averaged into buckets, persisted to
  `$XDG_STATE_HOME/sensorpanel/history/` every 60 s and on shutdown.
  `style.time_axis: true` places samples by age and leaves gaps where data is
  missing; without it samples spread over the width. Charts that only use
  `series` draw without a main binding.
  `style.auto_max: true` scales the top of a chart to a round ceiling (1, 2,
  2.5, 4, 5, 7.5 times a power of ten: 10, 20, 25, 40, 50, 75, 100 ...) of the
  largest sample in the visible window, so a quiet load fills the chart. The
  ceiling is never below `style.auto_max_floor` and never above the binding's
  `max` (a binding needs a `max` to autoscale). Charts with the same
  `style.scale_group` in a layout share one ceiling over all of their series,
  so they stay comparable. `style.scale_label: true` writes the ceiling (for
  example `40%`) in the chart's top-left corner, using the widget's `font`,
  `font_size` and `track_color` (default: the text colour, faded); one widget
  of a group is enough. The window maximum is read from the end of the stored
  history, once per chart and frame.
  `style.line_width` is the thickness of the plotted line in pixels (1-16).
  Without it the line is as thick as `border_width` (at least 1), which also
  draws a frame around the chart.
  `style.fill_opacity` (0-1) sets how opaque an `area` chart's fill is; unset, it is about 0.18.
  `style.smooth_seconds` (time-axis charts) draws a centred rolling average
  over about that many seconds, so bursty load reads as a trend instead of a
  row of spikes; an auto-scaled chart then scales to the smoothed line.
- `value` widgets show string bindings as text; `format` may use `{value}` or
  `%s` for strings. An empty string draws nothing.
- A `text` or `value` widget whose binding has no value shows `--`. A binding's
  `missing` replaces that text: `"missing": ""` draws nothing until the value
  arrives, so a section fed by a program that is not running stays clean. A
  value that is there is always shown, zero included.

### Rings

A `ring` is a circular track with an arc filled clockwise from 12 o'clock,
centred in the widget's rect. What a ring shows in its middle is up to other
widgets (a `text` over it).

```json
{"id": "week", "type": "ring", "rect": {"x": 25, "y": 832, "width": 82, "height": 82},
 "binding": {"provider": "external", "field": "claude_week_left", "min": 0, "max": 100, "clamp": true},
 "marker_binding": {"provider": "external", "field": "claude_week_pace"},
 "style": {"color": "#b4b6e9", "track_color": "#343c62", "ring_width": 8, "radius": 34,
           "marker_color": "#fff9ec", "marker_width": 3, "marker_overhang": 3}}
```

- `binding`: how much of the ring is filled, as a share of the binding's
  `min`-`max` (0-100 without them). The filled arc has round ends. Without a
  value only the track is drawn.
- `style.color` and `style.track_color` are the fill and the track.
  `style.ring_width` is the thickness of the stroke (pixels, 0-64, default 8)
  and `style.radius` the radius of its middle (default: the largest ring that
  fits the rect, tick included). A ring is cut off at its rect.
- `marker_binding`: a tick across the stroke at that value, drawn last, for a
  target or an even-pace position. It uses the bar's marker style:
  `marker_color`, `marker_width` and `marker_overhang` (how far the tick
  reaches past the stroke on both sides). A marker without a value is not
  drawn.
- `segment_bindings`: up to four bindings that cut the ring into equal arcs,
  in order from 12 o'clock, each with its own track and filled to its own
  share, with straight ends. Only bindings that have a value take part, so one
  list serves one to four accounts: three values give three arcs of a third
  each. `style.segment_gap` is the space between two arcs in pixels along the
  ring (default 6). With `segment_bindings` the main `binding` draws nothing;
  bind it in a `text` widget for the number in the middle.

A ring is antialiased and drawn once per state: the picture is kept until one
of its values changes (percentages are rounded to a quarter), so a frame only
copies it.

### External data and activity

Two extra providers can be bound like sensors.

`external` (fed by `sensorpanel external push` or `POST /api/v1/external`, see
the README):

| Field | Meaning |
|-------|---------|
| any pushed value key | the value as pushed |
| `alert_count` | number of active alerts |
| `alert1..3_title`, `_detail`, `_kind` | top three alerts (empty when absent) |
| `event_count` | number of events |
| `event1..8_time`, `_text`, `_detail`, `_kind` | newest eight events (`15:04`, or `Mon 15:04` before today); `_text` is the short label, `_detail` the optional subject (empty without one) |

`activity`:

| Field | Meaning |
|-------|---------|
| `idle` | true once the panel has entered idle mode |
| `idle_since` | local `15:04` when input stopped |
| `away_for` | `<1 min`, `45 min`, `2 h`, `3 h 21 min` |

Binding example: `{"provider": "external", "field": "alert1_title"}`.

To preview a native theme without a panel attached, render it to PNG:

```bash
sensorpanel theme snapshot-native caelestia -o caelestia.png
```

Use `--idle` for the idle layout, `--external push.json` and `--data data.json`
to inject data, `--time` to fix the clock, and `--demo-history` to fill charts.
`--live` shows what the running dashboard shows: its saved chart history and the
external data pushed to it (read from a copy, so the dashboard's files are not
touched).

## Using the SDK

The SDK provides React hooks for accessing sensor data:

```tsx
import { useSensorData, useConnectionStatus } from "../lib/sensorpanel";

function App() {
  const data = useSensorData();
  const status = useConnectionStatus();

  if (status !== "connected" || !data) {
    return <div>Connecting...</div>;
  }

  const gpu = data.nvidiaGpu ?? data.amdGpu;

  return (
    <div>
      <p>CPU: {data.cpu?.load}%</p>
      <p>GPU: {gpu?.temperature ?? "--"}°C</p>
    </div>
  );
}
```

### Available Hooks

| Hook | Returns | Description |
|------|---------|-------------|
| `useSensorData()` | `SensorData \| null` | All sensor data |
| `useConnectionStatus()` | `ConnectionStatus` | "connecting", "connected", "disconnected", "error" |
| `useCpuData()` | `CpuData \| null` | CPU data only |
| `useGpuData()` | `GpuData \| null` | GPU data only (AMD, else NVIDIA) |
| `useMemoryData()` | `MemoryData \| null` | Memory data only |
| `useMotherboardData()` | `MotherboardData \| null` | Fans, voltage, DIMM temperatures |
| `useHostnameData()` | `HostnameData \| null` | System hostname |

### Utility Functions

```tsx
import { formatBytes, formatRate } from "../lib/sensorpanel";

formatBytes(1073741824);  // "1.0 GB"
formatRate(1048576);      // "1.0 MB/s"
```

## Data Types

These mirror `lib/sensorpanel/types.ts` in your theme (generated from the
sensors by `sensorpanel sensor types`). Every provider key is optional: it is
missing when that sensor is unavailable or disabled. Fields marked `?` may be
absent.

```typescript
interface SensorData {
  cpu?: {
    name: string;
    load: number;           // 0-100
    temperature?: number;   // Celsius
    frequency?: number;     // MHz
    cores: number;
  };
  nvidiaGpu?: GpuData;      // or amdGpu, whichever exists
  amdGpu?: GpuData;
  memory?: {
    used: number;           // MB
    total: number;          // MB
    available: number;      // MB
    percent: number;        // 0-100
  };
  disk?: Record<string, {
    mount: string;
    label: string;          // disk.labels alias, or the mount point
    used: number;           // GB
    total: number;          // GB
    free: number;           // GB
    percent: number;        // 0-100
  }>;
  network?: Record<string, {
    interface: string;
    rxRate: number;         // bytes/sec
    txRate: number;         // bytes/sec
    rxTotal: number;        // bytes
    txTotal: number;        // bytes
  }>;
  motherboard?: {           // Linux only
    cpuFan?: number;        // RPM (also chipsetFan, systemFan1..3)
    cpuVoltage?: number;    // V
    dimm1Temp?: number;     // Celsius (dimm1Temp..dimm4Temp)
  };
  hostname?: { hostname: string };
  timestamp?: number;
}

interface GpuData {
  name: string;
  temperature?: number;     // Celsius
  load?: number;            // 0-100
  memoryUsed?: number;      // MB
  memoryTotal?: number;     // MB
  power?: number;           // Watts
  fanSpeed?: number;        // %
  clock?: number;           // MHz
  memoryClock?: number;     // MHz
  // AmdGpuData also has voltage?: number (V)
}

type ConnectionStatus = "connecting" | "connected" | "disconnected" | "error";
```

## Display Dimensions

The default display is 480x320 pixels. Design your theme for this resolution:

```css
html, body, #root {
  width: 480px;
  height: 320px;
  overflow: hidden;
}
```

## Development Workflow

1. **Create theme**: `sensorpanel theme create my-theme`

2. **Start dev server**: `sensorpanel theme dev my-theme`
   - This starts the WebSocket sensor server
   - Launches Vite dev server with HMR
   - Opens your browser automatically

3. **Edit files**: Changes to `src/` hot-reload instantly

4. **Build**: `sensorpanel theme build my-theme`
   - Runs TypeScript compiler
   - Bundles with Vite
   - Outputs to `dist/`

5. **Use**: `sensorpanel theme select my-theme && sensorpanel run`

## Package Manager Support

SensorPanel auto-detects your preferred package manager:

| Lockfile | Package Manager |
|----------|-----------------|
| `bun.lockb` | bun |
| `pnpm-lock.yaml` | pnpm |
| `yarn.lock` | yarn |
| `package-lock.json` | npm |

You can use any of these - just install dependencies normally:

```bash
npm install     # or yarn, pnpm, bun
```

## Tips

1. **Keep it simple**: The display is small, focus on key metrics
2. **High contrast**: Use light text on dark background for readability
3. **Large fonts**: Aim for 24px+ for values you need to read at a glance
4. **Test on device**: Colors may look different on the LCD
5. **Keep unchanged areas stable**: Regional updates are fastest when only small rectangles change
6. **Avoid full-screen animations**: They defeat regional updates and may not render smoothly on USB panels
7. **Render nothing until data arrives**: Avoid flashing temporary connection text on the physical display
8. **Handle null values**: Sensors may not always return data

### Thermalright Trofeo Vision 9.16 LCD themes

The Trofeo Vision 9.16 LCD uses a 1920×462 render canvas in SensorPanel. Design
for an ultrawide strip rather than a small 480×320 grid:

- Use large primary values; tinted case glass reduces perceived contrast.
- Prefer static backgrounds and simple bars/gauges. The device receives
  JPEG-compressed full frames, not regional RGB565 updates.
- Avoid tiny labels at the far edges; the panel is usually viewed through a
  side window at an angle.
- The `balanced` profile defaults to 8 FPS and the bundled theme raises its
  video to 24 FPS while you are active; the panel's firmware paces frames at
  about 24 FPS at most regardless of JPEG size. Full-screen video always
  requires complete JPEG frames, so use `power-saver` when fan noise and CPU
  use matter more than motion smoothness.
- The bundled `trofeo` theme has a native JSON definition for portrait use:
  `sensorpanel run --orientation 90 --renderer native`.

## Example Themes

### Minimal

```tsx
function App() {
  const data = useSensorData();
  if (!data) return null;
  
  return (
    <div style={{ fontSize: 48, textAlign: 'center', paddingTop: 120 }}>
      CPU: {data.cpu?.load.toFixed(0)}%
    </div>
  );
}
```

### Grid Layout

```tsx
function App() {
  const data = useSensorData();
  if (!data) return null;
  
  return (
    <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8, padding: 8, height: '100%' }}>
      <Metric label="CPU" value={`${data.cpu?.load.toFixed(0) ?? '--'}%`} />
      <Metric label="GPU" value={`${(data.nvidiaGpu ?? data.amdGpu)?.load?.toFixed(0) ?? '--'}%`} />
      <Metric label="RAM" value={`${data.memory?.percent.toFixed(0) ?? '--'}%`} />
      <Metric label="TEMP" value={`${data.cpu?.temperature?.toFixed(0) ?? '--'}°C`} />
    </div>
  );
}
```

## Troubleshooting

### "Disconnected. Retrying..."

Make sure `sensorpanel theme dev` is running. The theme connects to the WebSocket server on port 19847.

### Theme not updating on device

Run `sensorpanel theme build` to rebuild, then restart `sensorpanel run`.

### TypeScript errors

Run `npm run lint` to check for issues. The template uses strict TypeScript settings.
