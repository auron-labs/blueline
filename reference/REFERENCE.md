# Pinned reference (BASE-01)

Captured 2026-11-03. `SHA256SUMS` records every snapshot so upstream
changes cannot silently move the target.

## Product release

pen.dev distributes unversioned download URLs; the release is pinned by
the object metadata of the artifacts they redirect to
(`storage.googleapis.com/pencil-desktop-releases`, all last-modified
2026-10-29 12:56:26 GMT):

| Artifact | ETag | Bytes |
| --- | --- | --- |
| Pen-linux-x86_64.AppImage | `73e28708d7dee00fa2ebd105fdf94c22` | 511,951,566 |
| Pen-linux-arm64.AppImage | `237c2852ed0b4749add23c819a9eb367` | 502,734,876 |
| Pen-linux-x64.tar.gz | `fe6ee11f18eae9a1c424c1539cb0cc48` | 489,169,969 |
| Pen-linux-arm64.tar.gz | `7d088ca5f858953b45c921cf2ce1ddc4` | 480,287,513 |
| Pen-mac-arm64.dmg | `84e4da1561271b473f8fafee1e150cd6` | 472,057,229 |
| Pen-mac-x64.dmg | `bf7678560f96451fce5b3d0f1319f012` | 496,843,919 |
| Pen-win-x64.exe | `175feba27f893e8aa17c10559346406a` | 412,013,272 |

Windows ARM64 is listed as "Coming soon" on the downloads page.

## CLI and MCP server

- npm package `@pen.dev/cli@0.3.14` (`pen`/`pencil` bins, tarball
  `https://registry.npmjs.org/@pen.dev/cli/-/cli-0.3.14.tgz`).
- Bundled MCP server binaries (Go, `github.com/highagency/ha/servers/mcp`)
  were executed locally. Flags: `-app` (required; unix socket
  `~/.pencil/socket/pencil-<app>.sock`), `-agent`, `-conversation_id`,
  `-enable_spawn_agents`.
- `tools/list` captures: `mcp-tools-list.json` (base:
  `execute`, `get_app_state`, `get_style`, `read_skill`),
  `mcp-tools-list-spawn.json` (adds `spawn_agents`). The `browser` and
  `save` tools are advertised only while connected to a matching app;
  their schema fragments live in the binary (`browser.go` actions:
  `load-page`, `import-to-canvas`, `screenshot-to-canvas`,
  `return-element`, `return-screenshot`, `cdp`).
- App-side wire protocol (observed on the socket): newline-delimited
  `{"type":"tool_request","data":{"client_id","request_id","name","payload"}}`,
  answered with `{"type":"tool_response",...}`; the server also emits
  `{"type":"agent_connected","data":...}`.

## Documentation snapshots

`docs/` holds raw HTML of docs.pen.dev pages and www.pen.dev pages
(home, downloads) plus `cli_SKILL.md` (`@pen.dev/cli@0.3.14`).
Key extracted facts used as the spec baseline:

- `.pen` schema version: **`2.22`** (TypeScript schema pinned in
  `for-developers_the-pen-format.html`; node types `frame`, `group`,
  `rectangle`, `ellipse`, `polygon`, `path`, `text`, `note`, `icon`,
  `script`, `browser`, `ref`; JSONC comments allowed; `imports` map to
  `.pen` library files).
- Variables: `boolean | color | number | string`, multi-value themed
  entries where the last entry whose `theme` matches wins; theme axes in
  `themes`; object `theme` sets local axes.
- Components: `reusable: true` marks an origin; `ref` instances override
  via own properties, `descendants` map (id path keys, `/`-joined for
  nested instances), descendant replacement (`type` present) and
  `children` replacement; `slot` on frames lists suggested component ids.
- Layout: `layout` none/vertical/horizontal, `justifyContent`,
  `alignItems`, `gap`, `padding` (1/2/4 values), `layoutPosition`
  auto/absolute, `width`/`height` accept numbers, `$variables`, or
  `fit_content[(fallback)]` / `fill_container[(fallback)]`.
- Fills: `color | gradient (linear|radial|angular) | image | shader |
  mesh_gradient`, multiple fills painted in order; stroke is a single
  set of fills with width/cap/join/alignment; effects: `blur`,
  `background_blur`, `shadow` (inner/outer), `shader`, in order.
- Text: `fontFamily/fontSize/fontWeight/letterSpacing/fontStyle/
  underline/lineHeight/textAlign/textAlignVertical/strikethrough/href`,
  `content`, `textGrowth` auto | fixed-width | fixed-width-height.
- Browser node: `url`, `deviceId`, `zoom`, `scrollX`, `scrollY`.
- Script node: `scriptUri` relative to the .pen file, `inputs` map.

## Platform and fonts

Development machine: Linux 6.8 (x86_64), headless; Go 1.27.3; mygo
v0.7.4, onevra v0.2026.17, mygo-framework pinned at
`auron-labs/mygo-framework@9e436370a399`. Reference fonts are whatever
the OS provides (DejaVu/Liberation on this machine); exact glyph parity
with the reference renderer (Skia WASM inside the CLI) is not assumed —
comparison tolerances are recorded per fixture.

## Assets

No proprietary pen.dev assets (fonts, icon data, shaders, design-system
libraries, SKILL.md content beyond the published file) are vendored.
Icon libraries named by the schema (`lucide`, `feather`,
`Material Symbols *`, `phosphor`) remain external; bundled substitutes
must be redistributable.
