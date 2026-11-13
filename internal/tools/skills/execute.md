# execute tool

`execute {filePath, input, description}` evaluates `input` as JavaScript with a `doc` binding,
inside a single undoable edit transaction. `description` (3-8 words, imperative, for example "Add pricing section") labels the undo step; without it the label is `MCP execute`. In the Agent panel, one turn's calls to a design merge into one undo step.

The examples style layers with the tokens of a design system attached under the alias `romlin`; use the references your design's `get_style {name:"document", filePath}` lists in `designSystem.tokens`. A hex colour or plain number is for a value the system has no token for (sizes, positions) or for a design with no system attached. See "Designing with a design system" in `SKILL.md`.

Example — add a rounded card surface:
    const id = doc.create("rectangle", {x: 10, y: 10, width: 100, height: 60, fill: "$romlin:color.surface.card"});
    doc.set(id, "cornerRadius", "$romlin:radius.md");

The call's `result` is the snippet's top-level `return` value or, without one, the value of its last expression. Return plain data (ids, numbers, strings, arrays, objects).

    const id = doc.create("frame", {width: 100, height: 100});
    return {id, bounds: doc.bounds(id)};

A node takes the `id` you pass in its props, which must be unused in the design and free of `/` and `:`; without one it gets a generated id such as `frame-3`. Choose ids for components and the layers inside them (`button-primary`, `button-primary-label`): designs place a component by `alias:id` and address its layers by id paths, so readable ids keep both readable. `doc.set` cannot change a node's `id`, `type` or `children`.

A `frame` created without `layout` gets `layout: "none"`, so its children keep their own `x` and `y`; pass `layout: "horizontal"` or `"vertical"` for auto layout. `doc.create` throws when `type` or `props` is missing or invalid, or when the parent id does not exist.

Text sizes itself to its content unless `width`/`height` is set. `textGrowth` is one of `auto` (the default; no wrapping), `fixed-width` (wraps at `width`; height follows) or `fixed-width-height` (wraps in the fixed box). Any other value throws.

To build a whole subtree in one call, use `doc.createTree(parentId | null, spec)`, where `spec` is `{type, ...props, children: [spec]}`. Child `x`/`y` are relative to their parent. It goes through `doc.create` for each node, returns the root id, and highlights every new layer.

    const card = doc.createTree(null, {type: "frame", x: 0, y: 0, width: 240, height: 120, fill: "$romlin:color.surface.card", children: [
      {type: "text", x: 16, y: 16, content: "Title", textStyle: "heading"},
      {type: "rectangle", x: 16, y: 56, width: 208, height: 40, cornerRadius: "$romlin:radius.md", fill: "$romlin:color.surface.muted"}]});

On failure, the response error describes the problem and prints an `editId`; nothing is committed. Retry with `edits` and that `editId` instead of resending `input`: `execute {filePath, editId, edits: [{find, replace, all?}]}`. Edits apply in order to the failed snippet, each `find` must match exactly once unless `all` is true, and the patched snippet runs from scratch. If it fails again, patch further under the same `editId`. Never send `editId` with `input`.

Example — a section built from an attached system: token-bound layout, text styles and a linked component:

    const section = doc.createTree(null, {type: "frame", x: 0, y: 0, width: 390, height: "fit_content", layout: "vertical",
      gap: "$romlin:space.4", padding: ["$romlin:space.6", "$romlin:space.4"], fill: "$romlin:color.surface.page", children: [
        {type: "text", content: "Recently played", textStyle: "heading"},
        {type: "text", content: "Pick up where you left off", textStyle: "body", fill: "$romlin:color.text-muted"},
        {type: "ref", ref: "romlin:game-card", width: "fill_container"}]});

Connect literals to tokens with `check_design {filePath, bind:true}` rather than per finding in `execute`; fix what it still reports by hand. For a single case, set the token from a finding's `suggestedTokens`, and bind existing text to a style:

    doc.set("hero", "fill", "$romlin:color.surface.page");
    doc.set("hero", "padding", ["$romlin:space.6", "$romlin:space.4"]);  // a padding[1] finding: write the whole list
    doc.applyTextStyle("body-copy", "body");

Use the actual token references, text style names and component IDs returned by `get_style {name:"document", filePath}`. `doc.find` reads serialized nodes; it does not expand component descendants. To override an instance's nested Button label, set its `descendants` map, preserving any existing overrides:

    doc.set(id, "descendants", {"nested-button/button-label": {content: "Continue"}});

