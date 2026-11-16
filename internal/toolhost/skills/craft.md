# Composing a screen

The other files say how to build layers. This one says what makes a screen read as designed rather than assembled; read it before composing a new screen or reworking one. It decides arrangement and emphasis, never values: with a design system attached, every colour, size and gap is still one of its tokens, text styles or components. The request comes first, then the project's guidance and the system's `overview`, then this file.

## Before you build

- **Know the platform.** The request, the project's guidance, the frames already in the design or the project's code say what the screen runs on. Read its file: `platform-ios.md`, `platform-android.md`, `platform-desktop.md`, `platform-mygo.md` or `platform-web.md`. When nothing says, follow the project's existing screens, or go by the frame size and name the platform you assumed in your summary.
- **Name the screen's job.** Who is here, and what did they come to do? That decides what leads.
- **Be familiar first.** Someone who uses products of this kind should know where everything is at once. Take navigation and controls from the platform and the system, and make the screen distinct through type, colour and one considered detail, not through a reinvented control.

## Hierarchy

- One element leads, one or two support it, the rest recedes. A screen has one primary action, and no other button looks like it.
- Squint at `get_screenshot`: with the detail gone, the leading element, the next one and the main groups should still be found in that order. Equal weight everywhere means nothing was decided.
- Build emphasis from size, weight, colour and space together. `typography.md`, `layout.md` and `color.md` go deeper when the work is about one of them.

## Real content

- Write the product's own content: its name, plausible people, amounts with units, dates, real labels. Never "Lorem ipsum", "Item 1" or "Label".
- Let it vary as data does: a long name beside a short one, a missing value, a large number. That is what shows whether the layout holds.
- A button names its action ("Send invoice", not "Submit" or "OK"), and the same thing has the same name on every screen.
- A field keeps a visible label; a placeholder is an example, not a label.
- An error says what failed and how to recover. An empty state says what will appear here and offers the action that fills it.

## States

A mockup shows one moment, so choose it. Show a state worth seeing (a failed row, an alert, a filter with no results) rather than the tidy default. When the request is a flow or a component, give the states that matter their own frames or variant components: empty, loading, error, selected, disabled.

## Patterns to refuse

Each of these is what a screen looks like when nobody chose. Use one only when the request or the system asks for it.

- A grid of identical cards (icon, heading, text) as the structure of a screen, or cards inside cards.
- A big number over a small label with supporting stats, on a screen that is not about that number.
- A small uppercase label above every heading, or 01 / 02 / 03 on sections that are not a sequence.
- Gradient text, background blur as decoration, or a thick coloured stripe down one side of a card or alert.
- A border and a shadow on the same surface. Choose one.
- Emoji or text glyphs standing in for icons, or icons from two libraries.
- Charts, sparklines and progress rings with no data behind them.
- Monospace to look technical, rather than for code and figures.
- A dialog for a task that could sit in the screen.
