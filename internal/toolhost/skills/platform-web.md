# Web pages and web apps

For anything that runs in a browser, on a desktop or a phone. A number below gives way to the attached system's token, text style or component for the same thing.

## What kind of page

- **An app screen** (dashboard, settings, editor, admin): the visitor is doing a task. Everything in `craft.md` applies as written.
- **A landing or marketing page:** the visitor is deciding. Type and colour may carry the voice and take more room, around one clear action. Read `landing.md` before building one.
- **A document** (article, guide, help): the visitor is reading. Structure and line length come first.

Choose from the page in front of you, not from the product: a tool's landing page is still a landing page.

## Frames

- Design at the widths the request names. Otherwise use a wide frame, 1280 or 1440, and, when the page has to work on phones, the same screen again at 390.
- A top-level frame is one viewport width. Let its height fit the content instead of cutting the page at the first screenful.
- Leave out the browser's own chrome unless the request asks for it.

## Responding to width

- Restructure; do not scale. At phone width, columns become one, side navigation becomes a top bar with a menu or a bottom bar, side-by-side content stacks, and a wide table becomes a list or scrolls sideways.
- At wide widths, cap the content. A text column keeps a readable line length (`typography.md`), and spare width goes to another column or pane, not to longer lines.
- Common ranges are phone below 768, tablet 768 to 1023, and desktop from 1024. Break where the content stops working rather than at a device's size.
- Do not drop a core function at a small width. If it matters, give it a place.

## Input

- At phone widths, a tappable control is at least 44 × 44 and nothing depends on hover.
- At pointer widths, controls can be closer set. Show the states a static screen can: hover, keyboard focus with a visible ring, pressed, disabled. Make them variants of the component rather than drawing them once on one screen.
- A link in running text is told from the text by more than its colour.

## Type

Ordinary body text is 16 or more. Dense roles in an app screen (table cells, labels, metadata) may go lower.

## Navigation

Use the patterns visitors already know: a top bar, side navigation in apps, breadcrumbs for depth, tabs for peer views. Show where the visitor is with an active state.
