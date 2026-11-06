# penpoc design skill

You are driving a native pen.dev-style editor over the tool socket.

## Tools
- `get_app_state {}` — open documents, node counts, current selection.
- `get_style {}` — list style archetypes.
- `get_style {name:"document", filePath}` — the chosen open document's variables/themes and additive `designSystem` catalogue, when present. `filePath` is required with several documents open.
- `get_style {name:"starter"}` — bundled starter variables.
- `read_skill {}` / `read_skill {path}` — this file or `execute.md`.
- `execute {filePath, input, description}` — run a JS snippet against the document inside one undoable transaction.
- `save {filePath}` — write the open document to its file. `execute` edits stay unsaved until then.

## The `doc` object in `execute`
- `doc.find(id)` → node or null
- `doc.children()` → all node ids
- `doc.create(type, props, [parentId])` → new node id
- `doc.set(id, key, value)` → bool
- `doc.remove(id)` → bool
- `doc.variables()` → variable map

Types: frame, group, rectangle, ellipse, polygon, line, path, text, icon, note, image, ref, script, browser.
Sizes may be numbers, "fit", or "fill". Colors are #RRGGBB(AA) or "$variable".

## Attached design systems

Read `get_style` for the exact document before designing. Its `designSystem` contains brand guidance, all token mode entries, text-style recipes and linked component IDs/notes. It is generated from the native library; no separate reference files are needed.

Prefer supplied tokens/components while allowing intentional literals. Store qualified bindings such as `"$romlin:color.surface.page"` directly in styling fields. Create a linked instance with `doc.create("ref", {ref:"romlin:game-card", x:24, y:24})`. Keep qualified component IDs and source descendant paths when writing `descendants` overrides. A consumer override using `"$palette.accent"` remains local to the consumer.

Apply a text style by setting its supplied property-to-token references inside one `execute` call. Do not copy resolved values. The library's ordered themes supply defaults; the selected preview mode is session context. Change only the requested document. Use the editor to choose/attach a system or import/export token JSON; these actions are not exposed by `execute`.
