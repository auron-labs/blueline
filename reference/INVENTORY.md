# Reference inventory reconciliation (BASE-03)

Every menu, tool, inspector surface, setting, schema field and public
integration observed in the pinned reference, mapped to TODO items.
Split notes flag grouped behaviors that can pass or fail independently.
Undocumented behavior stays open under the owning item.

## Tools (toolbar + keyboard-shortcuts page)

| Tool | Shortcut | TODO |
| --- | --- | --- |
| Move | V | EDIT-05 |
| Scale | K | EDIT-06 |
| Hand | H | EDIT-01 |
| Rectangle | R | DRAW-01 |
| Ellipse | O | DRAW-01 |
| Frame | A / F | DRAW-01 |
| Text | T | DRAW-01, DRAW-02 |
| Sticky note | N | DRAW-01 |
| Pen | P | DRAW-01 (path points/curves/closing/splitting) |
| Zoom (hold) | Z, Z+click, Z+drag | EDIT-01 |

## Editing / arrange shortcuts

Copy ⌘C, Paste ⌘V, Paste-to-replace ⌘⇧R, Copy as PNG ⌘⇧C, Copy as HTML
⌘⌥C, Duplicate ⌘D, Cut ⌘X, Delete ⌫/Del, nudge arrows 1px / ⇧10px
(configurable), flex-order arrows, Group ⌘G / Ungroup ⌘⇧G, Wrap in
frame ⌘⌥G, Add flex ⇧A / Remove flex ⇧⌥A, Flip ⇧H / ⇧V, Undo ⌘Z /
Redo ⌘⇧Z. Align: ⌥W/A/S/D/H/V. Reorder: ⌘[ ⌘] [ ]. → EDIT-05,
EDIT-06, DOC-06, DRAW-05.

## Selection shortcuts

⌘A select-all; ⌘+click direct/deep select; ⌘+drag box-select nested;
⇧+click additive; ⇧+Enter select parent; Enter select children; Esc
clear. → EDIT-02.

## Component shortcuts

⌘⌥K convert to/from component; ⌘⌥X detach; ⌥⇧R replace inside
instance. → COMP-01, COMP-04, COMP-05.

## Navigation

⌘/Ctrl+scroll zoom; Space+drag or middle-button pan; ⇧+scroll
horizontal pan; ⌘+/⌘-/⌘0; ⇧1 fit-all; ⇧2 fit-selection; zoom-tool
click/drag variants. → EDIT-01.

## Path editing mode

Enter toggles; P/V/X tools; point select-all/duplicate/move/delete;
drag-off duplicate; connect ⌘J; smooth/corner double-click; symmetric
handles ⌘+drag; break symmetry ⌥+drag; bend segment ⌘+drag (⌥ keeps
neighbors); straighten ⌘⌥+double-click; pen insert ⌥+click segment,
move point ⌥+drag. → DRAW-01.

## Canvas settings

Pixel grid ⌘', snap-to-pixel ⌘⇧'. Wheel-zoom and direction
preferences stored per app, not per document. Reduced animation,
light/dark UI, nudge amounts, panel toggles. → EDIT-01, EDIT-04,
EDIT-07.

## File operations

⌘S save, ⌘⇧S save-as, ⌘N dashboard, ⌘⇧N new file, ⌘O open. Dashboard:
recents, drafts, previews, list/grid, sorting, actions. Drafts autosave
vs project files; recovery backups; external-change conflict.
→ FILE-01..05.

## Inspector surfaces

Contextual properties for every node type: position/size (+sizing
behaviors), rotation/flips/opacity, corner radii (uniform + per-corner),
fills list (color/gradient/image/shader/mesh + blend + enabled),
stroke (fills, width per-side, cap/join/alignment), effects list
(blur/background blur/shadow/shader, ordered), layout controls
(direction/gap/padding/justify/align/clip/layoutPosition), typography
(family/size/weight/style/spacing/line-height/align/underline/
strikethrough/growth), icon picker (library/icon/weight), script inputs
per header schema, browser url/device/zoom/scroll, note color,
component (go-to origin, detach, slot suggestions, descendant fields),
variables/themes panels, multi-selection common-value editing.
→ EDIT-04, DRAW-02..05, TOKEN-01/02, COMP-04/06, IO-07, SCRIPT-01.

## Schema fields (version 2.22)

Every field in the pinned TypeScript schema must round-trip:
`version`, `themes`, `imports`, `variables`, `children`; per-entity
`id/name/context/reusable/theme/enabled/opacity/flipX/flipY/
layoutPosition/metadata/rotation/x/y`; size `width/height` (number |
$var | fit_content|fill_container (+fallback)); graphics
`fill/stroke/strokeWidth/strokeLinecap/strokeLinejoin/strokeAlignment/
effect/cornerRadius`; `layout/gap/layoutIncludeStroke/padding/
justifyContent/alignItems/clip/placeholder/slot`; text style block +
`content/textGrowth`; `polygonCount`; `innerRadius/startAngle/
sweepAngle`; `fillRule/geometry/viewBox`; icon `library/icon/weight`;
script `scriptUri/inputs`; browser `url/deviceId/zoom/scrollX/scrollY`;
ref `ref/descendants` (+ passthrough props); note `color`.
→ DOC-01, DOC-02, DOC-03.

## Public integrations

- MCP stdio server + `~/.pencil/socket/pencil-<app>.sock` tool bus
  (`execute`, `get_app_state`, `get_style`, `read_skill`, conditional
  `save`, `browser`, `spawn_agents`). → MCP-01/02.
- CLI: `pen`/`pencil` bins, interactive + headless modes, agent driven.
  → CLI-01/02, AGENT-01..03, AUTH-01.
- Chrome extension "web import"; `import-to-canvas` browser action;
  WebMCP surface. → IO-03, IO-08, MCP-03.
- IDE extensions (VS Code/Cursor/Antigravity/Windsurf/Open VSX);
  web app app.pen.dev; desktop hosts (mac dmg arm64+x64, win x64 exe,
  linux AppImage+tarball x64+arm64). → HOST-01/02/03.
- Sharing links + viewer; presentations/slides + PDF export.
  → SHARE-01..03, SLIDE-01.
- Figma file import & clipboard layers; PNG/JPEG/SVG/HTML import;
  PNG/JPEG/WEBP/PDF/SVG/HTML export; design↔code sync. → IO-01/02/04/05/06.
- Icon libraries lucide/feather/Material Symbols ×3/phosphor; shader
  fills/effects (WebGL1 GLSL w/ @directive annotations); bundled design
  libraries & styles for `get_style`. → DRAW-07, DRAW-04, LIB-04, MCP-01.

## Open / undocumented behavior

Exact drag thresholds, gesture cancel/outside-window semantics, undo
coalescing windows, autosave cadence, draft retention, share-link
format, `.pen` encryption claim in MCP server instructions
("`.pen` files are encrypted") vs plaintext JSON in docs — recorded as
open under FILE-03/04, EDIT-06, DOC-06, SHARE-02, DOC-03.
