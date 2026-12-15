// Package themes embeds the themes that ship with sensorpanel.
//
// Only files tracked in git are listed, with explicit patterns, so build
// output, node_modules and the gitignored trofeo video frames
// (trofeo/assets/background) never end up in the binary.
//
// neonpulse is not embedded: it is a web theme whose dist/ is gitignored, so it
// cannot run without an npm build. Use `sensorpanel theme create` for that.
package themes

import "embed"

// FS holds one top-level directory per bundled theme.
//
//go:embed caelestia/native.theme.json caelestia/package.json caelestia/caelestia-palette.json
//go:embed caelestia/assets/GoogleSansFlex.ttf caelestia/assets/LICENSE.GoogleSansFlex caelestia/assets/wallpaper.jpg
//go:embed trofeo/native.theme.json trofeo/package.json trofeo/package-lock.json trofeo/index.html
//go:embed trofeo/eslint.config.js trofeo/tsconfig.json trofeo/tsconfig.node.json trofeo/vite.config.ts trofeo/.gitignore
//go:embed trofeo/dist trofeo/src trofeo/lib
var FS embed.FS
