# Plan: send a page from the user's browser (extension API)

Status: implemented except Safari, which is unverified. Tick a phase off here when it merges.

- [x] Phase 1: `import_page` tool and the local HTTP API (app and daemon)
- [x] Phase 2: pairing key in Settings and the CLI
- [x] Phase 3: the extension for Chrome, Edge and Firefox
- [x] Phase 4: Safari, CI and release artifacts (Safari is unverified: the build has not been run, and the spike below is open)
- [x] Phase 5: docs and Blueline designs

## Problem

The browser panel can turn a page into editable layers (`pagecapture.CaptureDOM` running `internal/pagecapture/dom_capture.js`, then `Session.ImportDOMCapture`). That only works on pages the panel's own web view can load, and it has none of the user's sign-ins, extensions or local state. Pages behind a login, or reached through several steps in a real session, cannot be brought in.

Nothing outside the process can drive the import either. The tool bus is a unix socket (`~/.blueline/socket/blueline.sock`), which browsers cannot open, and the only HTTP listener is `blueline-cli serve`'s web editor.

## Outcome

A browser extension sends the current tab to Blueline in one click. The page lands as layers in a design the user chose, live in the app's window when the app is running, or written to the file by the daemon when it is not. The import is one undo step ("Import page"), like the panel's.

## Design

### Reuse the existing capture and import

- The extension runs the same `dom_capture.js` in the tab. The payload format, the limits (`MAX_NODES`, and the image size cap from `internal/pagecapture/contract.json`), repeated-list trimming and image gathering stay exactly as the panel has them. There is one source of truth for the script.
- The native side already treats the payload as untrusted (`internal/session/dom_import.go` header). `session.PrepareDOMCapture` parses it and fetches the images the page could not hand over.

### New tool: `import_page`

Add it to `internal/toolhost/tools.go`. It is modelled on `importElement` in `browser_tool.go`:

- Payload: `{filePath, url, capture}`. `capture` is the JSON string `dom_capture.js` returns as `result.json`.
- `offUI: true`. `PrepareDOMCapture` runs on the calling goroutine because it does network I/O. Then `env.OnMain` opens the design's session, calls `ImportDOMCapture` at `FreeSpot()` through `c.edit`, and sets the design's `url` metadata, as the screenshot path does.
- It returns the same fields `importElement` returns: `filePath`, `nodeId`, `layers`, `missingImages`, `repeatedItemsLeftOut` and `message`.
- It is not offered to agents. Agents already have `browser` and should not ship multi-megabyte payloads through MCP. Add an `internal bool` to `tool`, skip internal tools in `offeredToolNames`, and leave it out of `mcp_tools.json`. Without the skip, `ToolDefinitions` would fail with "no definition for import_page".

### The HTTP API, owned with the tool socket

The API is served by whoever owns the shared tool socket. Each owner starts it with `extapi.Start` after claiming the socket and closes it before letting the claim go:

| Owner | Where it claims |
| --- | --- |
| Desktop app | `serveToolSocket`, `internal/editor/web_other.go` |
| Daemon | `server.Run`, `internal/daemon/server/server.go` |
| `blueline-cli serve` | `Server.Run`, `internal/daemon/server/serve.go` |

Because the API calls the claim's own `Handler`, every request takes the same path as a socket call:

- The app's project lock in `appToolsHandler`.
- The daemon's idle accounting in `service.handle`.
- `serve`'s routing of projects open in a browser tab.

When the daemon hands over to the app, the listener moves with the socket.

New package `internal/extapi`. It takes the owner's `toolbus.Handler`. The client ID is `browser-extension`.

- **Address:** `127.0.0.1:7421`, fixed so the extension needs no discovery. 7420 is `serve`'s web UI. If the port is taken, log it with `applog`, report it in Settings (Phase 2), and keep the claim. The socket matters more than the extension.
- **Endpoints**, all JSON:

| Method and path | Does |
| --- | --- |
| `GET /v1/status` | `{owner, build}` from the claim's `Control`. The extension uses it to check the key. |
| `GET /v1/projects` | `[{name, path}]` from `projects.Load()` |
| `GET /v1/designs?project=<path>` | `list_designs` with that root |
| `POST /v1/designs` `{project, name}` | `create_design` |
| `POST /v1/import` `{project, filePath, url, capture}` | `import_page`, then `save`, then `open_design` so the app brings the design forward. Headless `open_design` only loads it. |

