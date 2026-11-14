# Windows test report

Investigation of the reported "poor performance" and "odd spacing" on Windows, at commit `70dbfd1`. Each claim cites a frame log, a profile, a screenshot in [`windows-test-report/`](windows-test-report/), or a code path. MyGo paths point into the module cache at `github.com/auron-labs/mygo@v0.9.1-0.20261112113719-ee608eca2b97`.

## Environment

| | |
|---|---|
| OS | Windows Server 2022 Standard, 10.0.20348 |
| Machine | Cloud Hypervisor VM, Intel Xeon Platinum 8559C, 8 logical CPUs |
| Session | Console session (not RDP) |
| GPU / driver | `dxdiag`: "IddSampleDriver Device" and "Microsoft Basic Display Driver" (display-only, WDDM 1.3, feature levels up to 12_1). MyGo's `internal/gpu/d3d11/device` test reports `software (WARP): false`, and every frame log line says "drawn on the GPU". MyGo never logged the WARP message (`internal/windows/compositor.go:102`). |
| Monitors | One monitor, 1600×1200 |
| Scaling tested | 100%. 125% and 150% applied live with `SystemParametersInfo(SPI_SETLOGICALDPIOVERRIDE)`. Also one cold start at 150%. |
| Toolchain | mise 2026.10.12, Go 1.27.3 windows/amd64, Bun 1.4.4. Comparison: WSL2 Ubuntu on the same host. |
| Fonts | Inter is **not** installed. DejaVu Sans is not installed either. |

Test data: a project with the fixture designs plus `internal/benchdoc` `MultiScreen` (40 screens, 9,360 nodes) and `ImageHeavy` (50 PNGs), about 40 MB. The app ran as the e2e build with `MYGO_FRAME_STATS=all MAQUETTE_PPROF=127.0.0.1:6060` and was driven through `mygo-automation`.

## Ranked issues

### 1. Editing a large design takes 150–300 ms per frame (Maquette, every platform)

| scenario (40-screen design) | frames | p50 | p95 | max | >16.7 ms | build p95 | paint p95 |
|---|---|---|---|---|---|---|---|
| drag a frame on the canvas | 242 | 147.6 | 295.2 | 844.5 | 239 | 261.2 | 30.0 |
| type in the inspector Name field | 39 | 168.1 | 185.1 | 194.9 | 39 | 170.5 | 16.1 |
| type in the Agent prompt (control) | 40 | 3.5 | 4.0 | 4.1 | 0 | 2.8 | 0.7 |
| scroll the Layers panel (control) | 90 | 2.7 | 3.5 | 4.3 | 0 | 1.9 | 0.7 |

Full table: [`frame-stats.md`](windows-test-report/frame-stats.md). The time is in **build**, which is Maquette's view code. Paint and present (MyGo/D3D11) stay small.

CPU profile of the drag (`go tool pprof -top`, cumulative): `editorApp.view` (`internal/editor/app.go:73`) ≈52%, inspector ≈25%, `canvas.scopedFindings` → `Session.CheckFindings` ≈24% (`internal/editor/design_check.go:16`, `internal/session/design_check.go:10`), of which `Document.CheckBindings` is ≈22%. Agent selection layout ≈18%, `Document.Layout` ≈16%, `mqt.MapVariableRefs` ≈10%, status-bar `BindingErrors` ≈9% (`internal/session/session.go:142`).

**Root cause:** every edit bumps the document revision. That clears the session caches for layout, binding errors and findings (`internal/session/session.go:96`). Then the next frame relays out the whole document and re-runs every design check, even though the edit touched one node.

**Not Windows-specific:** `mise run bench` on Windows and on WSL2 Linux, same host:

| benchmark | Windows ns/op | Linux ns/op |
|---|---|---|
| ViewFrame | 29,316,127 | 36,916,936 |
| Refresh/multi-screen | 31,965,186 | 32,946,371 |
| EditRefresh/multi-screen | 30,487,922 | 31,243,085 |
| ImageDecode/image-heavy | 659,938,500 | 698,775,952 |

**Proposal (not implemented):** make `CheckFindings` and `BindingErrors` cheap during a gesture. Options:

- compute them only when the checks section or status bar is visible
- defer them until the drag or typing burst ends
- revalidate only the subtree that changed

This changes how design checks update, so it needs a product decision. It is not a contained Windows fix.

### 2. Panning a zoomed-out large design misses 60 fps (Maquette, every platform)

