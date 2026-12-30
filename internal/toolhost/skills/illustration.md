# Illustrations

Read this before drawing an illustration: a spot drawing for an empty state, a scene for onboarding, a diagram-like picture. Draw it in an art file (`create_art`, or one `list_designs` lists under `art`), one artboard per picture, and place it in designs with `place_art`.

Use other tools for other jobs. An interface symbol is an `icon` layer. A photograph is `find_image` or a picture slot (`execute.md`). A logo is `logo.md`.

## What to draw

These are flat vector drawings: shapes, paths, gradients and text. They are not photographs and not paintings. Say so when a request needs photographic or painterly work, and use `find_image` or a picture slot for it.

- Write one sentence that says what the picture shows and what the reader should notice first.
- Choose one focal point. Give it the strongest contrast and the most detail, and keep the rest quieter and simpler.
- Compose with a clear foreground and background, uneven weights and space around the subject. Avoid a row of equally sized things.
- Draw fewer things, larger. Remove any detail that does not survive the size it will be placed at.

## One language

- Take a limited palette from the design system (`create_art` with `designSystem`): two or three hues and their lighter and darker steps.
- Keep one outline rule (all outlined at one weight, or none), one corner softness and one level of detail.
- Choose one light direction and keep every shadow and highlight to it.

## Layers

- Build back to front, and group by thing with names a person can find: background, desk, plant, figure.
- Give stable ids to the layers a design might recolour.
- Keep everything inside the artboard. It clips.

## Two ways to draw

- `doc.create` (`execute.md`) suits simple geometry, token bindings and text, and you can adjust each layer by id.
- `import_svg` suits curved and organic shapes that are easier to write as markup. Write a `viewBox` the size of the artboard, group with `<g id="...">` so groups become named layers, and use paths, basic shapes, linear and radial gradients and clip paths of one shape, which become masks. SVG `<mask>`s, filters, patterns, markers and scripts are left out and listed under `unsupported`: redraw what they were meant to do. Pass the artboard as `parentId` to draw into it, or omit it to add an artboard, then bind colours to tokens with `execute`.
- Hold markings, shading and patterns to a shape with a mask instead of cutting each one to fit: put the shape first in a group with `mask: true` and its fill, then the markings, drawn past its edge. Draw the ink line as its own layer after that group.
- Add soft shadows, inner shading and soft glows after drawing, with the `effect` property (`execute.md`), instead of faking them with offset shapes. Drop shadow, inner shadow and layer blur follow what a layer paints (a rectangle, or a frame with a fill or a border, casts its shadows from its box), and a shadow on a group shadows everything in it.
- For grain or paper texture use a `noise` effect, and for fur or felt one with `pattern: "fibers"`, not many small shapes: on a shape for grain inside it, on a group for grain over everything in it, or on an unfilled rectangle laid over an artboard for grain over all of it. HTML export leaves `noise` out. SVG holds no `noise`, background blur, shader paints or angular gradients: after `export_svg`, read `unsupported` and tell the person what the file lacks.

## Check

- `get_screenshot` the artboard at full size and at the size a design will use it. Fix tangents, shapes that almost touch, and accidental alignments.
- `place_art` it where it belongs and look at the screen, not only the artboard.
- `save` the art file and every design you changed.
- A design that places an artboard will not open without it. Before removing an artboard, look through the designs `list_designs` lists for instances of it and remove them first, or leave the artboard.
