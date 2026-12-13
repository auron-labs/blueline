# Designing with a design system

A design with a system attached is built from the system, not styled to look like it. Its colours, spacing, radii and type are references to the system's tokens, so the design follows when someone edits a token or switches to Dark mode. A hex or number copied from a token looks the same today and is wrong after the next change to the system, and the editor lists each one for the user to rebind by hand. This applies just as much to a system you built earlier in the same task: you know its values, and they still go into the design as references.

What to write in `execute` for colour, spacing, text and components is in `execute.md` ("With a design system attached"). This file covers reading the system, attaching one, text styles in full and the binding findings.

## Read the system first

Call `get_style {name:"document", filePath}` once for a system you work with: it returns the design's variables, modes and attached design system. Designs made with `create_design {designSystem}` for that system share its alias, tokens and components, so the one read covers them; read again for a design you did not create, whose alias, own variables or libraries may differ. `filePath` is required with several documents open. To re-read one part later, for example the tokens after an edit, add `sections` (any of `overview`, `tokens`, `textStyles`, `components`); the alias and modes always come with it. Its `designSystem` is generated from the native library, so no separate reference files are needed:
- `tokens`: every token, keyed by the exact reference to write, with its `type`, `value` (one per mode where they differ), `group` and `description`. In a design the key carries the system's alias: `"$romlin:color.surface.page"`. The bare `"$color.surface.page"` is the token's name inside the system file; in a design it resolves to nothing, and `execute` does not reject it. A token with `renamedTo` is an old name; write the new one.
- `textStyles`: named type recipes such as `heading`, `body` and `caption`, each a set of token references.
- `components`: the system's components by qualified id (`romlin:button-primary`), with notes on when to use each and its slots.
- `overview`: brand guidance. `themes` and `activeTheme`: the system's modes and the ones this design shows.

The result's `variables` and `doc.variables()` hold only the design's own variables, usually none in a design that uses a system. The system's tokens are in `designSystem.tokens`. Use the actual token references, text style names and component IDs it returns. A consumer override using `"$palette.accent"` remains local to the consumer. The library's ordered themes supply defaults; the selected preview mode is session context.

## Attaching or switching a system

A design made with `create_design {designSystem}` already has the system attached. A design with no system attached lists the project's systems as `availableDesignSystems` and has nothing to bind to: use literals, or its own variables (`get_style {name:"starter"}` returns bundled starter variables).

`attach_design_system {filePath, system}` (a system's name or `filePath`) attaches one as the editor's Choose design system does, as one undoable edit. Use it when the request wants a design on a system: to bind an unattached design, or to move a design from one system to another, which is far cheaper than rebuilding it. A design already attached switches to the new system: bindings to tokens and components the new system has by the same name move to it, and the result's `unmatched` lists the rest, which stay on the old import until you rebind them. When the request is not about the system, leave an unattached design unattached and mention that the project has a system it could use.

## Text styles

With a design system attached (or when editing the system itself), every text node takes a named text style instead of literal font sizes, weights and families: `doc.applyTextStyle(id, "caption")` sets each of the style's properties (font family, size, weight, letter spacing, colour, style, and line height when the style has it) to the style's token references and returns the property names. Pass `{fill: false}` as a third argument to keep the node's own colour: a style's colour suits the mode it was written for, and a light text colour on a canvas label is unreadable. An unknown style throws and lists the available names; a non-text node throws. In `doc.create` and `doc.createTree`, `textStyle: "caption"` does the same for a new text node; properties you also pass win over the style's. It works the same in an instance's overrides: a `descendants` entry for a text layer, text nodes in slot content, and `doc.setOverride`.

        const label = doc.create("text", {content: "Updated 2m ago", textStyle: "caption"}, card);

## Binding findings

`check_design` reports the values that should be bindings (the check loop is in `review.md`). Resolve broken bindings and detached copies in scope. For literal findings, choose bindings by role.
- `literal`: a value equal to a token in the current mode (a fill, stroke, gap, padding, cornerRadius or text value; `suggestedTokens` lists the matches). A value the person chose to keep as is is not listed: leave it a literal. `check_design {filePath, bind:true}` takes the first suggestion for every one in the design in bulk rather than per finding in `execute`; where its role is wrong for one node, set the entry of `suggestedTokens` whose role fits. It binds layers you did not touch as well, so on a design that already had findings use it when the request is to bind the design, and fix your own layers with `execute` otherwise. A value that only happens to equal a token of the wrong role (a caption's weight that matches the title's weight token) is better left as a literal than bound to it. For `padding[1]`, set the whole `padding` list with that entry replaced.

        doc.set("hero", "fill", "$romlin:color.surface.page");
        doc.set("hero", "padding", ["$romlin:space.6", "$romlin:space.4"]);  // a padding[1] finding: write the whole list
        doc.applyTextStyle("body-copy", "body");

- `missing-token`: a reference to a token the system lacks, most often one written without the alias. Use `suggestedTokens`, or the right key from `designSystem.tokens`.
- `unresolved-token`: a token the system has, but with no value in the mode this node shows; `problem` names the mode. Show a mode from `designSystem.themes` (set `theme` on the node or its frame), or give the token a value for that mode with `update_design_system`.
- `detached-instance`: a frame that copies a system component, named in `component`. Replace it with a `ref` to `component`.

The check sees only literals that equal a token in the current mode. A value you made up (a grey near the system's, `14` where the scale has `12` and `16`) passes it and is still off-system, so a clean check does not replace choosing from the tokens to begin with.
