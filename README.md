# SensorPanel

[![CI](https://github.com/oae/sensorpanel/actions/workflows/ci.yml/badge.svg)](https://github.com/oae/sensorpanel/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/oae/sensorpanel)](https://goreportcard.com/report/github.com/oae/sensorpanel)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

A cross-platform CLI tool for driving USB LCD displays as real-time system monitoring dashboards.

<p align="center">
  <img src="docs/screenshots/caelestia.png" alt="Caelestia theme" height="640">
  &nbsp;&nbsp;
  <img src="docs/screenshots/trofeo.png" alt="Trofeo theme" height="640">
  &nbsp;&nbsp;
  <img src="docs/screenshots/night-flight.png" alt="Night Flight theme" height="640">
</p>

The bundled `caelestia` (left) and `trofeo` (middle) themes, and the animated
`night-flight` theme (right), rendered by the native renderer in portrait
orientation with sample data. See [Bundled themes](#bundled-themes) and
[Night Flight](#night-flight).

## Features

- **Multi-device support** - Modular device profiles for different USB displays
- **Easy device contribution** - Interactive wizard to add support for new panels
- **Real-time monitoring** - CPU, GPU (NVIDIA/AMD), RAM, disk, network, hostname, and motherboard (fans, voltages, DIMM temperatures) stats
- **Media display modes** - Static images, animated GIFs, and a now-playing dashboard
- **Music dashboard** - Cover art, song metadata, progress waveform, and synchronized lyrics
- **Regional USB updates** - Sends only changed rectangles when the panel protocol supports it
- **Dynamic sensor config** - Enable/disable sensors and configure options at runtime
- **Bundled themes** - `caelestia` and `trofeo` ship inside the binary and install themselves on first use
- **Night Flight** - An animated 24 fps anime theme: two original characters with gestures and reactions, a homelab bot banner, AI usage rings with live tok/s per model, and running agents
- **Theme renderer selection** - Use Chrome-rendered web themes or low-overhead native JSON themes
- **Local Management Studio** - Visually arrange sensors, charts, images, fonts, and cropped video backgrounds
- **Web-based themes** - Create custom themes using React + TypeScript
- **TypeScript SDK** - React hooks for easy theme development with hot reload
- **Single-command dev** - One command starts everything for theme development
- **Headless rendering** - Auto-downloads Chrome for Testing to render themes
- **Cross-platform** - Works on Linux, macOS, and Windows
- **Autostart service** - Install as system service on all platforms
- **NixOS support** - Flake with module, udev rules, and systemd service

## Quick Start

### 1. Build

```bash
# Install Mage (recommended build tool)
go install github.com/magefile/mage@latest

# Build with Mage
mage build

# Or directly with Go
go build .

# Or with Nix
nix build
```

### 2. Select your display

```bash
./sensorpanel device list     # See available devices
./sensorpanel device select   # Interactive selection
```

### 3. Run the dashboard

```bash
# With built-in renderer
./sensorpanel run

# Play an animated GIF instead of sensor data
./sensorpanel run --gif /path/to/animation.gif

# URLs are also supported
./sensorpanel run --gif https://media.tenor.com/j8dwT9wdyc8AAAAi/evernight-anime.gif

# Display a static PNG, JPEG, or GIF from a file or URL
./sensorpanel run --image /path/to/wallpaper.png

# Display the active song with artwork, progress waveform, and synchronized lyrics
./sensorpanel run --music

# With sensor options
./sensorpanel run --opt disk.mounts=/,/home --opt network.interface=eth*

# Or create and use a custom theme
./sensorpanel theme create my-theme
./sensorpanel theme select my-theme
./sensorpanel run

# Force a renderer for the selected theme
./sensorpanel run --renderer native   # Native Go renderer, no Chrome
./sensorpanel run --renderer chrome   # Headless Chrome renderer

# While the native dashboard is running, open its local visual editor
./sensorpanel ui
```

### 4. (Optional) Install as autostart service

```bash
# Install to start on login
./sensorpanel service install --opt disk.mounts=/

# Start now
./sensorpanel service start

# Check status
./sensorpanel service status
```

## Supported Devices

SensorPanel uses a modular device profile system. Built-in profiles:

| Device | Resolution | Color Format | Notes |
|--------|------------|--------------|-------|
| QTKeJi/AIDA64 USB Display (AX206-style) | 480x320 | RGB565 BE | SCSI vendor commands, USB full speed, VID:PID `1908:0102` or `1908:0103` |
| Thermalright Trofeo Vision 9.16 LCD | 1920x462 | RGB888 -> JPEG | LY bulk protocol (USB high speed), VID:PID `0416:5408` |

A USB display that matches no profile is not rejected: SensorPanel falls back to
a generic profile (480x320, RGB565, the QTKeJi protocol, which many AX206-based
frames share). It may work, but is untested. Run `sensorpanel device list --all`
to see USB devices with bulk endpoints that are not recognised.

**Don't see your device?** Run `sensorpanel device create` to add support for it!

## Commands

### Run Dashboard

```bash
sensorpanel run [flags]

Flags:
  -i, --interval float    Update interval in seconds (default 1.0)
  -b, --brightness int    Backlight brightness 0-7 (default 7)
  -s, --sensors strings   Sensors to enable (e.g., cpu,memory,disk). Default: all
  -x, --exclude strings   Sensors to exclude (e.g., network,nvidia_gpu)
  -o, --opt strings       Sensor options (e.g., disk.mounts=/,/home)
      --orientation int   Display orientation in degrees: 0, 90, 180, 270
      --renderer string   Theme renderer: auto, native, or chrome (default auto)
      --target-fps float  Native animation target FPS (0 uses theme settings)
      --jpeg-quality int  LY JPEG quality 1-100 (0 uses theme settings)
      --jpeg-encoder      LY encoder: auto, stdlib, or turbo
      --management        Serve the local Management Studio (default true)
      --management-address string
                          Studio address (localhost only; default 127.0.0.1:19848)
      --gif string        Play an animated GIF file or URL instead of sensor data
      --image string      Display a PNG, JPEG, or GIF file or URL instead of sensor data
      --music             Show now-playing music dashboard instead of sensor data
```

Renderer mode only applies to normal themed sensor dashboards. GIF, image, and
music modes use their dedicated render paths. `auto` selects `native` when the
selected theme has `native.theme.json`; otherwise it uses the existing Chrome
renderer.

### Management Studio

Native themes can be created and edited without writing JSON. Start a native
dashboard and open the embedded, localhost-only editor:

```bash
sensorpanel run --renderer native
sensorpanel ui
```

The Studio provides a fixed-pixel free canvas, live sensor bindings, bars,
gauges and history charts, static image/image-widget support, custom fonts,
video or image crop/trim processing through FFmpeg, native PNG preview,
undo/redo, layer controls, proportional canvas resizing, theme ZIP
import/export, and controlled hot Apply. Draft edits do not affect the physical
panel until **Apply to panel** is selected.

Legacy Trofeo V1 themes are read-only in Studio. Cloning one creates a separate
pixel-equivalent V2 copy with editable layers and copied assets, leaving the
known-good V1 definition untouched. **Native preview** is authoritative when
the interactive browser canvas differs due to browser font rasterization.

Uploaded media stays inside the selected theme. Videos are cropped and
pre-rendered to exact panel-sized JPEG frames; FFmpeg runs as one low-priority,
two-thread job to avoid disrupting the desktop. The server accepts only
localhost addresses and mutation requests require the browser session token.
See [Management Studio](docs/management-studio.md) for the full workflow.

The music dashboard currently supports Linux MPRIS players such as Spotify,
VLC, and compatible browser players. It requires `playerctl`. Synchronized
lyrics are loaded from LRCLIB when available.
Lyrics are cached locally for faster reuse and fewer network requests.

See [Media and Music Modes](docs/media-modes.md) for format support, layout
behavior, requirements, lyrics behavior, and service setup.

### External data (alerts, events, custom values)

Other programs can push values, events, and alerts to the running dashboard;
themes bind to them through the `external` provider (see
[Creating Themes](docs/creating-themes.md#external-data-and-activity)).

```bash
sensorpanel external push data.json   # or "-" for stdin
sensorpanel external show
sensorpanel external clear <source>
```

The commands talk to the management API (`--address`, default
`127.0.0.1:19848`). `GET /api/v1/external` returns the merged state;
`POST` and `DELETE` need the `X-SensorPanel-Token` header from
`GET /api/v1/session`.

```
POST   /api/v1/external            push (body below, max 1 MiB)
GET    /api/v1/external            current state
DELETE /api/v1/external?source=ID  remove a source's values, alerts and events
```

```json
{
  "source": "home",
  "ttl_seconds": 180,
  "values": { "temp": 21.5, "mode": "away", "door_open": true, "gone": null },
  "events": [{ "id": "e1", "at": "2026-01-02T15:04:05Z", "text": "Door opened", "detail": "Back door, kitchen side", "kind": "info" }],
  "alerts": [{ "id": "a1", "title": "Leak", "detail": "Kitchen", "kind": "warning", "priority": 5 }]
}
```

- `source` is 1-64 characters of `A-Za-z0-9._-`. `ttl_seconds` defaults to 180
  (maximum 7 days); values and alerts expire after it, events live 24 h.
- `values` replaces that source's earlier values (numbers, strings, booleans;
  `null` drops a key). A push without `values` keeps them. Across sources the
  latest push wins on a key.
- `events` are merged by `id`, newest first, kept 24 h, at most 200. `text` is
  a short label and the optional `detail` (up to 1024 bytes) the subject; themes
  read them as `event1_text` and `event1_detail`.
- `alerts` replaces that source's alerts when present (even `[]`); omit it to
  keep them. They sort by `priority`, then newest.
- State is stored in `$XDG_STATE_HOME/sensorpanel/external.json` (mode 0600).

### Sensor Options

Configure sensor behavior with `--opt` flags or in config.json:

Options live under the `sensor_options` key of `config.json`:

```json
{
  "sensor_options": {
    "disk.mounts": ["/", "/home"],
    "disk.labels": {"/": "Root", "/home": "Home"},
    "network.interface": "eth*"
  }
}
```

```bash
# Show available sensor options
sensorpanel sensor opts

# Examples
sensorpanel run --opt disk.mounts=/,/home --opt network.interface=eth*
```

| Option | Type | Description |
|--------|------|-------------|
| `disk.mounts` | `[]string` | Disk mount points to monitor (default `/`) |
| `disk.labels` | `map[string]string` | Display labels for mount points, set in `config.json` only: `"disk.labels": {"/": "Root", "/home": "Home"}` |
| `network.interface` | `string` | Network interface filter (supports `*` wildcard) |
| `nvidia_gpu.smi_path` | `string` | Custom path to the `nvidia-smi` binary, used only when NVML is unavailable |

### Device Management

```bash
sensorpanel device list      # List connected USB displays
sensorpanel device list -a   # Also list other USB devices with bulk endpoints
sensorpanel device select    # Interactive device selection
sensorpanel device select 1  # Select entry 1 of the list
sensorpanel device info      # Show current device and profile info
sensorpanel device create    # Generate code for new device support
sensorpanel device reset     # Reset to defaults
```

### Theme Management

```bash
sensorpanel theme list              # List installed and bundled themes
sensorpanel theme create <name>     # Create from React+TypeScript template
sensorpanel theme select <name>     # Set active theme
sensorpanel theme dev [name]        # Start dev server with hot reload
sensorpanel theme build [name]      # Build theme for production
sensorpanel theme preview [name]    # Open a web theme's dist/ in the browser (mock data)
sensorpanel theme snapshot-native [name] -o out.png  # Render a native theme to PNG with live sensor data
sensorpanel theme snapshot-native [name] -o out.png --idle --external push.json --data data.json --time 2026-01-02T15:04:05Z --demo-history
                                    # Idle (sleep) screen, pushed data, canned sensor values, fixed clock, synthetic history
sensorpanel theme snapshot-native [name] -o out.png --clip wave --clip-frame 24  # One frame of a clip; --talking for the talk track
sensorpanel theme variant [theme] [name]  # List a theme's art variants, or choose one
sensorpanel theme delete <name>     # Remove theme
sensorpanel theme path              # Show themes directory
sensorpanel theme sdk update [name] # Update SDK in existing theme
sensorpanel theme browser install   # Download Chrome for Testing
sensorpanel theme browser status    # Check browser availability
sensorpanel theme browser remove    # Remove cached browser
sensorpanel ui                      # Open the running native Management Studio
```

#### Night Flight

`themes/night-flight` is an animated 24 fps anime theme for the Trofeo panel in
portrait orientation. It is not bundled (its art is about 110 MB): copy it into
the themes directory and select it.

<p align="center">
  <img src="docs/screenshots/night-flight-bot-aviator.webp" alt="Aviator reacting to the Homelab Bot banner" width="300">
  &nbsp;&nbsp;
  <img src="docs/screenshots/night-flight-bot-wanderer.webp" alt="Wanderer reacting to the Homelab Bot banner" width="300">
</p>

The character reacts to the bot's state: a nod for all OK, a touch of her headset
or visor while it works, a wave when it needs you, a start at a problem, and she
talks while a reaction line shows. Recorded with `theme snapshot-native` and
made-up messages.

- **Two original characters**, Aviator (default) and Wanderer. Switch with
  `sensorpanel theme variant night-flight wanderer` (`... aviator` to go back); a
  running dashboard changes at once, and the choice is remembered per theme.
- **Gestures and reactions**: she blinks, glances and stretches on her own, plays
  any of 13 clips when a pushed `react` value changes, talks while `talking` is
  true, and waves when you come back.
- **Homelab Bot banner**: a status pill (all OK, working, needs you, problems), the
  bot's latest line and four status chips, all pushed by your own feeder.
- **AI USAGE**: Claude and Codex usage rings with a pace tick and one arc per Codex
  account, total tok/s, and your top 5 models with a live sparkline each.
- **AGENTS**: running agent threads with their status and subagent count, then
  the latest finished ones.
- **Sleep screen**: the same dashboard in moonlight grey while she sleeps,
  breathing, with drifting Z's and a glowing moon.

[docs/night-flight.md](docs/night-flight.md) lists every value the theme reads,
with a push example and how to render the art.

#### Bundled themes

`caelestia` and `trofeo` are embedded in the binary. The first time one is
selected or loaded (`theme select`, `run`, `theme snapshot-native`, ...) it is
copied into the themes directory (`sensorpanel theme path`); a theme that is
already installed is never overwritten. `theme list` shows bundled themes that
are not installed yet, so a fresh install needs no extra step:

```bash
sensorpanel theme list
sensorpanel theme select trofeo
sensorpanel run --orientation 90 --renderer native
```

Both are native themes for the 1920x462 Trofeo panel in portrait orientation
(462x1920 canvas, so use `--orientation 90`). `trofeo` also ships a web build.
The `neonpulse` theme in the repository is not bundled: it is a web theme whose
`dist/` is gitignored, so it needs `npm install && npm run build` in
`themes/neonpulse`.

Trofeo's looping video background is not part of the repository (the frames are
gitignored). Without them the theme logs one warning and renders its plain
dark background, which is what the screenshot above shows. Add your own frames
with Management Studio or by placing `frame_%04d.jpg` files in the theme's
`assets/background/` directory.

### Panel Control

```bash
sensorpanel panel status       # Check if panel is connected
sensorpanel panel test         # Display test pattern
sensorpanel panel on           # Turn backlight on
sensorpanel panel off          # Turn backlight off
sensorpanel panel brightness 5 # Set brightness (0-7)
```

### Sensor Management

```bash
sensorpanel sensor list              # List all registered sensors
sensorpanel sensor list -a           # List only available sensors on this system
sensorpanel sensor read              # Read current values from all sensors
sensorpanel sensor read cpu memory   # Read only some sensors
sensorpanel sensor read --json       # Output as JSON
sensorpanel sensor opts              # List available sensor options
sensorpanel sensor types             # Generate TypeScript types for all sensors
sensorpanel sensor types -o types.ts # Output to file
sensorpanel sensor create            # Interactive wizard to create a new sensor
```

### Service Management (Autostart)

```bash
sensorpanel service install          # Install as autostart service
sensorpanel service install --opt disk.mounts=/  # With sensor options
sensorpanel service install --music  # Start in now-playing mode
sensorpanel service install --gif https://example.com/animation.gif
sensorpanel service install --image /path/to/wallpaper.png
sensorpanel service install --renderer native --orientation 90
sensorpanel service uninstall        # Remove autostart service
sensorpanel service start            # Start the service now
sensorpanel service stop             # Stop the service
sensorpanel service status           # Show service status
sensorpanel service logs             # View service logs
sensorpanel service logs -n 100      # Show the last 100 lines
sensorpanel service logs -f          # Follow logs in real-time
```

Cross-platform support:
- **Linux**: systemd user service (`~/.config/systemd/user/`)
- **macOS**: launchd LaunchAgent (`~/Library/LaunchAgents/`)
- **Windows**: Startup folder + Registry

Re-running `service install` updates the existing service definition. Stop and
start the service afterward to apply the new command line.

### Other Commands

```bash
sensorpanel benchmark                                      # Measure full-frame FPS
sensorpanel benchmark --region-width 64 --region-height 32 # Measure regional FPS
sensorpanel benchmark --animation --target-fps 60          # Test moving regional updates
sensorpanel benchmark --native-theme trofeo --orientation 90 --duration 30s # Measure actual Trofeo theme FPS
sensorpanel benchmark --native-theme trofeo --orientation 90 --mode idle --duration 60s
sensorpanel benchmark --native-theme trofeo --orientation 90 --json
sensorpanel benchmark --native-theme trofeo --cpu-profile /tmp/sensorpanel.cpu
sensorpanel prune --dry-run    # Show what would be removed
sensorpanel prune              # Remove config and cache (keeps themes)
sensorpanel prune --all        # Also remove themes
sensorpanel completion bash    # Shell completion script (bash, zsh, fish, powershell)
```

### Rendering performance

SensorPanel automatically uses regional updates for run modes when the selected
USB display supports rectangular writes. The first frame is sent as a full
frame. Later frames are compared against the previous RGB565 buffer, unchanged
frames are skipped, and changed pixels are grouped into cost-aware rectangular
updates. If a regional write fails, SensorPanel falls back to full-frame writes.
QDtech panels always get full frames, as they are reported to hang on regional
writes.

Regional updates help most when the layout is mostly static and only small
areas change, such as numeric sensor values, playback progress, or a clock.
They help least when large parts of the screen change every frame, such as
full-screen GIF/video-style animation, large gradients, or moving backgrounds.

The benchmark command can measure the real device instead of relying on theory:

```bash
# Full-frame transfer speed
sensorpanel benchmark

# Raw rectangular write speed for a centered 64x32 area
sensorpanel benchmark --region-width 64 --region-height 32 --frames 100

# End-to-end dirty-region animation test
sensorpanel benchmark --animation --region-width 64 --region-height 32 --target-fps 60
```

On USB full-speed panels such as the QTKeJi/AIDA64 480×320 display, small
regions can update much faster than full frames, but large full-screen changes
are still limited by USB bandwidth and the panel's update behavior.

Thermalright Trofeo Vision 9.16 LCD devices use a different path: SensorPanel
renders a 1920×462 framebuffer, JPEG-encodes it, and sends it over the LY bulk
protocol as a full frame. This panel does not support regional RGB565 updates,
so pixel-diff rendering cannot reduce work while a full-screen video is active.
The native path uses a wire-oriented framebuffer: source JPEGs are rotated once
into the SensorPanel cache (losslessly in TurboJPEG builds), decoded directly
into a reusable physical canvas, and overlaid without rotating the complete
frame again.
Compressed source frames, decoded buffers, JPEG encoder state, LY packets, and
ACK buffers are reused. Linux builds use libjpeg-turbo when compiled with
`-tags turbojpeg`.

For the Trofeo display, use the bundled `trofeo` theme. It includes both a web
theme and a native JSON theme. The default `auto` renderer selects native mode
to avoid running Chrome:

```bash
sensorpanel theme select trofeo
sensorpanel run --orientation 90 --renderer native
# Temporary overrides are available:
sensorpanel run --orientation 90 --renderer native --target-fps 12 --jpeg-quality 80
```

The `balanced` performance profile defaults to 8 FPS and JPEG quality 78 (`power-saver`
is 6 FPS, `smooth` 12 FPS); a theme may override these. The bundled Trofeo theme
sets `active_fps: 24` and quality 68 for its video background. The panel itself
tops out at about 24 FPS: its firmware acknowledges frames roughly every 41 ms
regardless of JPEG size, so higher targets only waste CPU.

The bundled `caelestia` theme can follow Caelestia Shell's current Material
palette and wallpaper. Its palette map assigns every theme colour to a
Caelestia scheme role, including translucent surfaces. Run the sync directly,
or use it as Caelestia's post-hook (`theme.postHook` in
`~/.config/caelestia/config.json` since CLI 2.0, which runs it for scheme and
wallpaper changes). Out of the box the
theme uses a plain dark gradient as its wallpaper; the sync replaces it with
yours in the installed copy only, never in the repository:

```bash
./scripts/sync-caelestia-theme
```

The script reads `~/.local/state/caelestia/scheme.json` and the current
wallpaper, generates an optimized 462×1920 runtime theme, and hot-reloads the
native renderer through the local Management Studio API. An already matching
theme is left untouched, and an unavailable API falls back to restarting the
active systemd user service.

The bundled Trofeo theme adapts to desktop activity on Linux: it uses 24 FPS
while you are active, then changes to a monochrome, video-free dashboard after
20 seconds of inactivity. The monochrome frame is redrawn only when a displayed
value or the minute changes, while its cached pixels are resent once per second
to prevent the panel firmware from restoring the Thermalright splash screen.
One epoll watcher reads meaningful keyboard/mouse events and falls back to the
active cadence when the user cannot read `/dev/input`.

The native renderer also caches static V2 layers (see
[Native renderer performance](docs/performance.md)). Static native scenes are automatically capped to the sensor sampling cadence.
They are not repeatedly rendered at animation FPS when their pixels have not
changed.

Sensor collection is also adaptive. CPU/GPU/network values update once per
second while active and every five seconds while idle; disk, motherboard, and
DIMM values use slower cadences. Hardware discovery and static sysfs metadata
are cached. NVIDIA data uses NVML directly (loaded at runtime with `dlopen`, so no CUDA
install is required to build) when available and starts `nvidia-smi` only as a
fallback.

On Arch Linux, install `libjpeg-turbo` and build the accelerated binary with:

```bash
go build -tags turbojpeg -o sensorpanel .
```

The physical benchmark reports process CPU, delivered FPS, heap use, and
per-stage average/p95 timings. `--cpu-profile` and `--heap-profile` produce
standard Go pprof files. See [Native renderer performance](docs/performance.md)
for the benchmark procedure and pipeline details.

## Adding Device Support

Got a USB display that isn't supported yet? Adding support is easy:

```bash
# Run the interactive wizard
./sensorpanel device create
```

This prompts you for:
- Device name and ID
- USB Vendor ID and Product ID
- Display resolution
- Color format (RGB565/RGB888) and byte order
- Backlight levels

It generates a skeleton Go file in `pkg/device/` that you can customize.

See [docs/adding-devices.md](docs/adding-devices.md) for detailed protocol research tips.

## Adding Custom Sensors

SensorPanel uses a modular sensor provider system. Each sensor is a Go provider that implements the `sensors.Provider` interface.

### Built-in Sensors

| Sensor | Platforms | Description |
|--------|-----------|-------------|
| `cpu` | Linux, macOS, Windows | CPU load, temperature, frequency |
| `memory` | Linux, macOS, Windows | RAM usage |
| `disk` | Linux, macOS, Windows | Disk usage per mount point |
| `network` | Linux, macOS, Windows | Network interface throughput |
| `hostname` | Linux, macOS, Windows | System hostname |
| `motherboard` | Linux | Fan speeds, CPU voltage, DIMM temperatures (hwmon) |
| `nvidia_gpu` | Linux | NVIDIA GPU via NVML, with an `nvidia-smi` fallback |
| `amd_gpu` | Linux | AMD GPU via sysfs |

Run `sensorpanel sensor list -a` to see which are available on your machine and
`sensorpanel sensor read` to see their current values.

### Create a Custom Sensor

```bash
# Run the interactive wizard
./sensorpanel sensor create
```

This prompts you for:
- Sensor ID and name
- Target platform (Linux, macOS, Windows, or all)
- Category (system, gpu, storage, network, power)
- Field definitions with types and units

It generates a skeleton Go file in `pkg/sensors/` that you can customize.

### Adding Platform-Specific Implementations

If a sensor already exists but only for certain platforms, running `sensor create` with the same ID will prompt you to add an implementation for a different platform:

```bash
./sensorpanel sensor create
Sensor ID: cpu
Sensor 'cpu' already exists for platforms: linux
Which platform would you like to add?
  1. linux
  2. darwin (macOS)
  3. windows
```

### Update TypeScript Types

After adding or modifying sensors, regenerate the TypeScript types for themes:

```bash
./sensorpanel sensor types -o path/to/theme/lib/sensorpanel/types.ts
```

## Theme Development

Web themes are React + TypeScript applications that receive sensor data via WebSocket. A bundled SDK provides React hooks for easy integration. (Native themes are JSON files, see [docs/creating-themes.md](docs/creating-themes.md).)

### Create a theme

```bash
sensorpanel theme create my-theme
```

### Development workflow (single command!)

```bash
# Start everything with one command:
sensorpanel theme dev my-theme

# With sensor options:
sensorpanel theme dev my-theme --opt disk.mounts=/ --opt network.interface=eth*

# This automatically:
# - Detects your package manager (npm/yarn/pnpm/bun)
# - Installs dependencies if needed
# - Starts WebSocket sensor server (port 19847)
# - Starts Vite dev server with HMR (port 15173)
# - Opens your browser
```

### Using the SDK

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
      <p>CPU: {data.cpu?.load.toFixed(0)}%</p>
      <p>GPU: {gpu?.temperature?.toFixed(0) ?? "--"}°C</p>
      <p>RAM: {data.memory?.percent.toFixed(0)}%</p>
      <p>Host: {data.hostname?.hostname}</p>
    </div>
  );
}
```

### Build and use

```bash
sensorpanel theme build my-theme
sensorpanel theme select my-theme
sensorpanel run
```

See [docs/creating-themes.md](docs/creating-themes.md) for the full guide.

## NixOS Installation

### Add to your flake.nix

```nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    sensorpanel.url = "github:oae/sensorpanel";
  };

  outputs = { self, nixpkgs, sensorpanel, ... }: {
    nixosConfigurations.yourhostname = nixpkgs.lib.nixosSystem {
      system = "x86_64-linux";
      modules = [
        ./configuration.nix
        sensorpanel.nixosModules.default
        {
          services.sensorpanel = {
            enable = true;
            interval = 1.0;
            brightness = 7;
            theme = "my-theme";  # or null for built-in renderer
          };
        }
      ];
    };
  };
}
```

### Module options

All options live under `services.sensorpanel`:

```nix
services.sensorpanel = {
  enable = true;
  package = ...;          # Defaults to this flake's sensorpanel package
  interval = 1.0;         # Update interval in seconds
  brightness = 7;         # Backlight brightness (0-7)
  theme = null;           # Theme name or null for the built-in renderer
  renderer = "auto";      # auto, native, or chrome
  orientation = null;     # null (use the saved config, default 0) or 0, 90, 180, 270
  extraArgs = [ ];        # Extra arguments appended to `sensorpanel run`
  diskMounts = [ "/" ];   # Disk mount points to monitor
  user = "sensorpanel";   # Service user
  group = "sensorpanel";  # Service group (for USB access)
};
```

For example, to drive a Trofeo panel in portrait orientation with an extra
sensor option:

```nix
services.sensorpanel = {
  enable = true;
  renderer = "native";
  orientation = 90;
  extraArgs = [ "--opt" "network.interface=eth*" ];
};
```

## File Locations

| Type | Path |
|------|------|
| Config | `~/.config/sensorpanel/config.json` |
| Themes | `~/.local/share/sensorpanel/themes/` |
| Browser cache | `~/.cache/sensorpanel/browser/` |

## Architecture

### Device Profiles

Each USB display is supported via a device profile that implements:

```go
type DeviceProfile interface {
    ID() string                              // "qtkeji", "my-device"
    Name() string                            // Human-readable name
    Description() string
    Matches(vendorID, productID uint16) bool // USB device matching
    VendorIDs() []uint16
    ProductIDs() []uint16
    Width() int                              // Display width
    Height() int                             // Display height
    ColorFormat() ColorFormat                // RGB565 or RGB888
    ByteOrder() ByteOrder                    // BigEndian or LittleEndian
    BufferSize() int                         // Frame buffer size in bytes
    MaxBrightness() int                      // 0 = no backlight control
    ProtocolType() ProtocolType              // e.g. SCSI vendor or LY bulk
    BlitCommand(x, y, w, h, dataLen int) []byte
    BacklightCommand(level int) []byte
    ParseResponse(data []byte) error
    ConvertImage(img image.Image) []byte     // Convert to device format
}
```

The full interface is in `pkg/device/profile.go`. Profiles are registered in
`pkg/device/registry.go`; a device with no matching profile gets a generic one.

### Sensor Sources (Linux)

| Metric | Source |
|--------|--------|
| CPU Load | `/proc/stat` |
| CPU Temp | `/sys/class/hwmon/*/temp*_input` |
| CPU Freq | `/sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq` |
| GPU (NVIDIA) | NVML (`libnvidia-ml`, loaded at runtime), `nvidia-smi` as fallback |
| GPU (AMD) | `/sys/class/drm/card*/device/` |
| RAM | `/proc/meminfo` |
| Disk | `syscall.Statfs` |
| Network | `/proc/net/dev` |
| Motherboard | hwmon (`/sys/class/hwmon/`): fan, voltage, and DIMM temperature inputs |
| Hostname | `os.Hostname()` |

## Troubleshooting

### Device not found

```bash
# List USB devices
lsusb

