# Editing a design system

Use `update_design_system {filePath, operations}` on a `.lib.ble` file. It returns only the entries the operations changed (`changed`) with their resulting values, and the names they removed (`removed`), not the whole system; re-read a part with `get_style {name:"document", filePath, sections:["tokens"]}`. Never edit a system with `execute`, except its reusable components (frames with `reusable: true`), which are ordinary artwork there (`components.md`).

## When to change tokens and modes

A token or mode is shared: a change shows at once in every design attached to the system (`list_designs` shows which). Make the change when that is what the request asks for, such as a rebrand, a darker palette, a new mode, a rescale or a colour that is wrong everywhere, and name the tokens and modes you changed in your summary. When the request is about one design, fix it inside that design, with another token or a literal the system has no token for, instead of changing a token other designs share. If a token change is the only good fix there, say what you would change and ask first.

## Creating and deleting a system

- `create_design_system {title}` adds an empty design system to the project, opens it and returns its `filePath` and the `designSystem` name to pass to `create_design`. A name the project already uses is refused. Read `color.md` before choosing colour tokens for a new system: its neutrals stay true or cool grey. Read `typography.md` before choosing its text styles and `layout.md` before choosing its spacing scale.
- `delete_design_system {filePath}` deletes a system. The user is asked first, is told which designs use it, and may decline. Designs that use it are left as they are and lose its tokens and components, so delete one only when the user asked you to, and say in your summary that you did.

## Operations

The operations apply in order as one undoable edit. If one fails, nothing changes and the error names its index, so fix that operation and send the whole list again. Each operation must leave every token, text style and binding resolving in every mode, so order them: add a token before aliasing it, rebind before removing. The result lists the system's tokens, modes, text styles and components; check it.

`axis` is optional while the system has one mode axis; the first mode of an axis is its default.
- `{op:"addToken", name, type:"color"|"number"|"string"|"boolean", value?, values?, group?, description?}`, where `values` is `{ModeName: value}`.
- `{op:"setToken", name, value?, values?, group?, description?}`; `value` replaces every mode's value, `values` sets only the modes it names.
- `{op:"renameToken", from, to}` rewrites bindings inside the system and in every design in the project that imports it (under any alias, including instance overrides). Each such design is opened in Blueline and changed in one undoable edit; the result lists them in `renamedIn`. The old name stays in the system as an alias, so designs outside the project still resolve. Pass `consumers:false` beside `operations` to rename in the system alone.
- `{op:"removeToken", name}` is refused while something in the system uses the token. It never changes designs: the result's `stillReferencedBy` lists the designs (`token`, `filePath`, `nodes`) that still bind it, so rebind them (with `execute`) or tell the user.
- `{op:"addMode", name, axis?, copyFrom?}`, `{op:"removeMode", name, axis?}`.
- `{op:"setTextStyle", name, group?, description?, properties?}` with `properties` such as `{fontSize:16, fontWeight:700, fill:"$color.text"}`. Each value is stored in the style's own token (`type.<name>.size`, `type.<name>.color`, ...), a `$token` reference as an alias to that token; `{op:"removeTextStyle", name}`.
- `{op:"setOverview", text}`, `{op:"setComponentNote", component, text?, group?}`.
- `{op:"scaleTokens", prefix|group, factor, round?}` multiplies every number token under `prefix` (`"space"` takes `space` and `space.*`) or in catalogue `group`, in every mode, and rounds to a multiple of `round` (default 1). Use it for a proportional rescale such as `{prefix:"space", factor:1.25, round:4}`. It changes token values in every design that uses the system (see above). Non-number tokens in the selection are an error.

A value is a literal (`"#1F6FEB"`, `16`) or an alias to a token of the same type (`"$color.brand"`). Example:

```json
{"filePath": "/proj/.blueline/Brand.lib.ble", "operations": [
  {"op": "addMode", "name": "Light"},
  {"op": "addMode", "name": "Dark", "copyFrom": "Light"},
  {"op": "addToken", "name": "color.brand", "type": "color", "value": "#1F6FEB", "group": "Colors"},
  {"op": "addToken", "name": "color.page", "type": "color", "values": {"Light": "#EEEEEE", "Dark": "#111111"}, "group": "Colors"},
  {"op": "addToken", "name": "color.action", "type": "color", "value": "$color.brand"},
  {"op": "setTextStyle", "name": "heading", "properties": {"fontSize": 28, "fontWeight": 700, "fill": "$color.brand"}},
  {"op": "setOverview", "text": "Dispatch board for a courier firm. Headings in Barlow Condensed 600; surfaces separated by a surface step, never a border; the accent on the primary action and the selected row only."}
]}
```

## Tokens as JSON

`import_tokens {filePath, tokens, mode?}` and `export_tokens {filePath, mode?}` move W3C design tokens JSON (an object; the default mode unless `mode` is named) into and out of a design system. Import reports what it skipped; invalid JSON changes nothing. For CSS custom properties, see `design-system-from-code.md`.

## Effect on designs

Open designs that use the system show its unsaved edits at once; `save` the system to keep them. After a rename, `save` the designs in `renamedIn` too. Designs created with `create_design {designSystem}` see the system's unsaved edits as well. Changing a system component also changes every instance at once (`components.md`).
