# Composing a screen

The other files say how to build layers. This one says what makes a screen read as designed rather than assembled; read it before composing a new screen or reworking one. It decides arrangement and emphasis, never values: with a design system attached, every colour, size and gap is still one of its tokens, text styles or components. The request comes first, then the project's guidance and the system's `overview`, then this file. A number below gives way to the system's token for the same thing.

## Before you build

- **Know the platform.** The request, the project's guidance, the frames already in the design or the project's code say what the screen runs on. Read its file: `platform-ios.md`, `platform-android.md`, `platform-desktop.md`, `platform-mygo.md` or `platform-web.md`. When nothing says, follow the project's existing screens, or go by the frame size and name the platform you assumed in your summary.
- **Know what the visitor came to do here.** Choose from this screen, not from the product: a tool's landing page is still a landing page.
  - *Working* (app screens, dashboards, tables, settings, editors, chat, checkout): they have a task. Scanning, consistency and familiar controls outrank expression; the product's character lives in type, colour, density and one detail. Read `screens.md` as well, for the kind of screen it is.
  - *Deciding* (landing, marketing, pricing): they are judging the product by the page. Read `landing.md` as well.
  - *Reading* (docs, articles, help): structure and line length come first, and nothing performs behind the text. The document entry in `screens.md` covers it.
- **Know the field.** On a product's first screens, read its entry in `domains.md`: the objects the screens are built around, what its users look for, and the look its category ships by habit.
- **Name the screen's job.** Who is here, what did they come to do, and what is the one thing this screen is about? That decides what leads. Name the object too: the invoice, the route, the queue, the recipe. A screen built around its product's own object cannot be moved to another product; a screen built from generic modules can.
- **Settle the look before the first layer.** Inherit the system’s guidance, tokens, type and components, including when its `overview` is empty. Match the surrounding screens in an existing design. Read `direction.md` when the brief genuinely leaves the look open. When the request names a style, read `styles.md`.
- **Be familiar first.** Someone who uses products of this kind should know where everything is at once. Take navigation and controls from the platform and the system, and make the screen distinct through type, colour and one considered detail, not through a reinvented control.

## Plan the composition

Before drawing, make a few decisions in your reasoning. Name the person, the object and the task. Decide what they should notice first, how the main regions divide the screen and which edges they share. Establish a density and rhythm for repeated information and space between groups. Choose representative content, a distinctive treatment that serves the product, and what to omit. For an incident queue, the active incident might take two thirds of the working area, with a compact list aligned beside it and a restrained severity treatment. Its title and timeline can carry the hierarchy with no greeting or unrelated charts.

Lay out the regions and primary object first, then give the screen enough real content, type and colour to judge. Keep this plan internal. For a small edit, inspect the affected layer and make the edit directly.

## Hierarchy

- One element leads, one or two support it, the rest recedes. A screen has one primary action, and no other button looks like it.
- The thing the visitor came for gets the most space and the strongest type. Navigation, greetings and section labels get less. Chrome that takes more of the screen than the content is upside down.
- Build emphasis from size, weight, colour and space together. `typography.md`, `layout.md` and `color.md` go deeper when the work is about one of them.

## Defaults that hold a screen together

- **Group with space first**, then a step in surface colour, then a line. A bordered container is for something that is a separate object. The gap between groups is at least twice the gap inside them.
- **Rows of the same kind are a list or a table**, not a stack of cards. Cards suit items that are opened, moved or compared as units.
- **The accent has three jobs:** the primary action, the current selection, live state. Count its uses on the screen; past a handful it is decoration, and the primary action no longer stands out.
- **An app screen needs four or five type sizes and two or three weights.** More than that is usually two roles that should be one.
- **A shadow means the layer floats** (menu, popover, dialog). Layers that rest on the page use a border or a surface step, never both.
- **Nested corners stay parallel:** the inner radius is the outer radius minus the padding between them.
- **Siblings share edges.** Cards in a row have the same top and height; headings, cards and tables in a column share a left edge.
- **One filled button in a group.** Two filled buttons side by side are two primary actions. A destructive action is not the loudest thing beside a safe one.
- **Text keeps off the edges:** at least 16 from the edge of its frame, 24 to 32 on a page, and never closer to its own box than half its size.

## Real content

- Write the product's own content: its name, plausible people, amounts with units, dates, real labels. Never "Lorem ipsum", "Item 1", "John Doe", "Acme" or `123,456`.
- Headings name what is there ("Kitchen lights", "Due this week"), not a category of dashboard ("Overview", "Quick actions", "Recent activity").
- Let it vary as data does: a long name beside a short one, a missing value, a large number. That is what shows whether the layout holds.
- Invent no evidence. A customer count, a speed claim, a testimonial, a rating or a customer's logo appears only when the request or the project supplies it. Example data inside a drawn product screen is fine; a claim about the product is not. Where a real value is needed and you have none, leave an honest gap (a dash, a labelled slot) and say so in your summary.
- Invented detail is not specificity. "Batch No. 047" and "6:12 a.m. from Room 9" are decoration; a specific comes from the request or from how the product works.
- Pictures show the product's own object: the loaf, the room, the van, the screen. Never people at laptops, handshakes or a smiling team standing in for the product. When the project has no image for one, place a picture slot with its art direction and fill it with `find_image` (`execute.md`). A slot stays empty only when the search finds nothing that fits. Never an unlabelled grey tile.
- One picture treatment and one crop ratio per screen: all full colour or all duotone, all 4:3 or all square. Pictures take no more than a third of a screen.
- Charts, stats and tables of figures: `charts.md`.
- Wording, buttons, errors and empty states: `copy.md`.

