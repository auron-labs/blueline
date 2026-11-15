# Designing with a design system

A design with a system attached is built from the system, not styled to look like it. Its colours, spacing, radii and type are references to the system's tokens, so the design follows when someone edits a token or switches to Dark mode. A hex or number copied from a token looks the same today and is wrong after the next change to the system, and the editor lists each one for the user to rebind by hand. This applies just as much to a system you built earlier in the same task: you know its values, and they still go into the design as references.

Build the design with `execute` (`execute.md`); a failed call changes nothing.

## Read the system first

Call `get_style {name:"document", filePath}` for each design you edit, including one you just created: its variables, modes and attached design system. `filePath` is required with several documents open. Its `designSystem` is generated from the native library, so no separate reference files are needed:
- `tokens`: every token, keyed by the exact reference to write, with its `type`, `value` (one per mode where they differ), `group` and `description`. In a design the key carries the system's alias: `"$romlin:color.surface.page"`. The bare `"$color.surface.page"` is the token's name inside the system file; in a design it resolves to nothing, and `execute` does not reject it. A token with `renamedTo` is an old name; write the new one.
- `textStyles`: named type recipes such as `heading`, `body` and `caption`, each a set of token references.
- `components`: the system's components by qualified id (`romlin:button-primary`), with notes on when to use each and its slots.
- `overview`: brand guidance. `themes` and `activeTheme`: the system's modes and the ones this design shows.

The result's `variables` and `doc.variables()` hold only the design's own variables, usually none in a design that uses a system. The system's tokens are in `designSystem.tokens`. Use the actual token references, text style names and component IDs it returns.

A design made with `create_design {designSystem}` already has the system attached, so its tokens and components resolve under the same alias. A design with no system attached lists the project's systems as `availableDesignSystems` and has nothing to bind to: use literals, or its own variables (`get_style {name:"starter"}` returns bundled starter variables). Say in your summary that the project has a system and suggest linking it instead of silently hard-coding values; `attach_design_system {filePath, system}` (a system's name or `filePath`) attaches one as the editor's Choose design system does, undoable, and a design already attached switches to the new system: bindings to tokens and components the new system has by the same name move to it, and the result's `unmatched` lists the rest, which stay on the old import until you rebind them. Switch a design this way instead of rebuilding it. A consumer override using `"$palette.accent"` remains local to the consumer. The library's ordered themes supply defaults; the selected preview mode is session context. Change only the designs the request names.

## What to write in `execute`

The alias `romlin` and these token names are examples; use the keys `get_style` returned.
- **Colour** (`fill`, `stroke`, an icon's `fill`): the token whose role fits, as in `fill: "$romlin:color.surface.card"`. Choose by role, from the token's name, group and description, not by value: a surface takes a surface token, and text on a brand fill takes the matching on-colour token.
- **Spacing and radius** (`gap`, `padding`, `cornerRadius`): `gap: "$romlin:space.3"`, `padding: ["$romlin:space.4", "$romlin:space.6"]`, `cornerRadius: "$romlin:radius.md"`. Choose a step from the scale rather than picking a number and looking for a token afterwards.
- **Text**: a text style, with `textStyle: "body"` in `doc.create` or `doc.createTree`, or `doc.applyTextStyle(id, "body")` on an existing node. It binds family, size, weight, spacing, line height and colour together, so do not set `fontSize`, `fontWeight` or `fontFamily` yourself. A property passed beside `textStyle` wins, which is how a muted or on-brand label gets its colour: `{textStyle: "body", fill: "$romlin:color.text-muted"}`.
- **Components**: when the system has a component for the element (a button, input or card), place an instance with `doc.create("ref", {ref: "romlin:button-primary", x: 24, y: 24})` and change its text with `doc.setOverride` (`components.md`). Do not rebuild it from frames.

Literals are right for what a system does not tokenise: `x`, `y`, `width`, `height`, and one-off artwork such as an illustration's colours. When the design needs a value in a role the system covers but has no token for (a warning colour, a spacing step between two others), use the nearest token if it serves. If none does and the request has you building or editing the system, add the token with `update_design_system` (`design-system-editing.md`), `save` the system and bind to it. Otherwise write the literal and name it in your summary.

## Text styles

With a design system attached (or when editing the system itself), every text node takes a named text style instead of literal font sizes, weights and families: `doc.applyTextStyle(id, "caption")` sets each of the style's properties (font family, size, weight, letter spacing, colour, style, and line height when the style has it) to the style's token references and returns the property names. Pass `{fill: false}` as a third argument to keep the node's own colour: a style's colour suits the mode it was written for, and a light text colour on a canvas label is unreadable. An unknown style throws and lists the available names; a non-text node throws. In `doc.create` and `doc.createTree`, `textStyle: "caption"` does the same for a new text node; properties you also pass win over the style's. It works the same in an instance's overrides: a `descendants` entry for a text layer, text nodes in slot content, and `doc.setOverride`.

        const label = doc.create("text", {content: "Updated 2m ago", textStyle: "caption"}, card);

## Binding findings

`check_design` reports the values that should be bindings (the check loop is in `review.md`). A design is finished when it reports no `literal`, `missing-token` or `detached-instance` findings:
- `literal`: a value equal to a token in the current mode (a fill, stroke, gap, padding, cornerRadius or text value; `suggestedTokens` lists the matches). `check_design {filePath, bind:true}` takes the first suggestion for every one in bulk rather than per finding in `execute`; where its role is wrong for one node, set the entry of `suggestedTokens` whose role fits. For `padding[1]`, set the whole `padding` list with that entry replaced.

        doc.set("hero", "fill", "$romlin:color.surface.page");
        doc.set("hero", "padding", ["$romlin:space.6", "$romlin:space.4"]);  // a padding[1] finding: write the whole list
        doc.applyTextStyle("body-copy", "body");

- `missing-token`: a reference to a token the system lacks, most often one written without the alias. Use `suggestedTokens`, or the right key from `designSystem.tokens`.
- `detached-instance`: a frame that copies a system component, named in `component`. Replace it with a `ref` to `component`.

The check sees only literals that equal a token in the current mode. A value you made up (a grey near the system's, `14` where the scale has `12` and `16`) passes it and is still off-system, so a clean check does not replace choosing from the tokens to begin with.