| scenario | frames | p50 | p95 | max | >16.7 ms | paint p95 |
|---|---|---|---|---|---|---|
| sustained pan at 9% zoom | 560 | 24.2 | 31.0 | 37.7 | 548 | 24.8 |
| pan at 100% zoom | 480 | 13.4 | 17.0 | 21.4 | 31 | 13.7 |

**Root cause:** the scene cache key includes the pan offset, `sceneKey{gen, zoom, panX, panY}` (`internal/editor/scene_cache.go:38`). So every pan step redraws the whole visible scene through `render.DrawScaled`. At 9% zoom the whole 40-screen document is visible.

The pan profile (`pan2.cpu.pprof`, focused on `DrawScaled`) shows:

- `drawState.content` ≈38%
- `computeVisualBounds` ≈24%
- `Document.evalOwned` ≈19%
- `render.greekText` ≈9%

The comments in `scene_cache.go` explain why the cache does this: zoom is baked into the geometry so clips are not turned into CPU masks, and the scene is snapped to whole pixels. The same profile on Linux (`BenchmarkViewFrame`, raster backend) is no faster.

**Proposal:** cache a canvas larger than the viewport and translate it while panning. Or move the pan into the blit and redraw only the strip that comes into view. This is a design change to the renderer cache, so it is not attempted here.

No idle spinning: the dashboard drew 0 frames over 15 s idle.

### 3. Chrome text is garbled for a frame after the DPI changes (MyGo, Windows)

Changing scaling while the editor is open: 100→150% ([`editor-150.png`](windows-test-report/editor-150.png)) and 150→125% ([`editor-125-immediate.png`](windows-test-report/editor-125-immediate.png)). In both cases nearly all text in the app chrome came out as broken glyph fragments: the toolbar, layers, inspector and status bar. Canvas text, which goes through Maquette's scene-cache bitmap, was fine.

The next redraw fixed it: [`editor-150-after-redraw.png`](windows-test-report/editor-150-after-redraw.png), [`editor-125.png`](windows-test-report/editor-125.png). A cold start at 150% is crisp: [`dashboard-150-fresh.png`](windows-test-report/dashboard-150-fresh.png). Window placement on `WM_DPICHANGED` worked (`internal/windows/window.go:600` in MyGo).

**Likely cause (inferred, not traced):** the first frame at the new scale draws with glyph-atlas entries rasterised at the old scale (`internal/gpu/d3d11/d3d11.go:891`, `syncAtlas`). **Proposal:** report upstream to MyGo. Invalidate the glyph atlas and request a second frame on a DPI change. Maquette has nothing to change here.

This is the strongest candidate for "odd spacing/rendering" reports from people who move windows between monitors with different scaling. Moving between two physical monitors was not available here.

### 4. Inter is requested but missing, so the chrome falls back to Segoe UI (environment + Maquette)

The chrome asks for `Inter` in several places, for example `internal/editor/appearance.go:49` and `internal/editor/frame_label.go:16`. On a machine without Inter, MyGo's DirectWrite resolver falls back to Segoe UI (`internal/text/dwrite_windows.go:379` in MyGo). The dashboard says so: "Missing fonts: Inter, DejaVu Sans … fallbacks are shown instead" ([`dashboard-100.png`](windows-test-report/dashboard-100.png)).

The fallback has different metrics from what the layout was tuned with. Same `ui.Font{…}.Metrics()` probe on both platforms:

| request | Windows (DirectWrite → Segoe UI) | Linux (Pango → DejaVu Sans) |
|---|---|---|
| 11 px | 11.87 + 2.76 = 14.63 (1.330 em) | 11 + 3 = 14 (1.273 em) |
| 14 px | 15.11 + 3.51 = 18.62 (1.330 em) | 13 + 4 = 17 (1.214 em) |

Windows lines are 5–10% taller and use fractional metrics. Segoe UI is also wider than Inter. In the benchmark design this produces "Wrappi / ng label" breaks inside fixed-width cards ([`editor-screens-zoom100.png`](windows-test-report/editor-screens-zoom100.png)). At 100% the chrome had no clipping or overlap from this ([`editor-selected-100.png`](windows-test-report/editor-selected-100.png)).

**Proposal:** embed Inter (SIL OFL) and register it at startup so chrome metrics are the same on every OS. This changes the look on macOS and Linux too, so it needs a decision and is not implemented.

