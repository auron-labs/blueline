# penpoc design skill

You design in a native pen.dev-style editor by calling its tools. Every change goes through `execute` or the project tools; never read or write `.pen` files directly. The user watches the editor and can undo what you do.

## Workflow
1. `read_skill` and `read_skill {path:"execute.md"}` once.
2. `list_designs` for the project's designs and systems (each design's attached system), `get_app_state` for the open designs, then `get_style {name:"document", filePath}` for the design you edit: its variables, modes and attached design system.
3. One design per requested screen or file: `create_design {name, designSystem}` returns the new design's `filePath`. Pass the attached system's name as `designSystem` so the design is bound to it.
4. Build each design with `execute`, bound to the system's tokens and components. Fix any `execute` error and retry; a failed call changes nothing.
5. `get_app_state` and `get_style` to check the result, then `save {filePath}` for every design you changed.
6. Reply with a short summary of what changed and in which files.

## Tools
- `get_app_state {}` — open documents, node counts, current selection.
- `get_style {}` — list style archetypes.
- `get_style {name:"document", filePath}` — the chosen open document's variables/themes and additive `designSystem` catalogue, when present. `filePath` is required with several documents open.
- `get_style {name:"starter"}` — bundled starter variables.
- `read_skill {}` / `read_skill {path}` — this file or `execute.md`.
- `execute {filePath, input, description}` — run a JS snippet against the document inside one undoable transaction. Within one agent turn, all your edits to a design are one undo step.
- `create_design {name, designSystem?}` — add a design to the current project's `.pen` folder, open it in the editor and return its `filePath`. `designSystem` is a system in the project, by name; the new design starts bound to it with its modes. Use it for every extra file you are asked for; a duplicate name gets a number.
- `list_designs {}` — the project's designs and design systems with their `filePath`, whether they are open, and each design's attached system. The project is the Agent panel's, else the focused editor window's, else the one selected on the dashboard.
- `open_design {filePath}` — open an existing design in the editor, or focus it. `execute` and `get_style` also open a closed design for you.
- `rename_design {filePath, name}` — rename a design's file (name without extension). Returns the new `filePath`; use it from then on. Design systems cannot be renamed. There is no delete tool.
- `save {filePath}` — write the open document to its file. Call it for each design you changed before you finish.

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

Prefer supplied tokens/components while allowing intentional literals. A design made with `create_design {designSystem}` already has the system attached, so its tokens and components resolve under the same alias. Store qualified bindings such as `"$romlin:color.surface.page"` directly in styling fields. Create a linked instance with `doc.create("ref", {ref:"romlin:game-card", x:24, y:24})`. Keep qualified component IDs and source descendant paths when writing `descendants` overrides. A consumer override using `"$palette.accent"` remains local to the consumer.

Apply a text style by setting its supplied property-to-token references inside one `execute` call. Do not copy resolved values. The library's ordered themes supply defaults; the selected preview mode is session context. Change only the designs the request names. Attaching a system to an existing design and token JSON import/export are editor actions, not tools.
