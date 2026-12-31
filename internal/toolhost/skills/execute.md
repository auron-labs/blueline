# execute tool

`execute {filePath, input, description}` evaluates `input` as JavaScript or TypeScript with a `doc` binding, inside a single undoable edit transaction. Types are stripped, not checked, and snippets run in strict mode, so assigning to an undeclared variable throws. `description` (3-8 words, imperative, for example "Add pricing section") labels the undo step; without it the label is `MCP execute`. In the Agent panel, one turn's calls to a design merge into one undo step.

Send exactly one of `input`, `inputFile`, or `editId` with `edits`. `inputFile` is the absolute path of a JavaScript or TypeScript file that runs exactly as `input` would; use it for a snippet too large to send inline, such as a generated `doc.createTree` spec. From a shell, `blueline-cli exec <file.ble> <script.js|script.ts|->` runs one snippet on a design file and saves it; when you are already connected over MCP, prefer `inputFile`, which keeps the work in one process.

Code you need in several calls, such as a function that builds a nav item or a table row, goes in `define_helpers {name, source}` once: its source runs before each later `execute` snippet in this session with that call's `doc`, so the snippet can call its functions. Helpers run in the order you first define them, so define shared constants before the helpers that use them. Do not redeclare a helper's top-level names in a snippet. Helpers live in the session; keep code out of the design itself, where it would be saved with the file.

The examples style layers with the tokens of a design system attached under the alias `romlin`; yours are the references `get_style {name:"document", filePath}` lists in `designSystem.tokens`. See "With a design system attached" below.

Example: add a rounded card surface.

    const id = doc.create("rectangle", {x: 10, y: 10, width: 100, height: 60, fill: "$romlin:color.surface.card"});
    doc.set(id, "cornerRadius", "$romlin:radius.md");

The call's `result` is the snippet's top-level `return` value or, without one, the value of its last expression. Return plain data (ids, numbers, strings, arrays, objects).

    const id = doc.create("frame", {width: 100, height: 100});
    return {id, bounds: doc.bounds(id)};

## The `doc` object

Methods for reading, building and rearranging. The others are in `restructure.md` (`resizeHeight`, `scale`, `boolean`, `outlineStroke`), `components.md` (`descendants`, `override`, `setOverride`, `clearOverride`) and `design-system.md` (`applyTextStyle` in full). `doc` has no attach-system, token-import or multi-document transaction methods; use `attach_design_system` to switch a design's system, `create_design` for another file, `create_art` for artwork, `import_svg` for SVG markup, `place_art` for artwork from an art file and the `save` tool to write a design.

- `doc.create(type, props, [parentId])` returns the new node id. It throws when `type` or `props` is missing or invalid, or when the parent id does not exist.
- `doc.createTree(parentId | null, spec)` builds a whole subtree in one call. `spec` is `{type, ...props, children: [spec]}`; child `x`/`y` are relative to their parent. It goes through `doc.create` for each node, returns the root id, and highlights every new layer.
- `doc.set(id, key, value)` returns a bool. It cannot change a node's `id`, `type` or `children`. `doc.set(id, key, value, {breakpoint})` overrides the property at a screen's breakpoint instead (`responsive.md`).
- `doc.remove(id)` returns a bool.
- `doc.find(id)` is the node as it is written in the `.ble` file (`id`, `type`, properties, nested `children`), or null. It reads serialized nodes; it does not expand component descendants.
- `doc.children([id])` lists a node's direct child ids, or the top-level layers without an id; `doc.nodes()` is every node id in the design, flattened. `x`/`y` in `doc.create`, `doc.createTree` and `doc.move` are relative to the parent.
- `doc.get(id)` is the node's stored properties plus `id`, `type` and its child ids; `doc.get(id, key)` is one of those values (variable references stay as written).
- `doc.variables()` is the design's own variable map.
- `doc.bounds(id)` is `{x, y, width, height}` in document coordinates after layout, or `null`. Pass an array of ids for a map by id. A node inside an instance is addressed by the instance id and a path from `doc.descendants`, such as `"card-1/nested-button/button-label"`.
- `doc.tree([id], [depth], [{props}])`, or `doc.tree({id, depth, props})`, is a compact outline for finding your way around an existing design: each entry has `id`, `type`, `name`, a text layer's `content`, and `children` down to `depth` (default 2), below which it has `childCount` instead. Without an id it covers the whole design; pass a child's id to go deeper. `props: ["fill", "width"]` adds those properties to every entry (as stored, so tokens stay `$refs`); `props: true` adds all of them except `children`. It is cheaper than a walker of your own over `doc.get`, or listing every node of a large design.
- `doc.move(id, x, y)` sets `x` and `y`. They are relative to the parent, and children of an auto layout frame ignore them; use `reorder` there.
- `doc.reparent(id, parentId|null, [index])` moves a node under another parent (`null` = top level), at the end unless `index` is given. `x` and `y` are kept as written, so the node may move on the canvas.
- `doc.reorder(id, index)` moves a node to `index` among its siblings; later siblings shift. Z-order and auto layout order follow this order.
- `doc.clone(id, [{parent, at, x, y, children}])` copies a layer and its descendants with fresh ids and returns the copy's id. The copy goes right after the original unless `parent` (`null` = top level, appended) or `at` (index) says otherwise; `x` and `y` set its position; `children: false` copies the layer alone. A copy is never a component origin: to repeat a component, place instances with `doc.create("ref", ...)` (`components.md`).

