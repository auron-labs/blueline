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

- Prose reads best at 45 to 75 characters a line. Give a paragraph `textGrowth: "fixed-width"` and a `width` that lands there; tables and compact data may run wider.
- Every label that can grow needs a decision: wrap, truncate, or let its container fit the content. Try the longest plausible string, such as a long name or a translated label, and look at the result.
- A heading that leaves one word alone on its last line needs a different width or different words.
- Right-align numbers in a column and keep them in one style, so the digits line up and can be compared.

## Checking

In `get_screenshot`, at a scale where the text can be read: can title, heading, body and metadata be told apart without reading them? Does anything wrap by accident or get cut off? Is any text below the smallest size its platform file gives?

## When the styles are yours to choose

With no system attached, or when building one (`design-system-editing.md`):

- Name styles by role (`title`, `body`, `label`, `caption`), not by size.
- Take the body size from the platform file where it gives one, then build the scale around it. A ratio of about 1.125 to 1.2 between steps suits app screens, which hold many kinds of text; wider ratios suit pages with few.
- Set line height for the face and the line length: longer lines need more of it, and headings need less than body.
- Light text on a dark surface reads thinner than dark on light. Give it a little more line height, or a step more weight.
