# execute tool

`execute {filePath, input, description}` evaluates `input` as JavaScript with a `doc` binding, inside a single undoable edit transaction. `description` (3-8 words, imperative, for example "Add pricing section") labels the undo step; without it the label is `MCP execute`. In the Agent panel, one turn's calls to a design merge into one undo step.

Send exactly one of `input`, `inputFile`, or `editId` with `edits`. `inputFile` is the absolute path of a JavaScript file that runs exactly as `input` would; use it for a snippet too large to send inline, such as a generated `doc.createTree` spec. From a shell, `maquette-cli exec <file.mqt> <script.js|->` runs one snippet on a design file and saves it; when you are already connected over MCP, prefer `inputFile`, which keeps the work in one process.

Code you need in several calls, such as a function that builds a nav item or a table row, goes in `define_helpers {name, source}` once: its source runs before each later `execute` snippet in this session with that call's `doc`, so the snippet can call its functions. Do not redeclare a helper's top-level names in a snippet, and never store code in a design.

The examples style layers with the tokens of a design system attached under the alias `romlin`; use the references your design's `get_style {name:"document", filePath}` lists in `designSystem.tokens`. A hex colour or plain number is for a value the system has no token for (sizes, positions) or for a design with no system attached. See `design-system.md`.

Example: add a rounded card surface.

    const id = doc.create("rectangle", {x: 10, y: 10, width: 100, height: 60, fill: "$romlin:color.surface.card"});
    doc.set(id, "cornerRadius", "$romlin:radius.md");

The call's `result` is the snippet's top-level `return` value or, without one, the value of its last expression. Return plain data (ids, numbers, strings, arrays, objects).

    const id = doc.create("frame", {width: 100, height: 100});
    return {id, bounds: doc.bounds(id)};

## The `doc` object

Methods used for building. The others are in `restructure.md` (`tree`, `resizeHeight`, `scale`, `move`, `reparent`, `reorder`, `clone`, `boolean`, `outlineStroke`), `components.md` (`descendants`, `override`, `setOverride`, `clearOverride`) and `design-system.md` (`applyTextStyle`). `doc` has no attach-system, token-import or multi-document transaction methods; use `attach_design_system` to switch a design's system, `create_design` for another file and the `save` tool to write a design.

- `doc.create(type, props, [parentId])` returns the new node id. It throws when `type` or `props` is missing or invalid, or when the parent id does not exist.
- `doc.createTree(parentId | null, spec)` builds a whole subtree in one call. `spec` is `{type, ...props, children: [spec]}`; child `x`/`y` are relative to their parent. It goes through `doc.create` for each node, returns the root id, and highlights every new layer.
- `doc.set(id, key, value)` returns a bool. It cannot change a node's `id`, `type` or `children`.
- `doc.remove(id)` returns a bool.
- `doc.find(id)` is the node as it is written in the `.mqt` file (`id`, `type`, properties, nested `children`), or null. It reads serialized nodes; it does not expand component descendants.
- `doc.children([id])` lists a node's direct child ids, or the top-level layers without an id; `doc.nodes()` is every node id in the design, flattened. `x`/`y` in `doc.create`, `doc.createTree` and `doc.move` are relative to the parent.
- `doc.get(id)` is the node's stored properties plus `id`, `type` and its child ids; `doc.get(id, key)` is one of those values (variable references stay as written).
- `doc.variables()` is the design's own variable map.
- `doc.bounds(id)` is `{x, y, width, height}` in document coordinates after layout, or `null`. Pass an array of ids for a map by id. A node inside an instance is addressed by the instance id and a path from `doc.descendants`, such as `"card-1/nested-button/button-label"`.

Layout is computed from the design as it stands inside the call, so read bounds after creating or changing nodes.

    const col = doc.create("frame", {x: 100, y: 200, width: 200, layout: "vertical", gap: 8, padding: 10});
    const row = doc.create("rectangle", {width: "fill_container", height: 30}, col);
    doc.bounds(row);                 // {x: 110, y: 210, width: 180, height: 30}
    doc.get(row);                    // {id, type, width, height, ..., children: [ids]}
    doc.get(row, "width");           // "fill_container"

## Ids and node types

A node takes the `id` you pass in its props, which must be unused in the design and free of `/` and `:`; without one it gets a generated id such as `frame-3`. Choose ids for components and the layers inside them (`button-primary`, `button-primary-label`): designs place a component by `alias:id` and address its layers by id paths, so readable ids keep both readable.

Types: `frame`, `group`, `rectangle`, `ellipse`, `polygon`, `path`, `text`, `icon`, `note`, `ref`, `script`, `browser`. Any other type, `line` and `image` included, makes the call fail when it commits.

- A line is a `path` with `geometry` set to an SVG path and a `stroke`: `doc.create("path", {geometry: "M0 0 L120 0", width: 120, height: 0, stroke: "$romlin:color.border", strokeWidth: 1})`. A thin `rectangle` also works as a divider.
- An image is a `rectangle` (or `frame`) with an image fill: `doc.create("rectangle", {width: 320, height: 200, fill: {type: "image", url: "./photo.png", mode: "cover"}})`. `mode` is `cover`, `contain` or `stretch`; the fill may also take `opacity`, and a fill list can stack an image with colours. `url` is a file path, relative to the design's folder or absolute; `http(s)` URLs are not fetched, so a remote image does not render. There is no tool that creates image files for you: use a file already in the project, or place a screenshot of a page with `browser` `screenshot-to-canvas` (`browser.md`), which adds a `rectangle` with an image fill.

