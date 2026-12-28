# Agent guidance

## Mission

Blueline is a local, native design editor where LLM agents and people design app mockups together inside a project folder.

- **Agents design projects, not just documents.** An agent can create, revise and organise several mockup files in a project's `.blueline/` directory, inspect its own output, and leave every change reviewable and undoable.
- **The design system is the source of truth.** A project's `.lib.ble` design system holds tokens, modes, text styles, components and usage guidance. Mockups bind to it instead of copying values, so editing the system updates every mockup that uses it.
- **Its own format.** Designs are `.ble` files (JSON, format version 1), design systems are `.lib.ble` and art files (logos and illustrations) are `.art.ble`. Blueline writes only `.ble` and can import pen.dev `.pen` v2.22 files into a project as `.ble`. Blueline-specific data lives under the `blueline` key. Hosted services (accounts, sharing, web app) are out of scope unless requested.
- **Local and provider-neutral.** Use agents the user already has installed. Project files stay in the project folder.

## Conventions

- Keep application Go code under `cmd/` or `internal/`. Use `pkg/` only for an intentionally supported public package.
- Use the vocabulary and decisions in `GLOSSARY.md` and `docs/adr/` when present; see [domain documentation conventions](docs/agents/domain.md). Their absence is normal.
- If a `.codegraph/` index exists, use CodeGraph before text searches to locate or understand code. Do not create an index automatically.

## Where shared capabilities live

Reach for these before writing an equivalent. The lint rules in `.golangci.yml` and `.golangci/rules.go` reject many of the hand-rolled forms.

| Capability | Use |
|---|---|
| Per-user folders (config, cache, history, locks, conversations, runtime) and per-path folder names | `internal/appdata` (`Dir`, `CacheDir`, `HistoryDir`, `LocksDir`, `ConversationsDir`, `RuntimeDir`, `PathKey`) |
| Design, design-system and art file names, the `.blueline` folder, one-segment names, path identity | `internal/docpath` (`DocumentExt`, `LibraryExt`, `ArtExt`, `DesignDirName`, `IsDocument`, `IsLibrary`, `IsArt`, `Ext`, `Title`, `IsName`, `Numbered`, `EnclosingDesignDir`, `Canonical`) |
| Reading and writing `.ble`/`.lib.ble` files with their folder's images, fonts and systems | `internal/designfile` |
| Crash-safe file replacement | `internal/atomicfile` (`WriteFile`, `WriteFileIn`, `WriteJSON`) |
| Has a file changed (size and mtime) | `internal/filestamp` |
| One session per project folder | `internal/projectlock` (`Wait` to queue) |
| Project registry, design files, folders, renames, name order, file watching | `internal/projects` (`RootOfDir`, `CreateFile`, `DesignRenameTarget`, `ParentFolder`, `CompareNames`, `NewWatch`) |
| Waiting for a condition nothing signals | `internal/poll.Until` |
| JSON bodies and `{"error": …}` replies of local HTTP APIs | `internal/httpjson` (`Decode`, `Write`, `Error`) |
| Header and path names shared by `blueline-cli serve` and the browser editor | `internal/webapp/wire` |
| Bounded GETs to public services and page addresses | `internal/webfetch` |
| Hash-addressed design images and the importable image extensions | `internal/imagestore` (`Store`, `StoreFile`, `Put`, `Extensions`, `IsImageFile`) |
| Picture encoding (PNG, JPEG, WebP, PDF) | `internal/session/imageenc` |
| Colour parsing, hex, CSS colours, contrast, OKLCH | `internal/rgba` |
| Geometry: points, rects, affine transforms, rounding to decimals, fit-and-centre | `internal/ble` geom.go (`Point`, `Rect`, `Affine`, `RoundTo`, `Rect.ScaleToFit`, `Rect.CentredOrigin`) |
| Deep-copying document values; token names | `ble.CloneValue`; `ble.ValidTokenName` |
| CSS declarations and the layout/fit tables between design values and CSS | `internal/blecss` |
| SVG path data | `render.SVGPathData` |
| Text for people: counts, plurals, lists, elision, relative times, percentages, capitalising | `internal/textfmt` |
| Running JavaScript/TypeScript in the sandbox; "did you mean" suggestions | `internal/jsrun` (`New`, `NewLoader`, `Similar`) |
| Git checkout lookup and git commands | `internal/gitrepo` |
| Starting child processes without a console window | `internal/hideconsole` (`Command`, `CommandContext`) |
| `blueline-cli` exit statuses, failure reporting, Ctrl-C | `internal/cliexit` (`Fail`, `InterruptContext`) |
| Tool names, tool definitions (`mcp_tools.json`) and agent instructions | `internal/toolspec` |
| Tool call results and headless sessions | `toolhost.DecodeResult`, `session.Load` |
| Conversation model and storage | `internal/agentchat` |
| Page capture, picking and screenshots | `internal/pagecapture`; captured DOM into layers: `internal/domimport` |
| pen.dev import | `internal/penimport` |
| SVG markup into layers | `internal/svgimport` |
| Random tokens and ids | `crypto/rand.Text`, `github.com/google/uuid` |
| Slugs | `github.com/gosimple/slug` |
| Expiring caches; collapsing duplicate fetches | `github.com/jellydator/ttlcache/v3`; `golang.org/x/sync/singleflight` |
| Editor: showing a failed edit, reporting a dialog error, list search, shortcuts | `canvas.showError`, `reportError`, `matchesQuery`, `keybindings.go` (`joinShortcuts`, key constants) |
| Editor: work off the UI thread with its result on it | `inBackground` with `onWindow` or `onContext` (state.go) |
| Editor app state (prefs, window, documents, tool host, project holds) | `shell` (shell.go); prefs are declared once in prefs.go |
| Tests: a throwaway home for anything touching per-user folders | `internal/testsupport/testhome.Set` in `TestMain` |
| Editor tests: the desktop (dialogs, messages, badge) | mygo `apptest`, run from the editor's `TestMain` |

## Blueline Designs

- Any changes to the project ui that aren't coming from the blueline design should have the blueline designs updated
- When implementing Blueline designs, update the designs with implementation tracking
