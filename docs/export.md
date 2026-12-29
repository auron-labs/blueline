# Export and present

This guide covers getting a design out of Blueline from the app: as an image, a PDF, SVG, HTML or React code, on the clipboard, or as a presentation. To export from a script, see [`blueline-cli export`](cli.md#export).

## Export the whole design

Choose **Export…** at the bottom of the inspector, then a format. Blueline asks where to save the file. When the inspector is hidden, the design's name in the header has the same **Export…** menu.

| Menu item | Result |
| --- | --- |
| **Export PNG**, **Export JPEG**, **Export WEBP** | One image of the design at 2x. |
| **Export PDF** | A PDF of the design. |
| **Export SVG** | A vector image. See [SVG](#svg). |
| **Export HTML** | A web page or React code. See [Export HTML and React](#export-html-and-react). |
| **Export token JSON…** | The design system's tokens. See [Export tokens](design-systems.md#export-tokens). |
| **Save copy as .lib.ble** | A copy of the design as a library file. |

Comment pins, slot hatching and agent highlights are editor chrome. They never appear in exports.

### SVG

Text is saved as shapes, so a wordmark looks the same on a machine without its font. It stays editable text, drawn with the viewer's own fonts, when Blueline has no font file for it: text with no font family, which uses the system font, and characters the font lacks, such as emoji.

Drop shadows, inner shadows and layer blur are saved in SVG as filters.

SVG cannot hold everything the canvas shows. After such an export Blueline lists what is different and on which layers, `blueline-cli export` prints the same list, and the `export_svg` tool returns it. The list covers:

- left out: noise, background blur, and shader effects and fills;
- changed: an angular gradient is painted as its first colour, linear burn blending is not applied, a layered or blended stroke is painted as one plain colour, stroke widths that differ by side are all drawn at the widest, and an icon whose fill is not one colour is painted in another;
- outside the file: an image given by a web address stays a link, and text without a font file is drawn with the viewer's fonts.

## Export selected layers

1. Select one or more layers.
2. In the inspector, choose **+** beside **Export**, then a **Format** and a **Scale**. SVG has no scale.
3. Choose **Export…** and pick where to save.

One layer is saved as one file, named after the layer. Several layers are saved as a ZIP with a file per layer. With PDF, several layers become one PDF with a page per layer.

With nothing selected, **Export…** under **Export** saves the whole design as one file, named after the design.

Right-click a layer and choose **Export…** to export it with the format and scale you chose last.

The **Export…** menu at the bottom of the inspector has choices for a selection: **Export selection as ZIP** and **Export selection as PDF**.

## Export frames as slides

Each top-level frame is a slide. In the **Export…** menu:

- **Export slides as PDF** writes one page per frame.
- **Export slides ZIP** writes one PNG per frame, named after the frame.

## Export HTML and React

**Export… → Export HTML** offers:

| Menu item | Result |
| --- | --- |
| **Plain CSS file…** | One `.html` file styled with plain CSS. |
| **Tailwind file…** | One `.html` file styled with Tailwind classes. |
| **Plain CSS project folder…**, **Tailwind project folder…** | A project folder you choose. |
| **React file…** | React components in one `.tsx` file. |
| **Tailwind React file…** | React components with Tailwind classes in one `.tsx` file. |

The last item in the menu sets how images are written. **Images: embedded in the page** puts them inside the file. Choose it to switch to **Images: copied to assets/**, which writes them beside the page.

HTML and React leave noise effects out.

## Copy to the clipboard

Select layers, then use the **Edit** menu or the shortcut. ⌘ is Ctrl on Windows and Linux.

| Command | Shortcut |
| --- | --- |
| **Copy as PNG** | ⌘⇧C |
| **Copy as HTML** | ⌘⌥C |
| **Copy as React** | ⌥R |
| **Copy as Tailwind React** | ⌥T |

## Present

Choose **Present** at the bottom of the inspector, or in the menu on the design's name in the header, or press F5. Blueline shows the top-level frames one at a time, starting from the selected frame, or from the first when none is selected.

| Key | Action |
| --- | --- |
| →, ↓, Space, Enter | Next slide |
| ←, ↑ | Previous slide |
| Backspace | The slide shown before this one |
| Esc | Leave |

Going past the last slide also leaves. A design with no top-level frame shows "No top-level frames to present".

### Link screens together

To click through a design as if it were the app, link its layers to frames:

1. Select a layer, such as a button. It can be a layer inside a component instance.
2. In the inspector, choose **+** beside **Link** and pick a frame, or **Previous screen** for a back or close button.
3. Choose **Present** and click the layer.

The pointer turns into a hand over a linked layer, and clicking anywhere inside it follows the link. A link on a component applies to its instances, and each instance can have its own. Links lead to top-level frames of the same design. The **Design** tab lists links whose frame is gone. Exported files do not include links.

## Hand a design to an agent or a developer

- An agent that edits your project's code can read designs through Blueline's tools. See [Use with other MCP clients](cli.md#use-with-other-mcp-clients) and [Implementation tracking](implementation.md).
- `blueline-cli export <file.ble> --for-agents` writes each top-level frame as a PNG with a `manifest.json` that lists its layers, notes and open comments. See [Export](cli.md#export).