# Check if sensorpanel detects it
./sensorpanel device list
```

If your device shows in `lsusb` but not in sensorpanel, it may need a new device profile. Run `sensorpanel device create` to add support.

### Permission denied

Create a udev rule for your device:

```bash
# Replace XXXX and YYYY with your device's VID and PID
sudo tee /etc/udev/rules.d/99-sensorpanel.rules << EOF
SUBSYSTEM=="usb", ATTR{idVendor}=="XXXX", ATTR{idProduct}=="YYYY", MODE="0666"
EOF

sudo udevadm control --reload-rules
sudo udevadm trigger
```

On NixOS with the module, udev rules are set up automatically for known devices.

### Theme not rendering

```bash
# Check if browser is installed
sensorpanel theme browser status

# Install browser if needed
sensorpanel theme browser install

# Check theme is built
ls ~/.local/share/sensorpanel/themes/my-theme/dist/
```

### No GPU stats

```bash
# NVIDIA: the driver's NVML library (libnvidia-ml.so.1) must be loadable;
# nvidia-smi is used as a fallback. Check that it works
nvidia-smi

# AMD: Check sysfs
ls /sys/class/drm/card*/device/gpu_busy_percent
```

## Development with Mage

SensorPanel uses [Mage](https://magefile.org/) as its build tool. Install it with:

```bash
go install github.com/magefile/mage@latest
```

### Available Targets

```bash
mage -l              # List all targets

mage build           # Build for current platform (default)
mage install         # Build and install to GOPATH/bin
mage test            # Run all tests
mage vet             # Run go vet
mage lint            # Run golangci-lint
mage check           # Run all checks (vet, test, lint)
mage clean           # Remove build artifacts
mage release         # Cross-compile for all platforms (dist/)
mage dev             # Build and run the dashboard
mage devTheme        # Build and start theme dev mode
```

## Testing

SensorPanel has unit tests across its core packages.

### Running Tests

```bash
# Run all tests
go test ./...

# Run with verbose output
go test -v ./...

# Run with race detector
go test -race ./...

# Run with coverage
go test -coverprofile=coverage.out ./...
go tool cover -func=coverage.out    # Summary by function
go tool cover -html=coverage.out    # Interactive HTML report
```

`coverage.out` is gitignored.

## Contributing

Contributions are welcome! See [CONTRIBUTING.md](CONTRIBUTING.md) for guidelines.

### Ways to contribute

- **Add device support** - Run `sensorpanel device create` and submit a PR
- **Create themes** - Share your themes with the community
- **Improve docs** - Help others get started
- **Fix bugs** - Check the issue tracker

## License

MIT License - See LICENSE file for details.
