# Breakpoints

A breakpoint is how one screen adapts to less space. The layer tree is the desktop design, and each breakpoint stores only what it changes on individual layers. A different design for the same job is another frame, not a breakpoint.

## Reading and defining

- `doc.breakpoints(screenId)` lists a screen's breakpoints, widest first, with their overrides; `doc.breakpoints()` gives every screen's, by screen id. A screen is a top-level frame.
- `doc.setBreakpoint(screenId, {id, name, maxWidth, previewWidth, previewHeight})` adds one, or changes the fields given of the one with that id, keeping its overrides. It applies at `maxWidth` and below; `previewWidth` by `previewHeight` is the size it is designed at.
- `doc.removeBreakpoint(screenId, id)` removes it with its overrides.

`previewWidth` is at most `maxWidth` and above every narrower breakpoint's `maxWidth`, and no two breakpoints share a `maxWidth`.

    doc.setBreakpoint("dashboard", {id: "tablet", name: "Tablet", maxWidth: 1023, previewWidth: 768, previewHeight: 1024});
    doc.setBreakpoint("dashboard", {id: "mobile", name: "Mobile", maxWidth: 767, previewWidth: 390, previewHeight: 844});

## Overriding

`doc.set(layerId, property, value, {breakpoint})` sets a property at one breakpoint; `null` removes the override. `doc.applyTextStyle(id, name, {breakpoint})` overrides a text layer's typography, without its colour. Other `doc` methods, `move` and `reorder` among them, always change the desktop design; `doc.clone` of a screen to the top level keeps its breakpoints.

    doc.set("sidebar", "width", 72, {breakpoint: "tablet"});
    doc.set("sidebar", "enabled", false, {breakpoint: "mobile"});
    doc.set("stats-row", "layout", "vertical", {breakpoint: "mobile"});
    doc.set("stats-row", "gap", "$romlin:space.3", {breakpoint: "mobile"});
    doc.set("content", "childOrder", ["header", "table", "stats-row"], {breakpoint: "mobile"});

Widest applies first: at 390 both `tablet` and `mobile` apply, so mobile inherits tablet's overrides and needs only what differs. A property without an override keeps the desktop value.

A breakpoint can override `enabled`, `layout`, `width`, `height`, `gap`, `padding`, `justifyContent`, `alignItems`, `x`, `y`, `layoutPosition`, `fontFamily`, `fontSize`, `fontWeight`, `fontStyle`, `letterSpacing`, `lineHeight`, `textAlign`, `textAlignVertical`, `textGrowth`, `underline`, `strikethrough` and `childOrder` (the layer's child ids, first to last). The screen's own width is the width it is shown at, so its `width`, `x`, `y` and `enabled` cannot be overridden. Colour cannot either: modes do that.

- There is no reparenting. To show something only at a narrow width, such as a menu button, draw it in place with `enabled: false` and override `enabled` to `true`. A layer a breakpoint shows or hides takes no space while hidden.
- Overrides reach the design's own layers, a component instance included, but not the layers inside an instance.
- Use tokens in overrides as anywhere else.

## Checking

`get_screenshot {filePath, nodeId: screenId, breakpoint: "mobile"}` renders the preview size; `width` renders any width. Look at every breakpoint, and at a width just under each `maxWidth`, where content is widest for that layout. `doc.bounds` and `check_design` see the desktop design only.
