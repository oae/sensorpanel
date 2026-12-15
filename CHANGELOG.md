# Changelog

## [1.2.0](https://github.com/oae/sensorpanel/compare/v1.1.0...v1.2.0) (2026-12-15)


### Features

* add image, GIF, and music display modes ([7de9f78](https://github.com/oae/sensorpanel/commit/7de9f78c1063aef40c55f3d35d51976766a1c4b1))
* add native Trofeo renderer and adaptive power mode ([10b65a8](https://github.com/oae/sensorpanel/commit/10b65a8a36c4ed91b250d07f7677f998a927f2de))
* add regional display updates ([1a42bb6](https://github.com/oae/sensorpanel/commit/1a42bb6cd5bbc43872dae04a66998e748425ca36))
* **native:** add management studio and Caelestia theme ([86eaf01](https://github.com/oae/sensorpanel/commit/86eaf01818c6d0e1ae880c131824424643eb0fd4))
* **nix:** add orientation and extraArgs module options ([41e6a34](https://github.com/oae/sensorpanel/commit/41e6a34b617992c8fd972247af57708965d651db))
* sync Caelestia palette and wallpaper ([609a8a1](https://github.com/oae/sensorpanel/commit/609a8a191bf7283cb5f3637ed738c1faddff1d85))
* **theme:** ship caelestia and trofeo inside the binary ([3c7ec67](https://github.com/oae/sensorpanel/commit/3c7ec67e7e19f6d115c527088704d4146db8c7fa))


### Bug Fixes

* **activity:** handle input disconnects and KVM hotplug ([c1d9586](https://github.com/oae/sensorpanel/commit/c1d958654032f2529c1a4093e1f5c8699425f1f6))
* **ci:** repair Windows toolchain and migrate lint action to v2 ([1c0f503](https://github.com/oae/sensorpanel/commit/1c0f5033b490da34ea2b9a2e8bd56276bb526498))
* match benchmark data to the collector and correct NVIDIA comments ([e1b6235](https://github.com/oae/sensorpanel/commit/e1b6235648e655f31d69cde95f342398ab35b228))
* **native:** fall back to the static background when video frames are missing ([65c34a1](https://github.com/oae/sensorpanel/commit/65c34a105bb36f22a6b94dc4a273ee541e4014b7))
* **native:** load theme assets in benchmark and snapshot ([cdd182b](https://github.com/oae/sensorpanel/commit/cdd182b28d93f3f634cd10752521b819e6337018))
* **native:** preserve frame cadence during input activity ([8865dcc](https://github.com/oae/sensorpanel/commit/8865dcc22db38b8e34554225f993092857965a86))
* **theme:** replace Caelestia's wallpaper with a plain gradient ([b69e11f](https://github.com/oae/sensorpanel/commit/b69e11f2489393c819c97b45281ae3bdf67c6e13))


### Performance Improvements

* **native:** cache static V2 layers and fix wallpaper orientation ([4f47b0e](https://github.com/oae/sensorpanel/commit/4f47b0eaf3f6754a41ecb25e9b8c0c73f3c6f48b))
* optimize native renderer and idle mode ([49f091c](https://github.com/oae/sensorpanel/commit/49f091c92b4768bc089df58ba2f8f7603b2e815e))

## [1.1.0](https://github.com/oae/sensorpanel/compare/v1.0.2...v1.1.0) (2026-01-31)


### Features

* add NeonPulse theme and DIMM temperature sensors ([413177d](https://github.com/oae/sensorpanel/commit/413177df499eb1f26a86a758a9856211b7bc7dd0))
* **sensors:** add new sensors and enhanced sensor fields ([6c82d8d](https://github.com/oae/sensorpanel/commit/6c82d8deec7ecf2bc42ca32df0b9b00ccc91a4c9))
* update dashboard preview image ([1ccebfb](https://github.com/oae/sensorpanel/commit/1ccebfb62102fd7e24c60fc207f16a83d5e17fc7))
* update theme name from aida64-replica to NeonPulse in HTML and package-lock ([a792ea6](https://github.com/oae/sensorpanel/commit/a792ea648965ca6ada3a4e05fdd54b6fa669f321))


### Bug Fixes

* update README badges to correct repo path ([8b8b121](https://github.com/oae/sensorpanel/commit/8b8b12171e168d1e4be389729e01af2f7c13d45a))

## [1.0.2](https://github.com/oae/sensorpanel/compare/v1.0.1...v1.0.2) (2026-01-31)


### Bug Fixes

* **ci:** use macos-15-intel for x86_64 builds ([f051002](https://github.com/oae/sensorpanel/commit/f0510028d3dd55f6340c38f16e7d58eab9d604bc))

## [1.0.1](https://github.com/oae/sensorpanel/compare/v1.0.0...v1.0.1) (2026-01-31)


### Bug Fixes

* **ci:** use native runners for cross-platform builds ([8df2e64](https://github.com/oae/sensorpanel/commit/8df2e6418efe92aa8fb58b9d9a804484ac6946c7))

## 1.0.0 (2026-01-31)


### ⚠ BREAKING CHANGES

* Python implementation removed

### Features

* add cross-platform service management ([d06dc2d](https://github.com/oae/sensorpanel/commit/d06dc2ddb3294301c8e1c87c3898ec82b761a745))
* add device profiles and theme dev tools ([089d658](https://github.com/oae/sensorpanel/commit/089d65894d04dbead2dd9f9ed113b82a81e193f0))
* **cli:** add prune command for cleanup ([fb4a108](https://github.com/oae/sensorpanel/commit/fb4a108a143b235402458df406e951afdea8ef2f))
* initial Python implementation with NixOS flake ([01e618d](https://github.com/oae/sensorpanel/commit/01e618d9a102d75944eb185566babe433008c815))
* rewrite core in Go with modular architecture ([f57a42f](https://github.com/oae/sensorpanel/commit/f57a42f45cd147db07521921339a803edbe02666))
* **sensors:** add modular provider system ([a082ac6](https://github.com/oae/sensorpanel/commit/a082ac686bc6211f32cdaf558c38e8c75131491d))


### Bug Fixes

* add linux build tag to config tests ([ee21d06](https://github.com/oae/sensorpanel/commit/ee21d06657847ddb326a7f07bf919b4a74d9e5de))
* cross-platform test compatibility ([001716a](https://github.com/oae/sensorpanel/commit/001716a371de165ebe7982136ee6fcd30f5ac78f))
* respect XDG_DATA_HOME on macOS for testing ([e6362f8](https://github.com/oae/sensorpanel/commit/e6362f8eca4fa78d578787e9eb0557b4e23eee5b))
* **service:** use graphical-session.target for Linux autostart ([10077b3](https://github.com/oae/sensorpanel/commit/10077b3d0c471a8ceb7e86d9bd5b99b5048b805a))


### Code Refactoring

* migrate from Python to Go ([1f0263b](https://github.com/oae/sensorpanel/commit/1f0263bc3ab5cec7018bc95e856852a060ad811a))