### 5. The test suite is not Windows-clean, and it overwrites the real app data (fixed in part)

`mise run test` before this change failed in `agent`, `appdata`, `cli` (build), `editor`, `libraries/seed` and `mcpserver`.

- **Fixed: tests wrote the user's real `%APPDATA%\maquette`.** The test task overrides `HOME`, but on Windows `os.UserConfigDir()` reads `%APPDATA%` (`internal/appdata/appdata.go:15`). After one test run, `projects.json` held a test temp dir (`TestImportTokensIntoANamedMode…`) and the app opened with "No projects yet" ([`dashboard-150-fresh.png`](windows-test-report/dashboard-150-fresh.png)). `.mise/tasks/test` now also points `APPDATA` and `LOCALAPPDATA` into the temporary home. Other platforms ignore these variables.
- **Fixed: every fixture comparison failed** with "mismatch against golden". The repo has no `.gitattributes`, so Git for Windows (`core.autocrlf=true`) checks the goldens out with CRLF line endings. `compare_test.go:184` compares them byte for byte against LF output. All 12 fixtures matched node for node once parsed. The same line-ending problem broke `TestEmbeddedStarterIsCurrent` and put CRLF into the `go:embed`'d starter library of Windows builds. A new `.gitattributes` pins `*.mqt` and `fixtures/golden/**` to LF.
- **Fixed: the rendered fixture comparison** then failed at pixel (29,12) on every fixture. The reference PNGs come from the Linux font stack, and the test already skipped macOS for that reason. It now skips every OS except Linux (`internal/editor/compare_test.go:190`).
- **Fixed: `internal/cli` tests did not build**, and `go vet` failed for the same reason: `syscall.Kill` in `cli_agent_test.go`. `TestAgentCommandInterruptKeepsAValidDesign` moved to `cli_agent_unix_test.go` (`//go:build !windows`).
- **Not fixed (reported):** these are test portability issues, not app defects.
  - `cli_install_test.go` needs symlinks, which need Developer Mode or admin rights on Windows.
  - `TestKeptSessionServesLaterTurnsWithoutHistory`, `TestSessionIsResumedByIDWhenNoLiveOneExists` and `TestSlides` fail TempDir cleanup because a file is still open. Windows cannot delete an open file.
  - `TestClaudeProviderIsOfferedInPlaceOfItsAdapters` fails in provider detection.
  - `mcpserver` `TestProjectFolderIsAskedOutsideGit` fails because the temp dir is under the user profile.
  - Once `internal/cli` builds, the `TestAgentCommand*` tests fail with "no supported local agents found". The fake `codex` that `installFakeCodex` puts on PATH is not runnable as a Windows executable.

### 6. Agent panel: the Aider ACP adapter fails to start (environment)

`agent: stopping Aider ACP: exit status 1`, `Cannot find module 'C:\Users\Administrator\mqproj\dist\index.js'`. `harness-detect` offers the adapter whenever `node` is on PATH, but then runs the relative path `dist/index.js` from the project folder. Detection should check that the adapter is actually built.

## Ruled out

- **Software rendering:** the device is hardware D3D11, not WARP, and frames are drawn on the GPU.
- **Uncached font lookup:** MyGo caches DirectWrite formats, faces and system-font existence, and the profiles show no font lookup.
- **Idle redraw loop:** none.
- **Fractional-DPI cache churn:** not seen at 100%, 125% or 150%.

## Before / after

| | before | after |
|---|---|---|
| `go test -run TestCompare ./internal/editor` | 12/12 fail | pass |
| `TestEmbeddedStarterIsCurrent` | fail | pass |
| `go vet ./...` | fails (`syscall.Kill` undefined) | passes |
| `mise run test` failing packages | agent, appdata, cli (build), editor, libraries/seed, mcpserver | agent, cli, editor (`TestSlides`, install), mcpserver: only the "not fixed" items above |
| real `%APPDATA%\maquette` touched by tests | yes | no (unchanged across the after run) |

App behaviour did not change, so the frame timings above stand as measured.

## Not tested

- Moving the window between monitors with different scaling (only one monitor).
- Window resize timing.
- Typing into a text layer on the canvas.
- Scrolling the Agent transcript (the agent failed to start).
- Menus and dialogs at 125% and 150%.
- Interaction with the image-heavy design beyond benchmarks.
- Heap profile analysis.
- Filesystem-watcher or Defender overhead.
- macOS.