## States

A mockup shows one moment, so choose it. Show a state worth seeing (a failed row, an alert, a filter with no results) rather than the tidy default. When the request is a flow or a component, give the states that matter their own frames or variant components: empty, loading, error, selected, disabled. A failed load is an error state with a way to recover, never an empty state.

## Patterns to inspect

These patterns can obscure hierarchy, look interchangeable or add weight without helping the task. Inspect their effect in the rendered design. Keep any that serve the brief, platform or identity, such as a cream ground and warm ink from the product’s packaging, or a dense toolbar with tracked group labels. Judge the composition as a whole.

The loud defaults:

- Purple, indigo or blue-to-pink gradients; gradient text; glows; a soft halo of colour behind a heading; background blur as decoration; decorative blobs.
- The stock indigo and violet of component kits as the accent, and cyan on near-black.
- Emoji, sparkles or text glyphs standing in for icons, or icons from two sets. An icon that does not match its label.
- A thick coloured stripe down one side of a card or alert.
- A picture, mascot or scene assembled from rectangles and ellipses. Use a real image from the project, the product's own interface, or type.
- A hand-drawn browser bar, phone or laptop around a screen, unless the request asks for the frame.
- A fake terminal prompt, grid lines or stripes behind content that is not a terminal, a map or a drawing.
- Imitation materials: bevels, embossing, paper grain, chalk.

The quiet defaults, which read as tasteful and are just as generic:

- Everything on white, every group in a rounded card with a grey border and a soft shadow, one radius everywhere, one blue or black accent that means nothing.
- A warm cream or beige page with an equally warm accent, without a connection to the product or its identity.
- Pale lavender, mint or peach fields where no colour decision was made.
- Everything on one centred axis: heading, text, button and picture stacked in the middle.
- Pills everywhere: fully round buttons, fields, tags and cards at once.
- A grid of identical cards (icon, heading, text) as the structure of a screen, or cards inside cards.
- An icon in a tinted rounded square at the start of every row or card, or an icon above every section heading. The stock lightning bolt, rocket, shield and rising line standing for "a feature".
- A small uppercase label above a heading, or 01 / 02 / 03 on sections that are not a sequence. Small text in letter-spaced capitals as the label style everywhere.
- A row of three or four big numbers over small labels at the top of a screen that is not about those numbers. A greeting and stat cards where the thing the visitor came to do should be.
- A stat card with a sparkline, an icon and a coloured delta that does not say compared with what.
- A coloured dot, badge or pill that shows no status the visitor acts on.
- One word of a heading in the accent colour or in italics. Facts joined with middle dots. An arrow after every link.
- Grey secondary text under every title that repeats the title.
- The same gap everywhere, so nothing is grouped; wide empty margins presented as calm.
- Charts, sparklines and progress rings with no data behind them.
- Monospace to look technical, rather than for code and figures.
- A dialog for a task that could sit in the screen.
- A version tag, a "Beta" or "New" pill, a "Most popular" ribbon or a live-looking dot that the request did not supply.
- Controls for the designer drawn as product: device switchers, theme toggles, notes about the mockup.
- One component in the wrong colour or style for the rest of the screen.

## Before you call it done

For substantial work, build a representative screen before extending its treatment to other screens or states. Run `check_design {filePath}` and inspect `get_screenshot {filePath, nodeId}`. Judge the whole composition first. Adjust the dominant region, proportions, edges, spacing or content while the changes are still local. Check the corrected result before propagating the pattern, then continue with the rest of the request.

Before saving, review all changed screens individually and the related screens together for a flow. Look at the whole screen for composition, use a readable scale for type and content, and crop to inspect a detail when needed. Check adjacent screens for shared edges, navigation and continuity. Fix issues in scope, then look again.

1. **Squint.** With the detail gone, are the leading element, the next one and the main groups still found in that order? Equal weight everywhere means nothing was decided.
2. **Cover the name.** Could this screen belong to a bank, a fitness app and a to-do list equally well? Then it is the default, however clean it looks. Could its main object be moved into another product without being wrong? Then it is too generic.
3. **The neighbour.** Can you see the established identity or a deliberate product-specific detail? Is the screen consistent with its neighbours?
4. **Count the containers.** Does every border, card and tinted background mark a real object? Remove the ones that only wrap a group.
5. **Count the colours.** Does every colour on the screen have a job you can name? What colour is the page, and did you choose it? Would the hierarchy survive in grey?
6. **Count the type sizes.** More than five on an app screen needs a reason.
7. **Find the dots.** Every dot, badge and pill: what status does it show?
8. **Read the text.** Nothing wraps by accident, is cut off, or leaves one word alone on a last line. Nothing reads as filler.
9. **Check the edges.** Do things that should line up share an edge? Does anything touch a boundary or crowd its neighbour?
10. **Stress it.** Would the layout survive the longest name and the emptiest list?
11. **Check the face.** Are the letterforms the family you chose, or did the text fall back to Inter?
12. **Look for holes and crowds.** Is any region mostly empty with nothing large in it, or any heading closer to the block above than to its own content?
13. **The last look.** If it is still flat, strengthen a decision that supports the task or identity. Try giving the main object more room or increasing the range of the type.