- **Errors:** tool errors pass through as `{error}` with status 400. `toolbus.ErrRetry` maps to 503 so the extension retries once, which covers an owner change mid-request.
- **Body limit:** 16 MiB through `http.MaxBytesReader`. The capture caps itself at 8 MB (`MAX_BYTES`), and the rest is headroom for request framing.

#### Access control

This guards a trust boundary. It is not speculative hardening. Any web page the user visits can `fetch('http://127.0.0.1:7421/v1/import', {method: 'POST', body})`. A `text/plain` POST is a CORS "simple request", so it runs without a preflight. Without a check, any site could write layers and image files into the user's projects. The cost is about 40 lines in `extapi`.

- **Pairing key:** 32 random bytes, hex-encoded, in `appdata.Dir()/extension-key` with mode 0600. Settings' "Copy pairing key" and `blueline-cli extension key` create it. The running API only reads it and never creates it, and refuses every request while it is missing. Every request must send `Authorization: Bearer <key>`, compared in constant time. The custom header also forces a preflight for any page-origin request.
- **Origin:** allow no `Origin` header or the `chrome-extension://`, `moz-extension://` and `safari-web-extension://` schemes. Reject anything else with 403, preflights included. Firefox gives each install a random UUID, so this checks the scheme, not an allowlist of IDs. The key does the real authentication.
- **Host:** the `Host` header must be `127.0.0.1:7421` or `localhost:7421`. This stops DNS-rebinding requests from a site's own hostname.

### Desktop app: Settings → Browser extension

Add a section in `internal/editor/settings.go` beside "Command line tool":

- **Copy pairing key**: copies the key to the clipboard.
- **New key**: rotates it, so a key that leaked or was pasted into a removed extension stops working.
- One error line, only when the port could not be bound: "Another program is using port 7421, so the browser extension can't connect." There is no status line otherwise.

For daemon-only users, `blueline-cli extension key [--new]` prints the key, and rotates it with `--new`. It lives in `internal/cli` with the other commands.

### The extension

Location: `extension/` at the repo root, with its own `package.json`, built with Extension.js (`bunx extension@latest`). Bun is already in `mise.toml`, and Extension.js runs under Bun 1.2+.

- **Manifest (MV3):**
  - Permissions: `activeTab`, `scripting`, `storage`.
  - Host permissions: `http://127.0.0.1:7421/*`, and nothing broader.
  - Background: `chromium:background` `{service_worker}` and `firefox:background` `{scripts}`, per Extension.js's [browser-specific fields](https://extension.js.org/docs/features/browser-specific-fields.md).
  - `firefox:browser_specific_settings.gecko.id` for a stable Firefox ID.
- **Capture script:**
  - A prebuild step, `scripts/gen-capture.ts`, writes `public/capture.js`. It contains `(` + the contents of `../internal/pagecapture/dom_capture.js` + `)(document.documentElement, true, keep, false, maxImageBytes)`, with keep and maxImageBytes read from `internal/pagecapture/contract.json`, the file `pagecapture.DefaultKeepRepeats` comes from.
  - `public/` is copied unbundled, which keeps the script's completion value. The generated file is gitignored.
  - The background injects it with `scripting.executeScript({target: {tabId}, files: ['/capture.js']})`. The result is the promise's `{json}`.
  - Bundling it as a module, or passing `func:`, would not work. `func` is serialized without its closure, and MV3 CSP forbids `eval` of a string.
- **Popup:**
  - First run asks for the pairing key, checks it against `/v1/status`, and stores it in `storage.local`.
  - After that the popup shows a project picker, a design picker with a "New design…" entry, and **Send page**.
  - The last project and design are remembered.
  - A result line reports the layers, missing images and trimmed list items, from the API's `message`.
- **Send runs in the background script**, not the popup, so closing the popup does not abort a long capture or upload. The popup sends a `runtime.sendMessage` and listens for the result.
- **Errors the user can act on:**