`move`, `reparent`, `reorder` and `clone` throw on an unknown id or an invalid change, such as moving a node into itself, its descendant or an instance.

Layout is computed from the design as it stands inside the call, so read bounds after creating or changing nodes.

    const col = doc.create("frame", {x: 100, y: 200, width: 200, layout: "vertical", gap: 8, padding: 10});
    const row = doc.create("rectangle", {width: "fill_container", height: 30}, col);
    doc.bounds(row);                 // {x: 110, y: 210, width: 180, height: 30}
    doc.get(row);                    // {id, type, width, height, ..., children: [ids]}
    doc.get(row, "width");           // "fill_container"

## Ids and node types

A node takes the `id` you pass in its props, which must be unused in the design and free of `/` and `:`; without one it gets a generated id such as `frame-482915037`, whose number is random, so use the id `create` returns. Choose ids for components and the layers inside them (`button-primary`, `button-primary-label`): designs place a component by `alias:id` and address its layers by id paths, so readable ids keep both readable. A screen you will refer to again is worth one too (`page-login`). Every other layer is fine with its generated id.

Types: `frame`, `group`, `rectangle`, `ellipse`, `polygon`, `path`, `text`, `icon`, `note`, `ref`, `script` (see `scripting.md`), `browser`, `section` (below). Any other type, `line` and `image` included, makes the call fail when it commits.

- A line is a `path` with `geometry` set to an SVG path and a `stroke`: `doc.create("path", {geometry: "M0 0 L120 0", width: 120, height: 0, stroke: "$romlin:color.border", strokeWidth: 1})`. A thin `rectangle` also works as a divider.
- An image is a `rectangle` (or `frame`) with an image fill: `doc.create("rectangle", {width: 320, height: 200, fill: {type: "image", url: "./photo.png", mode: "cover"}})`. `mode` is `cover`, `contain` or `stretch`; the fill may also take `opacity`, and a fill list can stack an image with colours. `url` is a file path, relative to the design's folder or absolute; the file is copied into the design's `assets` store, so the design does not depend on where it came from; `http(s)` URLs are not fetched, so a remote image does not render. Use a file already in the project, place a screenshot of a page with `browser` `screenshot-to-canvas` (`browser.md`), which adds a `rectangle` with an image fill, or find a photograph with `find_image` (below).
- A gradient is a fill object: `{type: "gradient", gradientType: "linear", rotation: 180, colors: [{color: "$romlin:color.surface.page", position: 0}, {color: "$romlin:color.surface.raised", position: 1}]}`. `gradientType` is `linear`, `radial` or `angular`; stop colours take tokens like any colour, and `position` runs from 0 to 1. `rotation` is in degrees counter-clockwise from up (0 runs bottom to top, 180 top to bottom). `center` `{x, y}` and `size` `{width, height}` are fractions of the box (default the middle and 1 by 1); a radial or angular gradient's `size` is its ellipse. A fill list can stack a gradient over a colour, with `opacity` on either.
- A picture slot is a `rectangle` or `frame` that holds a photograph's place: a flat fill plus `blueline: {picture: "<direction>"}`. The direction names the subject, the distance, the light and what to leave out, for example `"Close crop of the loaf on a floured board, morning side light, no hands"`. Build each photograph as a slot, then fill it with `find_image` (below). The canvas, screenshots and exports draw the direction on a slot until it has an image, and the person can fill one by dropping an image on it. `check_design` reports each slot still without an image fill as `empty-picture`; name them in your summary.
- `find_image {filePath, nodeId, query, orientation?}` fills a slot (or any rectangle or frame) with a freely licensed photograph from Openverse, cropped to cover, and keeps its credit in `blueline.credit`. The query goes to an outside service, so it names the subject in a few plain words ("sourdough loaf on a floured board"), never the product, the project or a person. Look at the result: a picture that does not show the slot's direction is worse than the slot, so set the fill back to the slot's flat colour with `doc.set` and leave it. When the tool fails or picture search is turned off, the layer is unchanged; leave it as a slot.
- A link makes a layer clickable when the person presents the design: `blueline: {link: {to: "page-settings"}}` goes to that top-level frame of the same design, and `{link: {back: true}}` to the screen shown before. Any layer takes one, and a click inside it counts, so link the button and not its label. Setting `blueline` replaces the whole object, so keep its other keys. A link on a component applies to every instance; give an instance its own with `doc.set(id, {blueline: {link: {to: "page-help"}}})`, or a layer inside it with `doc.setOverride`. When asked for a flow or a clickable prototype, link every control that leads to a drawn screen, including the ways back. `check_design` reports a link to a missing frame as `broken-link`.

