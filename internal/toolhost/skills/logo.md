# Logos and marks

Read this before drawing or changing a logo, a mark, a wordmark or an app icon. A logo lives in an art file (`create_art`, or one `list_designs` lists under `art`), where each top-level frame is an artboard. Designs place an artboard with `place_art` and follow later edits to it.

Use other tools for other jobs. An interface symbol such as search or settings is an `icon` layer from an icon set. A photograph is `find_image` or a picture slot (`execute.md`). A scene or a spot drawing is `illustration.md`.

## Before drawing

- Settle the name exactly as it is written, its capitals included, and ask when it is unclear.
- Say in one sentence what the mark must say and to whom. A mark that tries to say three things says none.
- Find out where it will be used and how small: a browser tab, an app icon, a printed page.
- Read the project's design system and use its colours and type (`create_art` with `designSystem`). Without one, choose a small palette from the brief and keep the mark working in one colour.

## Explore, then refine

- Draw at least three distinct concepts, each on its own artboard: for example a monogram, a symbol drawn from what the product does, and a wordmark with one altered letter. Three sizes or colourings of one idea are one concept.
- Work in one colour first. A mark that needs colour to be read is not finished.
- Show the concepts with `get_screenshot` and say what each one argues. Refine one only after it has been chosen or clearly leads.

## Construction

- Build from a few circles, rectangles and straight edges on one grid, with repeated radii and angles.
- Combine shapes with `doc.boolean` and turn strokes into fills with `doc.outlineStroke` (`restructure.md`). Both flatten curves into straight segments, so they suit construction with straight edges. Draw every final curve as `path` geometry with its own curve commands, or with `import_svg`.
- Keep strokes and gaps at one weight, or at a few weights with a clear ratio. The smallest gap must survive the smallest use.
- Align optically. Round and pointed shapes overshoot the straight edges slightly, a triangle's centre sits towards its base, and a mark centred by its box often looks low.
- Keep one margin around the mark on its artboard, so that instances line up.

## Wordmark

- Choose a typeface whose shapes agree with the mark: stroke contrast, corner softness, width.
- Set tracking for the size it will be seen at. Large settings usually tighten, small capitals open up.
- Adjust uneven pairs by hand: build the word from a few text layers where one `letterSpacing` cannot fix them.
- Set the gap between mark and wordmark from a part of the mark, such as its stroke or its counter, and reuse that measure as the clear space.

## The set

Deliver each on its own named artboard:

- the mark alone;
- the wordmark alone;
- the lockup, horizontal, and stacked when the uses need it;
- a one-colour version;
- a reversed version, on its background.

## Check

- `get_screenshot` each artboard at a large size. Then judge it small: in a design, create a scratch frame about 200 by 100 with a horizontal layout, `gap` and `padding`, `place_art` the artboard into it three times (`parentId` the frame, `width` 16, 32 and 64), take one `get_screenshot` of the frame with `scale: 1`, and `doc.remove` the frame. At 16 pixels the silhouette must still be itself: simplify, or draw a separate small-size artboard with fewer parts and heavier strokes.
- Avoid stock ideas: globes, swooshes, sparkles, a generic letter in a gradient square.
- Never imitate an existing brand's mark, and say so when a request asks for it.

## Hand over

- `export_svg {filePath, nodeId, outPath}` writes one artboard into the project. Read `unsupported` in its result: SVG holds no `noise`, background blur, shader paints or angular gradients. Redraw what matters with shapes and linear or radial gradients, or tell the person what the file lacks.
- `place_art {filePath, art, artboard, width}` puts it in a design as live artwork. Recolour one instance with `doc.override` on its layers, and leave the artboard as it is.
- `save` the art file and every design you changed.
- A design that places an artboard will not open without it. Before removing an artboard, look through the designs `list_designs` lists for instances of it and remove them first, or leave the artboard.