| Situation | What the extension says |
| --- | --- |
| Connection refused | "Open Blueline, then try again." |
| 401 | "Blueline didn't accept the pairing key. Copy it again from Blueline → Settings." |
| Restricted page (browser settings pages, extension stores) | "This page can't be sent." |

- **Sentry:** add `@sentry/browser`, with a manual `BrowserClient` and `Scope` rather than `Sentry.init`. Sentry's guidance for extensions is to avoid polluting the global hub. The DSN is injected at build time from `SENTRY_DSN`, as the Go builds do with `-X …errreport.dsn`, and Sentry is disabled when it is empty.

### Build and release

`mise.toml` tasks:

| Task | Does |
| --- | --- |
| `ext:dev` | `extension dev --browser=chrome` |
| `ext:build` | `extension build --browser=chrome,edge,firefox --zip` writes `extension/dist/<browser>` and the zips |
| `ext:build:safari` | macOS only. `extension build --browser=safari` runs Apple's converter and `xcodebuild` itself, and needs full Xcode. `--development-team` comes from the environment for a signed build; without it the build is ad-hoc signed. |

CI: the check workflow type-checks and tests the extension. The release workflow builds the Chrome, Edge and Firefox zips on the Linux runner and Safari on the macOS runner, and uploads them to the draft release. The shared workflow runs with `publish: false`, and a final job publishes the release whenever the app builds succeeded. It waits for the extension uploads but does not require them, so a failed extension build never leaves the release as a draft; that release ships without the missing zips. release-please bumps the extension's version with the app's. Safari is signed only when the `EXTENSION_DEVELOPMENT_TEAM` secret is set. Publishing to the extension stores is out of scope.

## Phases

1. **Tool and API.** `import_page` and the `internal` tool flag, `internal/extapi`, started by each owner of the socket, and key storage.

   Tests (they bind port 0, not 7421):
   - Go: `extapi` rejects a missing or wrong key (401), a foreign `Origin` (403), a rebinding `Host` (403) and an oversized body (413).
   - Go: `POST /v1/import` with a capture fixture against a daemon-owned headless host writes the design with the imported root, and reports missing images.
   - Go: a claim binds the port and `Close` frees it, so the next owner binds.
2. **Pairing UI.** The Settings section, its port-in-use line, and `blueline-cli extension key [--new]`.
3. **Extension (Chromium and Firefox).** The scaffold, capture generation, background send, popup, Sentry, and `ext:dev` and `ext:build`. Verify by hand in Chrome, Edge and Firefox:
   - A signed-in page sends to an open design, live, and undoes as one step.
   - It sends with the app closed: the daemon writes the file.
   - A wrong key gives the 401 message.
   - The app closed and no daemon gives the connection message.
4. **Safari and CI.** `ext:build:safari` on macOS, and the CI jobs and release artifacts.

   Spike first: confirm that a Safari web extension's background can `fetch` `http://127.0.0.1` with a host permission. Also confirm that `executeScript({files})` returns the awaited completion value in both Safari and Firefox. If either fails, the fallback is a content script that calls the capture and posts the result through `runtime.sendMessage`.
5. **Docs and designs.**
   - Docs: add "Send a page from your browser" to `docs/browser.md`, and add `extension key` to `docs/cli.md`.
   - Designs: update `.blueline/Settings.ble` with the Browser extension section, add `.blueline/Browser extension.ble` for the popup's states (pair, pick and send, result, error), and track implementation on both.

## Known limits

- **Images behind sign-in:** images the page's script cannot read, such as cross-origin images without CORS, are fetched by the app without the browser's cookies. Images behind a sign-in come back as `missingImages`. Fetching them from the extension would need an all-sites host permission. The fix can wait until users hit it.
- **Projects open in a `serve` browser tab:** the import runs in that tab's wasm editor, where the image fetch goes through the browser's `fetch` and is subject to CORS. More images may be missing there than in the app.
- **No choice of how many repeated items to keep:** the extension has no "how many items to keep" dialog. Long lists keep 20 items, as an agent's import does.

## Not doing

- No auto-send on navigation or on a schedule.
- No approval prompt in the app as an alternative to the pasted key. The daemon has no window to show one in.
- No native-messaging host. It does not work for Safari, which routes native messages to the containing app.
- No store listings.
