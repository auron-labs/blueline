# Logos and illustrations

An art file holds logos and illustrations drawn as vectors. It is stored as a `.art.ble` file in the project's `.blueline` folder. Each top-level frame in it is an artboard: one piece of artwork. Designs place artboards and follow later edits to them.

Artwork is drawn with shapes, paths, text and gradients, by you or by an agent. It is not a place for photographs, and Blueline does not generate images.

## Draw artwork

1. In a project, choose **New art**. The file opens with one 512x512 artboard.
2. Draw inside the artboard. Add more artboards with the frame tool: one for each concept, lockup or colourway.
3. With an artboard selected, the inspector shows how it reads at 16, 32 and 64 pixels on light and dark backgrounds.

To start from existing artwork, paste or import an SVG file. A clip path that is one shape becomes a mask. Blueline lists anything it cannot show, such as SVG masks and filters.

## Hold artwork to a shape

A mask keeps patches, shading and patterns inside an outline, such as the markings on an animal's coat.

1. Put the shape and the layers it should hold in one group or frame, the shape first (lowest).
2. Select the shape and turn on **Mask layers above** under **Appearance**.

Every layer after it in the group shows only inside its outline, up to the next mask. The mask still paints its own fill and stroke, so a filled shape is also the ground its markings lie on. Draw an ink line as a separate layer after the group, or the markings cover its inner half. Rectangles, ellipses, polygons and paths can be masks.

## Texture

The **Noise** effect has two patterns. **Grain** paints the square specks of film or paper. **Fibers** paints the short curled hairs of felt and fur, with **Size** as a hair's thickness. Stack both for a coat with depth.

To use a design system's colours, attach it to the art file as you would to a design.

## Place artwork in a design

1. Open the design and choose **Assets**. The project's art files are listed with their artboards.
2. Click an artboard, or drag it onto the canvas.

The instance stays linked to the art file. A width or height given as a number scales the whole drawing and keeps its aspect; with two numbers the drawing fits inside that box and sits in the middle. **Fill** and **Fit** do not scale it, so with no number on either side it stays at its own size. To recolour one instance, select a layer inside it and change its fill; the artboard and other instances keep theirs.

## Export

Select an artboard and export it as SVG, PNG or another format from the inspector. A design that places artwork includes it in its own exports.

## Rename and delete

Renaming an art file updates the designs that place its artwork. Deleting an art file or an artboard that a design still places stops that design from opening, so remove those instances first.