`check_design` also reports `low-contrast` (text whose colour is under 4.5:1 against the nearest filled ancestor, or the white canvas, 3:1 for large text; fix the text fill, or pass `{fill: false}` to `applyTextStyle` for labels outside the system's surfaces) and `generated-id` (a reusable component or its layers still named `frame-4`, `ref-14`: give them readable ids at creation, `id: "button-label"`, so overrides and `descendants` paths are legible). `bind:true` does not change either.

## Layout, clipping and effects

- `justifyContent` (main axis) is `start` (default), `center`, `end`, `space_between` or `space_around`; `alignItems` (cross axis) is `start` (default), `center` or `end`. They apply to frames with `layout: "horizontal"` or `"vertical"`.
- `clip: true` on a frame clips its children to its bounds (and rounded corners).
- `effect` is one effect object or a list. A drop shadow is `{type: "shadow", shadowType: "outer", offset: {x: 0, y: 4}, blur: 8, color: "#00000040"}`; `shadowType: "inner"` draws inside the shape. Layer blur is `{type: "blur", radius: 8}` and background blur `{type: "background_blur", radius: 8}`. Set `enabled: false` to hide one.

        doc.create("rectangle", {width: 200, height: 80, fill: "$romlin:color.surface.card", cornerRadius: "$romlin:radius.lg",
          effect: {type: "shadow", shadowType: "outer", offset: {x: 0, y: 4}, blur: 12, color: "#00000033"}});

## Text styles

With a design system attached (or when editing the system itself), every text node takes a named text style instead of literal font sizes, weights and families: `doc.applyTextStyle(id, "caption")` sets each of the style's properties (font family, size, weight, letter spacing, colour, style, and line height when the style has it) to the style's token references and returns the property names. Pass `{fill: false}` as a third argument to keep the node's own colour: a style's colour suits the mode it was written for, and a light text colour on a canvas label is unreadable. An unknown style throws and lists the available names; a non-text node throws. In `doc.create` and `doc.createTree`, `textStyle: "caption"` does the same for a new text node; properties you also pass win over the style's. It works the same in an instance's overrides: a `descendants` entry for a text layer, text nodes in slot content, and `doc.setOverride`.

        const label = doc.create("text", {content: "Updated 2m ago", textStyle: "caption"}, card);

## Strokes

`stroke` is what paints the outline: a colour, a `$variable`, a fill object or a list of them. Its width, alignment, cap and join are separate properties of the node.

    doc.create("rectangle", {width: 100, height: 60, stroke: "$romlin:color.border", strokeWidth: 1, strokeAlignment: "inner"});

`strokeWidth` is a number or per-side `{top, right, bottom, left}`. `strokeAlignment` is `inner`, `center` or `outer`. `stroke: {fill, thickness}` is not a stroke and throws.

## Components and instances

A component origin is a node with `reusable: true`, set at creation or later; any node type works, and a frame is typical. Instances are `ref` nodes whose `ref` is the origin's id (`alias:id` for a component of an attached library). An origin may contain instances of other origins, and instances of the outer one inherit the nested content.

    const button = doc.create("frame", {reusable: true, layout: "horizontal", padding: "$romlin:space.3", fill: "$romlin:color.brand"});
    const label = doc.create("text", {content: "Button", textStyle: "label", fill: "$romlin:color.on-brand"}, button);
    const card = doc.create("frame", {layout: "vertical", width: 300, height: 200});
    doc.set(card, "reusable", true);                      // turn an existing node into an origin
    const action = doc.create("ref", {ref: button}, card); // nested component
    const inst = doc.create("ref", {ref: card, x: 40, y: 40});
    doc.setOverride(inst, action + "/" + label, {content: "Continue"});  // see Instance overrides below

Instances render the origin's current content, so edit the origin to change every instance. Fill a slot through the instance's `descendants` (see Slots).

## Component libraries

A design that has used a project library (`use_library`) places its components by `ref: "<alias>:<component id>"`, exactly like components of an attached design system: `doc.create("ref", {ref: "kit:button", x: 24, y: 24})`. The alias and ids are in `use_library`'s result and in `get_style`'s `libraries`. Override an instance's text or props with `doc.setOverride` as for any instance. A library's tokens are bound to the design system outside `execute`, with `bind_library_tokens`; the instances then render the design system's values and follow its modes.

When you build a library's own components (the file `create_library` returns), style them with its contract variables, `"$primary"`, `"$radius"`, rather than literal values, so a design system can theme them: `doc.create("frame", {reusable: true, name: "Button", cornerRadius: "$radius", fill: "$primary", ...})`. Components may use private variables that are not in the contract; these keep their own values.

## Slots

A slot is an empty frame inside a component origin (`reusable: true`) that instances may fill. Mark one with `doc.set(frameId, "slot", ["button", "romlin:icon-button"])`: the list holds suggested component ids (qualified with the library alias for attached systems) and may be empty; `doc.set(frameId, "slot", false)` removes slot status. Suggestions guide what belongs there and do not restrict it. Read them with `doc.get(frameId, "slot")`, or for every component of an attached system from `get_style {name:"document"}`, where each `designSystem.components` entry lists its `slots` by frame id. To fill a slot in an instance, write the content as the slot's `children` in the instance's `descendants` map: `doc.set(instanceId, "descendants", {"body": {children: [{type: "ref", ref: "button", id: "cta", width: "fill_container", height: "fill_container"}]}})`, keeping any other overrides.

## Inspecting and restructuring

Layout is computed from the design as it stands inside the call, so read bounds after creating or changing nodes.

    const col = doc.create("frame", {x: 100, y: 200, width: 200, layout: "vertical", gap: 8, padding: 10});
    const row = doc.create("rectangle", {width: "fill_container", height: 30}, col);
    doc.bounds(row);                 // {x: 110, y: 210, width: 180, height: 30}
    doc.get(row);                    // {id, type, width, height, ..., children: [ids]}
    doc.get(row, "width");           // "fill_container"

- `doc.bounds(id)` is `{x, y, width, height}` in document coordinates after layout, or `null`. Pass an array of ids for a map by id. A node inside an instance is addressed by the instance id and a path from `doc.descendants`, such as `"card-1/nested-button/button-label"`.
- `doc.tree([id], [depth], [{props}])` is a compact outline for finding your way around a large design: each entry has `id`, `type`, `name`, a text layer's `content`, and `children` down to `depth` (default 2), below which it has `childCount` instead. Without an id it covers the whole design. Pass a child's id to go deeper. `props: ["fill", "width"]` adds those properties to every entry (as stored, so tokens stay `$refs`); `props: true` adds all of them except `children`. Use it instead of writing your own walker over `doc.get`.
- To grow a fixed-height parent when a child grows, use `doc.resizeHeight(id, height)`, not hand-summed heights: it sets the node's height and adds the same change to every ancestor with a fixed height, returning the ids it changed. Layers below it in a frame without auto layout stay where they are; move them with `doc.move`.
- `doc.scale(idOrIds, factor, [{anchor}])` makes a layer bigger or smaller the way the scale tool does: children, type size, spacing, radii, strokes and effects all scale, and it returns the new bounds (one object for an id, a map by id for a list). `anchor` is the fixed point: `"topLeft"` of the targets (default), `"center"` or `{x, y}`. Use `scale` for "make it bigger/smaller"; resizing a frame only adds empty space. Values bound to a token (`$space.md`, a text style's size) are not scaled, so on a design that uses a system the bound parts stay put: scale the system's tokens instead with `update_design_system` `scaleTokens`. Instances scale through overrides, not by changing their component.
- `doc.get(id)` is the node's stored properties plus `id`, `type` and its child ids; `doc.get(id, key)` is one of those values (variable references stay as written).
- `doc.move(id, x, y)` sets `x` and `y`. They are relative to the parent, and children of an auto layout frame ignore them; use `reorder` there.
- `doc.reparent(id, parentId|null, [index])` moves a node under another parent (`null` = top level), at the end unless `index` is given. `x` and `y` are kept as written, so the node may move on the canvas.
- `doc.reorder(id, index)` moves a node to `index` among its siblings; later siblings shift. Z-order and auto layout order follow this order.
- Moving a node into itself, its descendant or an instance is rejected.

These throw on an unknown id or invalid change, and nothing is committed.

Instance overrides live in the instance's `descendants` map, keyed by path. Use these instead of rewriting the map:

    doc.descendants(id);                                   // [{path: "button", type: "ref"}, {path: "button/button-label", type: "text"}, ...]
    doc.setOverride(id, "button/button-label", {content: "Continue"});  // merges into any existing override
    doc.override(id, "button/button-label");               // {content: "Continue"} or null
    doc.clearOverride(id, "button/button-label", "content"); // remove listed properties
    doc.clearOverride(id, "button/button-label");          // remove the whole override

`setOverride` rejects a path that does not exist in the instance and the keys `id`, `type` and `children`; replace a descendant's type or children by writing the `descendants` map with `doc.set`.

The other `doc` methods are listed in `SKILL.md`. There are no attach-system, token-import or multi-document transaction methods in `doc`; use `create_design` for another file and the `save` tool to write a design.

## Combining shapes and outlining strokes

    const ring = doc.boolean("subtract", [disc, hole]);   // disc minus hole
    const line = doc.outlineStroke(arrow);                // the arrow's stroke as a filled path

- `doc.boolean(op, ids)` merges two or more rectangles, ellipses (including arcs and rings), polygons or paths into one `path` layer and returns its id. `op` is `union`, `subtract`, `intersect` or `exclude`. The shapes are deleted; the result sits where the bottom-most shape was (same parent and z-order) and takes its fill, stroke and effects. `subtract` removes every other shape from the bottom-most one. Rotation and flips are applied to the geometry, so the result has none.
- `doc.outlineStroke(id)` turns the shape's stroke into a filled `path` layer just above it, using the stroke's width, cap, join and (for rectangles) inside, centre or outside alignment. The stroke's paint, including a `$token`, becomes the new layer's `fill`. The shape keeps its fill and loses its stroke; a shape with no fill is replaced.
- Curves are flattened to 0.01 units, so results are polylines. Text, icons, frames and anything inside a component instance cannot be combined or outlined. Both throw, changing nothing, when the shapes do not overlap (`intersect`), nothing is left, or the shape has no stroke.
- In an auto layout parent the result gets `layoutPosition: "absolute"` so it stays where the shapes were.
