# Reshaping designs

These `doc` methods run inside `execute` (see `execute.md` for the call itself and for `doc.tree`, `doc.move`, `doc.reparent`, `doc.reorder` and `doc.clone`). They throw on an unknown id or invalid change, and nothing is committed.

## Resizing and scaling

- To grow a fixed-height parent when a child grows, use `doc.resizeHeight(id, height)`, not hand-summed heights: it sets the node's height and adds the same change to every ancestor with a fixed height, returning the ids it changed. Layers below it in a frame without auto layout stay where they are; move them with `doc.move`.
- `doc.scale(idOrIds, factor, [{anchor}])` makes a layer bigger or smaller the way the scale tool does: children, type size, spacing, radii, strokes and effects all scale, and it returns the new bounds (one object for an id, a map by id for a list). `anchor` is the fixed point: `"topLeft"` of the targets (default), `"center"` or `{x, y}`. Use `scale` for "make it bigger/smaller"; resizing a frame only adds empty space. Values bound to a token (`$space.md`, a text style's size) are not scaled, so on a design that uses a system the bound parts stay put: scale the system's tokens instead with `update_design_system` `scaleTokens` (`design-system-editing.md`). Instances scale through overrides, not by changing their component.

## Removing unnecessary layers

- `doc.simplify(id)` removes layers under `id` that draw nothing and whose removal moves or resizes nothing else, and returns the removed ids. Typical removals are wrappers around a single layer, stacks nested in a stack with the same direction and gap, and empty frames that take no space. A removed frame or group's children take its place unchanged. Each removal is checked against the layout in every mode and kept only if every other layer stays exactly where it was. Only layers with generated ids (`frame-3`) are removed. Components and their contents, instances, script layers, and layers with comments or metadata are kept. Throws when `id` is a component or inside one.

## Combining shapes and outlining strokes

    const ring = doc.boolean("subtract", [disc, hole]);   // disc minus hole
    const line = doc.outlineStroke(arrow);                // the arrow's stroke as a filled path

- `doc.boolean(op, ids)` merges two or more rectangles, ellipses (including arcs and rings), polygons or paths into one `path` layer and returns its id. `op` is `union`, `subtract`, `intersect` or `exclude`. The shapes are deleted; the result sits where the bottom-most shape was (same parent and z-order) and takes its fill, stroke and effects. `subtract` removes every other shape from the bottom-most one. Rotation and flips are applied to the geometry, so the result has none.
- `doc.outlineStroke(id)` turns the shape's stroke into a filled `path` layer just above it, using the stroke's width, cap, join and (for rectangles) inside, centre or outside alignment. The stroke's paint, including a `$token`, becomes the new layer's `fill`. The shape keeps its fill and loses its stroke; a shape with no fill is replaced.
- Curves are flattened to 0.01 units, so results are polylines. Text, icons, frames and anything inside a component instance cannot be combined or outlined. Both throw, changing nothing, when the shapes do not overlap (`intersect`), nothing is left, or the shape has no stroke.
- In an auto layout parent the result gets `layoutPosition: "absolute"` so it stays where the shapes were.

## Recreating and bulk-editing designs

- Recreating a design from a screenshot or image: compare the image's natural pixel size with the size you place it at on the canvas to get the scale, then keep geometry and font sizes at that one 1:1 scale. UI body text is about 13-14px, not 7-9px.
- Bulk recolours and edits: do not map colours across the whole document. Skip swatches and specimens whose colour is the content being shown. Remove layers by id or structure, never by matching their text content, which also deletes unrelated layers with the same label.