A `frame` created without `layout` gets `layout: "none"`, so its children keep their own `x` and `y`; pass `layout: "horizontal"` or `"vertical"` for auto layout.

A `section` groups screens on the canvas under a title: a faint outline drawn behind them, which renders and exports nothing. It is a top-level node with no children, and the layers it holds stay top-level; `blueline.members` lists their ids: `doc.create("section", {name: "Onboarding", blueline: {members: ["page-welcome", "page-login"]}})`. Its `x`, `y`, `width` and `height` are fitted around the members when the call commits, so set them only for an empty section. When a request adds more than one related screen or state, group them in a section named for the feature, not loose top-level frames and not one frame holding everything. A layer belongs to one section: take it out of the other's list before adding it. Removing a section keeps its members.

Sizes may be numbers, `"fit_content"` or `"fill_container"`. Colours are a token reference (`"$alias:token"` for the attached system, `"$variable"` for the design's own variables) or, where no token applies, #RRGGBB(AA).

## With a design system attached

A design with a system attached is built from its tokens, so that it follows the system when a token changes or the mode switches; a copied hex or number looks the same today and is wrong after the next change. The alias `romlin` and these token names are examples; use the keys of `designSystem.tokens` from `get_style`. In a design the key carries the system's alias, `"$romlin:color.surface.page"`; the bare `"$color.surface.page"` resolves to nothing and `execute` does not reject it.

- **Colour** (`fill`, `stroke`, an icon's `fill`): the token whose role fits, as in `fill: "$romlin:color.surface.card"`. Choose by role, from the token's name, group and description, not by value: a surface takes a surface token, and text on a brand fill takes the matching on-colour token.
- **Spacing and radius** (`gap`, `padding`, `cornerRadius`): `gap: "$romlin:space.3"`, `padding: ["$romlin:space.4", "$romlin:space.6"]`, `cornerRadius: "$romlin:radius.md"`. Choose a step from the scale rather than picking a number and looking for a token afterwards.
- **Text**: a text style, with `textStyle: "body"` in `doc.create` or `doc.createTree`, or `doc.applyTextStyle(id, "body")` on an existing node. It binds family, size, weight, spacing, line height and colour together, so there is no `fontSize`, `fontWeight` or `fontFamily` to set yourself. A property passed beside `textStyle` wins, which is how a muted or on-brand label gets its colour: `{textStyle: "body", fill: "$romlin:color.text-muted"}`.
- **Components**: when the system has a component for the element (a button, input or card), place an instance with `doc.create("ref", {ref: "romlin:button-primary", x: 24, y: 24})` and change its text with `doc.setOverride` (`components.md`) instead of rebuilding it from frames.

Literals are right for what a system does not tokenise: `x`, `y`, `width`, `height`, and one-off artwork such as an illustration's colours. When the design needs a value in a role the system covers but has no token for (a warning colour, a hero type size, a spacing step between two others), use the nearest token if it serves. If none does and the request has you building or editing the system, add the token with `update_design_system` (`design-system-editing.md`) and bind to it. Otherwise write the literal and name it in your summary.

A design with no system attached has nothing to bind to: use literals or its own variables (`design-system.md` covers attaching a system).

## Text

Text sizes itself to its content unless `width`/`height` is set. `textGrowth` is one of `auto` (the default; no wrapping), `fixed-width` (wraps at `width`; height follows) or `fixed-width-height` (wraps in the fixed box). Any other value throws. Text `content` is always literal, so a label such as `$type.body.family` is fine and is never read as a token. With a design system attached, text takes one of its text styles (above; `applyTextStyle` in full is in `design-system.md`).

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

On failure, the response error describes the problem and prints an `editId`; nothing is committed. Patch the failed snippet instead of sending it all again: `execute {filePath, editId, edits: [{find, replace, all?}]}`. Edits apply in order to the failed snippet, each `find` must match exactly once unless `all` is true, and the patched snippet runs from scratch. If it fails again, patch further under the same `editId`. `editId` goes with `edits` only; a call that sends it with `input` or `inputFile` is refused.

## Layout, clipping and effects

- `justifyContent` (main axis) is `start` (default), `center`, `end`, `space_between` or `space_around`; `alignItems` (cross axis) is `start` (default), `center` or `end`. They apply to frames with `layout: "horizontal"` or `"vertical"`.
- `clip: true` on a frame clips its children to its bounds (and rounded corners).
- `mask: true` on a rectangle, ellipse, polygon or path clips the layers after it in the same frame or group, up to the next mask, to its outline. The mask still paints its own fill and stroke. It has no effect on a top-level layer.
- `effect` is one effect object or a list. A drop shadow is `{type: "shadow", shadowType: "outer", offset: {x: 0, y: 4}, blur: 8, color: "#00000040"}`; `shadowType: "inner"` draws inside the shape. Shadows of rectangles, frames with a fill or a border, notes, scripts and browsers are cast by the box and take `spread`; those of ellipses, polygons, paths, text, icons, groups and frames with neither follow what the layer paints and ignore `spread`. Layer blur is `{type: "blur", radius: 8}` and background blur `{type: "background_blur", radius: 8}`. Noise (grain) is `{type: "noise", size: 1, density: 0.5, color: "#00000040"}`: `size` is the grain in document units, `density` the share of grains painted. `pattern: "fibers"` paints the short curled hairs of felt or fur instead of square grains, `size` being a hair's thickness. It paints where inner shadows do: over a box layer's box, filled or not (in a frame with a fill or a border, under the children), and over what other layers paint (a group's children included). Stack a dark and a light one for rougher grain. SVG and HTML export leave it out. Set `enabled: false` to hide one.

        doc.create("rectangle", {width: 200, height: 80, fill: "$romlin:color.surface.card", cornerRadius: "$romlin:radius.lg",
          effect: {type: "shadow", shadowType: "outer", offset: {x: 0, y: 4}, blur: 12, color: "#00000033"}});

## Strokes

`stroke` is what paints the outline: a colour, a `$variable`, a fill object or a list of them. Its width, alignment, cap and join are separate properties of the node.

    doc.create("rectangle", {width: 100, height: 60, stroke: "$romlin:color.border", strokeWidth: 1, strokeAlignment: "inner"});

`strokeWidth` is a number or per-side `{top, right, bottom, left}`. `strokeAlignment` is `inner`, `center` or `outer`. `stroke: {fill, thickness}` is not a stroke and throws.

## Icons

    doc.create("icon", {icon: "shopping-cart", library: "lucide", width: 24, height: 24, fill: "$romlin:color.ink"})

`library` is an [Iconify](https://icon-sets.iconify.design) icon set prefix and `icon` a name in that set, exactly as Iconify writes them: lowercase letters, digits and single hyphens. Together they name the Iconify icon `library:icon`, so the example draws `lucide:shopping-cart`. `library` defaults to `lucide` (stroke icons such as `arrow-right`, `circle-check`, `house`; older names such as `home` and `alert-circle` still work). Other common sets are `material-symbols` (filled by default; `-outline`, `-rounded` and `-sharp` suffixes, e.g. `home-outline-rounded`), `ph` (Phosphor; `-thin`, `-light`, `-bold`, `-fill` and `-duotone` suffixes, e.g. `house-bold`), `tabler`, `mdi`, `carbon`, `simple-icons` (brand logos) and `twemoji`. Keep to one set, and one style within it, per design.

`fill` is the icon colour, a token of the attached system like any other colour. Monotone artwork follows `fill`; artwork with its own palette (many emoji and logos) keeps its colours.

Blueline stores only the set and name in the `.ble` file and downloads the artwork from Iconify when the design is opened, edited, checked, screenshotted or exported, then caches it on disk so it keeps working offline. `execute` starts downloads after a successful edit; `check_design`, `get_screenshot` and `export_for_agents` wait for pending downloads before reporting or rendering. An icon that cannot be drawn shows as a dashed `?` box and `check_design` reports it as `unknown-icon`, saying whether the set or name is malformed, Iconify does not serve it (with similar names in the set when it finds any), downloading failed or it is still loading. Iconify sets have different licences, and some require attribution; using a set is the project author's responsibility.
