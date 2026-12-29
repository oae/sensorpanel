# Changelog

## [1.6.1](https://github.com/oae/sensorpanel/compare/v1.6.0...v1.6.1) (2026-12-29)


### Bug Fixes

* **themes:** follow Caelestia CLI 2.0 ([3cf2e4d](https://github.com/oae/sensorpanel/commit/3cf2e4d8a1524619e52429a1b363d5e226dd7e88))

## [1.6.0](https://github.com/oae/sensorpanel/compare/v1.5.1...v1.6.0) (2026-12-27)


### Features

* **studio:** remove processed media and cached frames that are no longer used ([5388e5c](https://github.com/oae/sensorpanel/commit/5388e5cb8162e3eec7e08ce3ef9698f12c903ea7))


### Performance Improvements

* **run:** collect garbage earlier with a native theme ([157ad06](https://github.com/oae/sensorpanel/commit/157ad062431c73130a782ba1e23a677914642a0c))

## [1.5.1](https://github.com/oae/sensorpanel/compare/v1.5.0...v1.5.1) (2026-12-27)


### Bug Fixes

* **panel:** send only full frames to QDtech panels ([b64e8eb](https://github.com/oae/sensorpanel/commit/b64e8eb4f71db0cadec87e1db6c45cdca98ed462)), closes [#5](https://github.com/oae/sensorpanel/issues/5)
* **panel:** send the command tag in the byte order AX206 panels expect ([6ead361](https://github.com/oae/sensorpanel/commit/6ead361b7c6302b5b57373d4a94d9012644a2341)), closes [#5](https://github.com/oae/sensorpanel/issues/5)

## [1.5.0](https://github.com/oae/sensorpanel/compare/v1.4.0...v1.5.0) (2026-12-20)


### Features

* **nativerender:** a sleep scene for idle mode ([b2ab888](https://github.com/oae/sensorpanel/commit/b2ab8887b3a91abeb9eb7bcabee972cd83c9c4d6))
* **nativerender:** add style.line_width for charts ([a198eab](https://github.com/oae/sensorpanel/commit/a198eabb9d159ca6b815b5b8e3203caf4ca7bd29))
* **nativerender:** add the ring widget, visible_if equals and binding.missing ([8845fb2](https://github.com/oae/sensorpanel/commit/8845fb2e4d4a81cb7d57f1ab00b0d8e63a2bb616))
* **nativerender:** set how opaque an area chart's fill is ([fe53744](https://github.com/oae/sensorpanel/commit/fe53744451e859d8880356089fc59147515886d7))
* **night-flight:** a breathing sleep screen in moonlight grey ([7f8925d](https://github.com/oae/sensorpanel/commit/7f8925dead9091524c7a653657283637ef1e124f))
* **night-flight:** add AI usage and the Homelab Bot banner ([fb9aec8](https://github.com/oae/sensorpanel/commit/fb9aec81f875a8351ebf4d20b9375ec9ba2cad43))
* **night-flight:** fill empty AGENTS rows with the latest finished threads ([78c8280](https://github.com/oae/sensorpanel/commit/78c8280caa2ada58f2c722668e2464dba06860da))
* **night-flight:** five model rows that follow the feeder's top models ([18ccfb8](https://github.com/oae/sensorpanel/commit/18ccfb8dcb2aa395733592fb5ef240c75573022e))
* **night-flight:** taller banner, smaller character, idle on the active frames ([d523013](https://github.com/oae/sensorpanel/commit/d52301335bcc9923a1e52c0a0c1a191fdefe6094))


### Bug Fixes

* **night-flight:** cut a banner pill or time that is too long ([6cce984](https://github.com/oae/sensorpanel/commit/6cce9842bc653373216f0fab68ce15a159bedd4b))
* **night-flight:** fit 100% CPU and GPU load in its box ([fe2b29d](https://github.com/oae/sensorpanel/commit/fe2b29d6840f4e3aa197570eb9c7d74fc78226d0))
* **night-flight:** give a finished agent row's status the subtitle's style ([3137d6f](https://github.com/oae/sensorpanel/commit/3137d6fc38bdd3a74e7643620f9496116b803023))
* **night-flight:** larger model row text ([5cee7ab](https://github.com/oae/sensorpanel/commit/5cee7ab5a6fb6e1b740470618da73dfd834a5a93))
* **night-flight:** make the model names readable ([a6cb5bf](https://github.com/oae/sensorpanel/commit/a6cb5bf421a79db74d1961131c1b4ea37c12f300))

## [1.4.0](https://github.com/oae/sensorpanel/compare/v1.3.0...v1.4.0) (2026-12-16)


### Features

* **cmd:** show clips on the panel and in native snapshots ([f985cc0](https://github.com/oae/sensorpanel/commit/f985cc0a5736391cf3ed2775eec7508b4e914803))
* **nativerender:** play gesture clips over the background loop ([f202669](https://github.com/oae/sensorpanel/commit/f202669398834b6420d7ff2c09da1e83c2fee746))
* **nativerender:** store clips as the tiles that differ from the loop ([d64319f](https://github.com/oae/sensorpanel/commit/d64319f58184d2008e3badbd0abd9ad9d1115c66))
* **night-flight:** add gesture and talking clips for both characters ([fe6f15b](https://github.com/oae/sensorpanel/commit/fe6f15bb75939f6a3db497d0279fc9ae03198f12))
* **night-flight:** add the Wanderer character as a variant ([3fdb863](https://github.com/oae/sensorpanel/commit/3fdb863b3e256ce9ba167912eb6e3d4468ed9ba9))
* **night-flight:** define when gestures, reactions and talking play ([bbe9131](https://github.com/oae/sensorpanel/commit/bbe9131f09ed8fc72455a140ed83b97678927eb0))
* **theme:** let a native theme offer art variants the user can choose ([242122c](https://github.com/oae/sensorpanel/commit/242122c82dff93fa8707e9ecc83e5c158aaf5a6f))


### Bug Fixes

* **theme:** reject rooted variant and clip paths on Windows too ([7bcf849](https://github.com/oae/sensorpanel/commit/7bcf8497d42237fe8e192b2d634eb1428df21183))

## [1.3.0](https://github.com/oae/sensorpanel/compare/v1.2.0...v1.3.0) (2026-12-15)


### Features

* **cli:** benchmark --settle runs a native theme unmeasured first ([4f0c3b7](https://github.com/oae/sensorpanel/commit/4f0c3b7103d18c83bf90c5b1f3b81822e9a184b2))
* **cli:** snapshot-native --live uses the dashboard's history and external data ([0973d36](https://github.com/oae/sensorpanel/commit/0973d365dad8af2bf9428f0d5e0c082ca7d916bb))
* **external:** add event detail and text ellipsis ([08db0f5](https://github.com/oae/sensorpanel/commit/08db0f56e4b5a2d37fb8a3682a1a9effd096141d))
* **jpegcodec:** splice baseline JPEG streams MCU by MCU ([6ff49f0](https://github.com/oae/sensorpanel/commit/6ff49f0ce8d3042822b6203c83264b47ba07d0bd))
* **native:** add external data, idle layouts and richer widgets ([c7eac0c](https://github.com/oae/sensorpanel/commit/c7eac0c964e59a3302cb0545e4f80ce225439b65))
* **nativerender:** add a marker tick to bar widgets ([aff5c16](https://github.com/oae/sensorpanel/commit/aff5c16aae2fae74dce78492cbddc247c3f688bf))
* **nativerender:** autoscale chart tops with auto_max, scale groups and a scale label ([3783e75](https://github.com/oae/sensorpanel/commit/3783e755e281c144b8d51455ec5097fc29b5347b))
* **nativerender:** smooth time-axis charts with smooth_seconds ([b9bb803](https://github.com/oae/sensorpanel/commit/b9bb80342ad2e0b5112877139f4b67c9a7a14948))
* **theme:** add the Night Flight anime theme ([64d6e44](https://github.com/oae/sensorpanel/commit/64d6e447c86ea900374b1792f118ff315afcda2e))
* **theme:** Night Flight active view shows a live AGENTS list instead of the event log ([d2b3aea](https://github.com/oae/sensorpanel/commit/d2b3aea083f9e0164fa9b52aeb015da5944f091a))
* **theme:** Night Flight agent rows show project and machine, status on the right ([b8e25fe](https://github.com/oae/sensorpanel/commit/b8e25fe1fa283820d5fbde58c49ddcdfa1dff51d))
* **theme:** Night Flight limits with remaining and pace tick, slimmer event log ([8fc2bb4](https://github.com/oae/sensorpanel/commit/8fc2bb48e8d583ae65ed55eeefbd8e8f0d38990d))
* **theme:** Night Flight load chart shows 30 minutes on an autoscaled axis ([e8f083e](https://github.com/oae/sensorpanel/commit/e8f083e66ad4f471abde6091b9bd2c97eb970d40))
* **theme:** readable two-line event log, Claude-only limits and show name ([56dec2f](https://github.com/oae/sensorpanel/commit/56dec2f3f643e7a00cb7e4829e6e2d410d203053))


### Bug Fixes

* **caelestia:** keep another active theme when syncing the wallpaper ([07686f8](https://github.com/oae/sensorpanel/commit/07686f8af171cf8bc5b5afcd6f35f8e6aa57b500))
* **nativerender:** let the frame cache return after it stepped aside ([4bc8b4a](https://github.com/oae/sensorpanel/commit/4bc8b4a7f9d877c1aa0a5a51dcdaddf4dc7f130f))
* **theme:** align the Night Flight limits reset label with the title ([d53bef7](https://github.com/oae/sensorpanel/commit/d53bef7d19f3957cd6b1ede3ae1f2172902d87c4))
* **theme:** give the Night Flight show name its own line in the footer ([5876fac](https://github.com/oae/sensorpanel/commit/5876fac2ccca02652b33d986f9d948d6acbb36c2))


### Performance Improvements

* **jpegcodec:** move spliced bits a word at a time ([ac43ae0](https://github.com/oae/sensorpanel/commit/ac43ae093e5a9670fc8e6e976cfa03d081c2c8f8))
* **nativerender:** build animated frames from the previous loop's JPEG data ([683395b](https://github.com/oae/sensorpanel/commit/683395b71f51b86db886828abc0d1a6ce67236b1))
* **nativerender:** halve the cost of redrawing the overlay ([a8456bb](https://github.com/oae/sensorpanel/commit/a8456bbe7662d65186a32e33e0d4fa5baf88a1be))
* **panel:** send an LY frame in one bulk transfer ([c269933](https://github.com/oae/sensorpanel/commit/c2699334994d0d9e48b5e4d9f377a76d0077409c))
* **sensors:** collect readings the theme does not show less often ([7d9bb15](https://github.com/oae/sensorpanel/commit/7d9bb158e7dd1011dcc4802cfbe38af0151a554d))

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
