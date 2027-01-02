# Development

This guide is for people working on Blueline itself. To use the app, start with the [README](../README.md).

## Requirements

Tool versions are pinned in `mise.toml`. The Go version is also in `go.mod`.

- Go 1.27.3.
- A desktop session with the native libraries that [MyGo](https://github.com/auron-labs/mygo) requires.
- [mise](https://mise.jdx.dev) to run the tasks below (optional for plain `go` commands).

## Build and run

```sh
go run ./cmd/blueline
go run ./cmd/blueline-cli <command>
```

`mise run build` builds `bin/blueline` and `bin/blueline-cli`. Run `bin/blueline` to open the compiled app and `bin/blueline-cli help` for the commands.

The same builds without mise:

```sh
go build -o bin/blueline ./cmd/blueline
go build -o bin/blueline-cli ./cmd/blueline-cli
```

## The editor in a browser

`blueline-cli serve` sends browsers the app itself, `cmd/blueline` compiled for `js/wasm`, which MyGo draws on a canvas. The editor keeps using `os` for files: `internal/webapp/client.js` stands in for the filesystem Go's `js/wasm` port calls and forwards each call to the server as a synchronous request, because Go makes them from event handlers on the browser's main thread. An open file's contents stay in the page until it is flushed or closed, then the server writes them whole and atomically. The server answers only inside Blueline's per-user and cache folders, the registered projects and a temporary folder of its own.

The agent panel's turns run on the server, where the agents are installed. The tab builds the request as the app does and `internal/webapp/agent.go` starts the agent, with its MCP server pointed at a socket of the server's own. Calls on it carry the turn's token, which finds the tab that started the turn, and run there. The turn's activity and permission requests stream back to the tab as JSON lines; Stop ends the request, which stops the agent.

Code that differs in a browser is in `internal/editor/web_js.go` and `web_other.go`. To try it from source, run `mise run build:web`, then `go run ./cmd/blueline-cli serve`.

## mise tasks

| Task | What it does |
| --- | --- |
| `mise run build:web` | Builds the editor for browsers into `internal/webapp/dist`, which `blueline-cli` embeds for `serve`. A `blueline-cli` built without it reports so when `serve` starts. |
| `mise run build` | Runs `build:web`, then builds `bin/blueline` and `bin/blueline-cli`. |
| `mise run run` | Builds, then runs `bin/blueline`. |
| `mise run dev` | Runs `build:web`, then runs the app from source with live reload (`mygo dev`) and `BLUELINE_CLI` pointing at a fresh `bin/blueline-cli`. On macOS it signs the development app with your Apple Development identity so Screen Recording stays allowed across builds; without one it is signed ad hoc and needs the permission again after every build. |
| `mise run dist` | Runs `build:web`, then packages `dist/<os>-<arch>/Blueline.app` with `blueline-cli` bundled inside it. Also copies the same `blueline-cli` to `dist/<os>-<arch>/blueline-cli`. Both ship the third-party notices from `docs/third-party`. |
| `mise run install` | Runs `dist` signed with `BLUELINE_SIGN_IDENTITY` (default: your Apple Development identity, so macOS keeps Screen Recording allowed across installs; without one the app is signed ad hoc), replaces `Blueline.app` in `BLUELINE_APP_DIR` (default `/Applications`), and links `blueline-cli` into `BLUELINE_BIN_DIR` (default `~/.local/bin`). On Linux and Windows (under Git Bash) it runs `build:web` and builds only `blueline-cli` into `BLUELINE_BIN_DIR`. |
| `mise run test` | Runs `go test -tags harness ./...` with a temporary `HOME`. |
| `mise run bench` | Runs the editor benchmarks: canvas frames (pan, zoom, hover, select, drag), the same over vector artwork, in an open art file and in a complex traced drawing (`BenchmarkCatFile`, on `.blueline/grumpy-cat.art.ble`), refresh and autosave on large generated designs. The export benchmarks (PNG, JPEG, PDF and SVG of a whole design, and a PDF of its frames) run with `go test ./internal/session -bench Export -run '^$'`. |
| `mise run build:e2e` | Runs `build:web`, then builds `bin/blueline-e2e` (profiling through `BLUELINE_PPROF`) and `bin/blueline-cli`. |
| `mise run perf` | Builds the e2e binary and runs it with frame stats and pprof. Override the address with `BLUELINE_PPROF` (default `127.0.0.1:6060`). When the UI freezes for 2s or more, it writes a goroutine dump and, on macOS, a `sample` of every thread to `perf-out/<timestamp>/hang-HHMMSS-*.txt`, and logs the freeze and its length in `frames.log`. Each browser import logs `capture:` lines there: finding repeated lists, the capture with its in-page steps (trim, expand, walk, images, json), payload size and node count, and the import's time on the UI thread. |
| `mise run perf:capture` | While `perf` runs, records a timed CPU profile and a heap snapshot into the newest `perf-out/<timestamp>/`. `PROFILE_SECONDS` sets the length (default 20). |

## Tests

```sh
go test -tags harness ./...
go vet -tags harness ./...
```

The UI harness and the editor tests that build on its seeded views compile only with the `harness` build tag.

The tests cover:

- document operations,
- project registration, import and recovery,
- native editor controls and navigation,
- local-agent discovery,
- ACP streaming, permissions and cancellation,
- design-system bindings and interchange,
- per-turn Agent undo grouping and design creation,
- rendered fixtures.

Expected output for the shared documents is described in [fixtures/EXPECTED.md](../fixtures/EXPECTED.md).

## UI harness

`cmd/harness` (built with the `harness` tag) serves seeded views as [mygomcp](https://github.com/auron-labs/mygo/tree/main/mygomcp) fixtures. An MCP client can inspect, click, type into and screenshot them without a display. The views are:

- Home, Home on first run, the Editor, the project sidebar, the command palette, find on the canvas, the version history (listed, loading, unreadable and empty) and the browser panel with a stand-in page, also while picking an element,
- a design system catalogue, plain, searched and with its agent panel, its Overview read and being edited, a new colour being named, Spacing and shape, and its inspector on a token, text style and component,
- the Layers, Assets and Comments tabs, the inspector (also with nothing selected, with no design system and with a change of system to confirm), Project settings, the Settings window and Keyboard shortcuts,
- the Agent panel finished, mid-turn and asking for permission, with messages queued and held, its conversation history, a message with everything it can carry, its / and @ menus, the model menu with models, loading, and without models or an agent, a conversation whose stand-in agent answers in a few seconds, and a design opened from a turn's list of changes,
- Design check,
- Missing font, Fills, Image crop, Effects and Icons.

Run it from the module root, naming the fixtures to serve with `-only`. The fixtures are listed in `internal/editor/harness_fixtures.go`. mygo-mcp serves at most 16 fixtures within a total pixel budget. Run it without `-only` to list the fixture names.

```sh
go run -tags harness ./cmd/harness -listen 127.0.0.1:8080 -only "Home,Editor"
```

Connect an MCP client with Streamable HTTP to `http://127.0.0.1:8080/mcp`. See the [mygomcp guide](https://github.com/auron-labs/mygo/blob/main/mygomcp/README.md) for its tools.

Each fixture opens a throwaway project built from `fixtures/` and leaves your Blueline configuration alone. Native windows, file dialogs, webviews and real agents are not available in the harness.

## Error reporting

The app and `blueline-cli` report unexpected errors and panics to your Sentry project. The DSN is linked into the binaries at build time from `SENTRY_DSN`, so the MCP servers agents launch report without it in their environment. A build without a linked DSN reads `SENTRY_DSN` when it runs instead, and sends nothing when neither is set: the app then logs that error reporting is off as it starts, and `mise run dist` warns when it builds without one. `SENTRY_ENVIRONMENT` and `SENTRY_RELEASE` are honoured at run time.

To set it for mise tasks, add it under `[env]` in a `mise.local.toml`, which git ignores. When you build without mise, pass `-ldflags "-X github.com/auron-labs/mygo/framework/errorreport.buildDSN=$SENTRY_DSN"` to `go build`.

Events carry error text and stack traces. Paths under your home folder are shortened to `~`, and design files are not attached.

## Continuous integration and releases

`.github/workflows/ci.yml` runs `go vet -tags harness ./...` and the test suite on pull requests and on `main`.

`.github/workflows/release.yml` releases Blueline through the shared [release-actions](https://github.com/auron-labs/release-actions) workflow, which runs [release-please](https://github.com/googleapis/release-please), so commits to `main` must be [conventional commits](https://www.conventionalcommits.org). release-please keeps a release pull request open with the next version and `CHANGELOG.md`. Merging it tags the release and starts MyGo builds on macOS, Windows and Linux runners, which attach the installers and signed update files to the release.

Every other push to `main` publishes a preview: a prerelease tagged `v<next patch>-nightly.<date>.<run>`, such as `v0.1.1-nightly.20261127.42`. Previews are never the latest release, so installed apps and `install.sh` keep to stable releases.

Builds upload to a draft release that is published once every platform is built, as GitHub's immutable releases accept files only on drafts. A run that fails leaves its draft behind; re-running the failed jobs finishes it.

The version lives in `.release-please-manifest.json`, `mygo.json` and `internal/buildinfo/buildinfo.go`; release-please updates all three.

The release builds need these repository secrets:

| Secret | Purpose |
| --- | --- |
| `MYGO_UPDATER_PRIVATE_KEY` | Signs update files. It must match `updates.publicKey` in `mygo.json`. |
| `SENTRY_DSN` | Linked into the release binaries. See [Error reporting](#error-reporting). |
| `APP_ID`, `APP_PRIVATE_KEY` | The GitHub App release-please acts as, so CI runs on its release pull request. |

Dependabot proposes weekly updates for Go modules and workflow actions.

## Pre-commit hooks

[hk](https://hk.jdx.dev) runs the checks configured in `hk.pkl`. The `pre-commit` hook runs the linters with fixes enabled. The `commit-msg` hook requires a conventional commit message. The `check` and `fix` hooks run the same linters on demand.

The linters include betterleaks (secret scanning), `go_fmt`, `golangci_lint`, `gomod_tidy`, `ls_lint`, `pkl_format`, `tombi_format`, and whitespace and file-hygiene checks.

## Source layout

| Path | Contents |
| --- | --- |
| `cmd/blueline` | Entry point for the desktop app only. |
| `cmd/blueline-cli` | Entry point for the headless commands. |
| `cmd/harness` | Development entry point serving seeded views as mygo-mcp fixtures. |
| `internal/ble` | Document parsing, validation, components, variables, layout, scripts, and undo and redo. |
| `internal/agent` | Local harness discovery, Codex and ACP communication, and the MCP server configuration passed to agents. |
| `internal/applog` | Log and crash-output files for the app and the background process, through the framework's `logging`. |
| `internal/appdata` | Where Blueline keeps per-user state: its configuration folder (version history, Agent conversations, project locks), its cache folder and `~/.blueline` (the tool socket), and the key that names a document's or project's folder in them. |
| `internal/atomicfile` | Atomic file replacement, for every file Blueline writes that a crash must not leave half-written. |
| `internal/jsrun` | The sandbox scripts and the execute tool run JavaScript and TypeScript in: time and memory limits, console, seeded `Math.random`, a module loader confined to one folder, and error positions in the script. |
| `internal/docpath` | Blueline's file kinds (`.ble` designs and `.lib.ble` design systems), the `.blueline` design folder and the canonical spelling of a document's path. |
| `internal/filestamp` | Whether a file has changed, by its size and modification time. |
| `internal/gitrepo` | The git checkout holding a folder (its worktree, the main worktree and the branch), read from git's own files, and running `git` with a time limit. |
| `internal/designfile` | Reading and writing `.ble` and `.lib.ble` files: the one loader every package uses, and the atomic save that seals a component library. |
| `internal/history` | Saved document versions and the on-disk undo history, stored outside the documents and moved together when a document is renamed. |
| `internal/testsupport/benchdoc` | Large deterministic documents for benchmarks; imported only by tests. |
| `internal/libraries` | The per-user store of component libraries, the copies a project keeps of them (adding, removing and updating them) and the bundled starter libraries and looks. |
| `internal/projects` | Project registration and selection, which project a design or folder belongs to, design discovery, the `.blueline` folder's layout and folders, the files designs name and keeping them right when files move, design imports, and watching a project for changes made on disk (by file events, or on a timer where there are none: the browser build, Windows and folders that cannot be watched). |
| `internal/penimport` | Converting pen.dev documents to native ones for import: format version, repeated ids, legacy keys and icon names. |
| `internal/imagestore` | The hash-addressed store of the bitmaps a design uses, in the `assets` folder beside it: which formats it takes and how stored images are named. |
| `internal/session/imageenc` | Encodes rendered pictures as PNG, JPEG, WebP and PDF on every core, flattening on white where the format has no alpha. |
| `internal/domimport` | Reads a captured page or pasted HTML and builds its layers: frames with auto layout, strokes, radii, shadows, text, image fills and vector paths. Page images are loaded here; the session stores them and adds the layers. |
| `internal/blecss` | Where design values meet CSS: reading inline style declarations and value lists, and the tables between layout and image-fit values and their CSS forms that the page import and the exporters share. |
| `internal/textfmt` | Formatting text for people to read: counts and plurals, thousands, percentages, lists, capitals, shortening with an ellipsis, and how long ago something happened, worded per screen from a table. |
| `internal/session` | A design open for editing without a window: document, layout, selection, comments, fonts, import and export. |
| `internal/toolhost` | The agent tools and what they run on: the tool table, the tool host and its headless form, agent turns and prompts, the execute JavaScript API, and the bundled design skills. |
| `internal/toolspec` | The names agents and MCP clients see Blueline's tools under (the `blueline` server, `blueline-cli`, `mcp__<server>__<tool>`), the tools' schemas and hints (`mcp_tools.json`), and the instructions agents get with them. It imports nothing from Blueline. |
| `internal/agentchat` | A conversation with a local agent without its UI: messages and steps, folding a running turn's events, the permission questions it waits on and what the person allowed for the turn, the saved conversations, and the feed that groups a turn's calls into summaries such as "Ran 3 commands, read 4 files". The editor's Agent panel draws it and `blueline-cli agent` prints it. |
| `internal/pagecapture` | Reading a web page into Blueline: the page scripts that capture DOM, find long repeated lists, let the person pick an element, read an element for an agent and photograph the page, with the values the browser extension shares (`contract.json`). |
| `internal/toolbus` | The unix-socket protocol that carries tool calls to a tool host, with its server and client, and the lock that gives one process the shared socket. |
| `internal/daemon` | The client that finds the owner of the shared socket, starts the background process when nothing owns it and sends it tool calls. |
| `internal/daemon/server` | The background process that runs tool calls when the app is not running, one headless tool host per project folder. |
| `internal/extapi` | The local HTTP API the browser extension calls, started by whichever process owns the shared socket. |
| `internal/httpjson` | JSON request and response bodies for Blueline's local HTTP servers. |
| `internal/poll` | Waiting for a condition nothing signals, such as another process listening on a socket. |
| `internal/projectlock` | The per-project lock that keeps a project open in one place at a time: the app, a browser tab, the background process or `blueline-cli agent`. |
| `internal/webapp` | `blueline-cli serve`'s web server: the editor built for browsers, the filesystem calls it makes on this machine, the projects its tabs hold and the tool calls relayed to them. |
| `internal/webapp/wire` | The header, path and environment names `blueline-cli serve` and the editor built for browsers share, without the editor linking the server. |
| `internal/mcpserver` | `blueline-cli mcp`: the stdio MCP server, which relays each tool call to the running app or to the daemon. |
| `internal/buildinfo` | The version and VCS revision shared by both binaries. |
| `internal/cli` | The headless commands run by `blueline-cli`. |
| `internal/cliexit` | How `blueline-cli`'s commands end: exit statuses, failures reported on stderr and to error reporting, and the interrupt that stops a long-running command. |
| `internal/evalharness` | `blueline-cli eval`: runs design briefs through an agent, measures the results and prepares blind reviews. |
| `internal/editor` | Native windows, the canvas, panels and the Agent panel. It supplies the running app's side of the tool host and the install of `blueline-cli`. |
| `internal/render` | Paints a laid-out document onto a mygo painter (fills, strokes, effects, text, SVG path geometry) and caches decoded images. |
| `internal/svgimport` | Converting SVG markup into layers, within limits for untrusted files, and listing what it left out. |
| `internal/markup` | Exports a laid-out design as HTML (plain CSS or Tailwind, embedded or copied images), React components or SVG. |
| `internal/fonts` | The bundled Inter, font-family lists, which families the text engine can show, font files a design imports, and the Google Fonts fetch and cache for families the machine lacks. |
| `internal/icons` | Resolves icon nodes to Iconify names (`library:icon`), parses and sanitises Iconify artwork, and loads it: the in-memory state of each icon, the disk cache, fetching and search, with one request for an icon however many designs load it. Lookup and rendering never fetch. |
| `internal/webfetch` | The bounded GET requests Blueline sends: Google Fonts, Iconify, images in imported pages and picture search. |
| `fixtures` | Shared documents and rendering goldens. Tests stay with their owning packages. |

`golangci-lint` enforces the layering with `depguard` rules in `.golangci.yml`, tests included:

- The document, project, pen.dev import, library, history, app data, file, file stamp, git, script sandbox, implementation and project lock packages, the colour, picture, CSS and text helpers, polling, local HTTP JSON, and the tool and web names (`ble`, `rgba`, `designfile`, `projects`, `penimport`, `libraries`, `history`, `appdata`, `atomicfile`, `docpath`, `filestamp`, `gitrepo`, `jsrun`, `implementation`, `projectlock`, `webfetch`, `imagestore`, `session/imageenc`, `blecss`, `textfmt`, `poll`, `httpjson`, `toolspec`, `webapp/wire`) import nothing from mygo but its UI-free framework packages (such as `mygo/framework/logging`), nothing from onevra, and not `internal/editor`.
- The rendering packages (`render`, `markup`, `icons`, `fonts`, `session`, `domimport`) may use mygo's drawing packages, such as `mygo/ui`, but not the root `mygo` package or `internal/editor`.
- The headless path (`toolhost`, `pagecapture`, `agentchat`, `toolbus`, `extapi`, `daemon`, `mcpserver`, `webapp`, `cli`, `cliexit`, `evalharness`, `cmd/blueline-cli`) imports neither the root `mygo` package, onevra's `components` or `theme`, nor `internal/editor`. That keeps `blueline-cli` free of the app framework. `toolhost` also does not import `toolbus` or `mcpserver`.