A `frame` created without `layout` gets `layout: "none"`, so its children keep their own `x` and `y`; pass `layout: "horizontal"` or `"vertical"` for auto layout.

Sizes may be numbers, `"fit_content"` or `"fill_container"`. Colours are a token reference (`"$alias:token"` for the attached system, `"$variable"` for the design's own variables) or, where no token applies, #RRGGBB(AA).

## Text

Text sizes itself to its content unless `width`/`height` is set. `textGrowth` is one of `auto` (the default; no wrapping), `fixed-width` (wraps at `width`; height follows) or `fixed-width-height` (wraps in the fixed box). Any other value throws. Text `content` is always literal, so a label such as `$type.body.family` is fine and is never read as a token. Text styles of a design system: see `design-system.md`.

## Building a subtree

    const card = doc.createTree(null, {type: "frame", x: 0, y: 0, width: 240, height: 120, fill: "$romlin:color.surface.card", children: [
      {type: "text", x: 16, y: 16, content: "Title", textStyle: "heading"},
      {type: "rectangle", x: 16, y: 56, width: 208, height: 40, cornerRadius: "$romlin:radius.md", fill: "$romlin:color.surface.muted"}]});

A section built from an attached system: token-bound layout, text styles and a linked component.

    const section = doc.createTree(null, {type: "frame", x: 0, y: 0, width: 390, height: "fit_content", layout: "vertical",
      gap: "$romlin:space.4", padding: ["$romlin:space.6", "$romlin:space.4"], fill: "$romlin:color.surface.page", children: [
        {type: "text", content: "Recently played", textStyle: "heading"},
        {type: "text", content: "Pick up where you left off", textStyle: "body", fill: "$romlin:color.text-muted"},
        {type: "ref", ref: "romlin:game-card", width: "fill_container"}]});

## Failure and retry

On failure, the response error describes the problem and prints an `editId`; nothing is committed. Retry with `edits` and that `editId` instead of resending `input` or `inputFile`: `execute {filePath, editId, edits: [{find, replace, all?}]}`. Edits apply in order to the failed snippet, each `find` must match exactly once unless `all` is true, and the patched snippet runs from scratch. If it fails again, patch further under the same `editId`. Never send `editId` with `input` or `inputFile`.

## Layout, clipping and effects

- `justifyContent` (main axis) is `start` (default), `center`, `end`, `space_between` or `space_around`; `alignItems` (cross axis) is `start` (default), `center` or `end`. They apply to frames with `layout: "horizontal"` or `"vertical"`.
- `clip: true` on a frame clips its children to its bounds (and rounded corners).
- `effect` is one effect object or a list. A drop shadow is `{type: "shadow", shadowType: "outer", offset: {x: 0, y: 4}, blur: 8, color: "#00000040"}`; `shadowType: "inner"` draws inside the shape. Layer blur is `{type: "blur", radius: 8}` and background blur `{type: "background_blur", radius: 8}`. Set `enabled: false` to hide one.

        doc.create("rectangle", {width: 200, height: 80, fill: "$romlin:color.surface.card", cornerRadius: "$romlin:radius.lg",
          effect: {type: "shadow", shadowType: "outer", offset: {x: 0, y: 4}, blur: 12, color: "#00000033"}});

## Strokes

`stroke` is what paints the outline: a colour, a `$variable`, a fill object or a list of them. Its width, alignment, cap and join are separate properties of the node.

    doc.create("rectangle", {width: 100, height: 60, stroke: "$romlin:color.border", strokeWidth: 1, strokeAlignment: "inner"});

`strokeWidth` is a number or per-side `{top, right, bottom, left}`. `strokeAlignment` is `inner`, `center` or `outer`. `stroke: {fill, thickness}` is not a stroke and throws.

## Icons

    doc.create("icon", {icon: "shopping-cart", library: "lucide", width: 24, height: 24, fill: "$romlin:color.ink"})

`library` is one of `lucide` (the default, also used for `feather`; about 1,900 stroke icons with kebab-case names such as `arrow-right`, `circle-check`, `house`; older names such as `home`, `edit` and `alert-circle` resolve to their current icon), `Material Symbols Outlined`, `Material Symbols Rounded`, `Material Symbols Sharp` (about 3,900 icons each at weight 400, named like Google's, e.g. `arrow_back`, `home`, `check_circle`, plus `-fill` variants such as `favorite-fill`) or `phosphor` (about 1,500 icons, kebab-case such as `arrow-left`, `house`). Names are case-insensitive and `_` and `-` are interchangeable. `fill` is the icon colour, a token of the attached system like any other colour. `weight` (100-700) only changes Phosphor, which draws thin below 200, light below 350, regular up to 500 and bold above; it is ignored by the other libraries. A name the library lacks, or any other library, draws as a dashed `?` box and `check_design` reports it as `unknown-icon` with similar names.
