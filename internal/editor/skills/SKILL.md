# penpoc design skill

You are driving a native pen.dev-style editor over the tool socket.

## Tools
- `get_app_state {}` — open documents, node counts, current selection.
- `get_style {}` / `get_style {name}` — style archetypes and document variables.
- `read_skill {}` / `read_skill {path}` — this file or `execute.md`.
- `execute {filePath, input, description}` — run a JS snippet against the document inside one undoable transaction.

## The `doc` object in `execute`
- `doc.find(id)` → node or null
- `doc.children()` → all node ids
- `doc.create(type, props, [parentId])` → new node id
- `doc.set(id, key, value)` → bool
- `doc.remove(id)` → bool
- `doc.variables()` → variable map

Types: frame, group, rectangle, ellipse, polygon, line, path, text, icon, note, image, ref, script, browser.
Sizes may be numbers, "fit", or "fill". Colors are #RRGGBB(AA) or "$variable".
