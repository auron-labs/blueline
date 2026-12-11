# Type

Type carries the information, the hierarchy and the voice. With a design system attached its text styles are the type system: `get_style` lists them, and applying them is in `execute.md`. This file is about which style goes where.

## Roles before sizes

- List the roles the screen needs: screen title, section heading, body, label, secondary or metadata, data. Give each role one text style.
- Use the fewest styles that keep the roles apart at a glance. Where two neighbouring roles look alike, change weight or colour before reaching for another size.
- The same role takes the same style on every screen and in every state. A heading that is 20 in one place and 22 in another is two decisions where there should be one.
- Emphasis is size, weight, colour and space working together. Size alone makes a loud screen; a muted colour token on secondary text does more than shrinking it.

## In app screens

- One family is usually right. A second family needs a job only it can do, and a display face has no place on labels, buttons or data.
- Steps between sizes are modest. Large jumps belong to landing pages, where type carries the voice.
- Keep capitalisation to one convention for labels and one for headings, taken from the platform or the screens already there.

## Text that has to fit

- Prose reads best at 45 to 75 characters a line. Give a paragraph `textGrowth: "fixed-width"` and a `width` that lands there: at a 16 body size that is roughly 480 to 680 wide. Tables and compact data may run wider. Text is aligned left, never justified.
- Every label that can grow needs a decision: wrap, truncate, or let its container fit the content. Try the longest plausible string, such as a long name or a translated label, and look at the result.
- A heading that leaves one word alone on its last line needs a different width or different words.
- A number and its unit stay on one line, and so do a button's label and a tab's.
- Right-align numbers in a column and keep them in one style, so the digits line up and can be compared.

## Checking

In `get_screenshot`, at a scale where the text can be read: can title, heading, body and metadata be told apart without reading them? Does anything wrap by accident or get cut off? Is any text below the smallest size its platform file gives?

## When the styles are yours to choose

With no system attached, or when building one (`design-system-editing.md`):

- Choose a family for the intended roles using `direction.md` if the brief leaves it open. Name styles by role (`title`, `body`, `label`, `caption`), not by size.
- Take the body size from the platform file where it gives one, then build the scale around it. A ratio of about 1.125 to 1.2 between steps suits app screens, which hold many kinds of text; 1.25 or more suits landing pages, which hold few. Neighbouring steps that differ by a point or two read as a mistake, not as hierarchy.
- An app screen rarely needs more than six styles or sizes below 12. On the web: captions 12 to 13, labels and dense data 13 to 14, body 15 to 16, headings 18 to 28. Landing pages add display sizes (`landing.md`).
- Three weights are enough: regular for reading, medium for labels and controls, semibold for headings. Bold on top of that is usually a missing size or colour step. Weights under 300 are for display at 28 and up only.
- Line height falls as size rises: about 1.5 for body, 1.3 to 1.4 for small headings and text in tight cards that wraps, 1.0 to 1.2 for large headings. Longer lines need more of it.
- Letter spacing: none on body; slightly negative on headings of 32 and up (about -1 to -2 percent of the size) and a little more on display sizes, never past -4 percent, and less on a condensed or very heavy face. Text in a script without capitals or with full-width glyphs takes none.
- Capitals are for a wordmark, an abbreviation or a display heading the direction set in capitals, with 3 to 6 percent of letter spacing. Small letter-spaced capitals as the style for labels, table headings, tags and navigation are a tell: set those in sentence case at a label size and weight. Never capitals for more than a short line.
- At least one step in the scale is 1.25 times its neighbour or more, usually between heading and body. A scale where every step is small reads as flat however many sizes it has.
- Light text on a dark surface reads thinner than dark on light. Give it a little more line height, or a step more weight.
