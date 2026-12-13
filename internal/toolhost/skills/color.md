# Colour

In an app screen, colour is information: what can be acted on, what is selected, what state something is in, where you are. It is scarce on purpose, because an accent that appears rarely is one that gets noticed. Binding colours to tokens is in `execute.md`; this file is about which role goes where.

## Roles

A screen needs these, and a design system usually has a token for each. Choose by role, from the token's name and description:

- the page surface, and a raised surface for cards, menus and dialogs;
- a second neutral for chrome (sidebars, toolbars, panels), a step away from the content surface;
- primary text and secondary text;
- borders and separators;
- action, selection and focus;
- status: success, warning, error, information.

## Where colour goes

- The accent marks the primary action, the current selection and live state. It is not decoration: an accent spent on an icon background or a divider is one the primary action no longer owns.
- Let a strong colour own a region or a role. Small accents scattered across a screen read as noise.
- Status colours appear only where there is a status, and never as the only signal: pair them with an icon, a label or a position.
- The rarer the accent, the more it is noticed. If it appears more than a handful of times on one screen, find the uses that are decoration and make them neutral.
- Another product's logo keeps its own colours. A row of logos turned grey reads as placeholder content.
- Inactive and disabled things lose colour. Full saturation on something that cannot be used is misleading.
- Text on a coloured fill takes that fill's on-colour token. Secondary text on a coloured surface is a tint of the surface or of its foreground, not the grey used on neutral surfaces.
- Red is for danger and failure. It is never the way to get attention for something safe.
- On a working screen the accent has a budget: under a tenth of the surface, and under a twentieth when the strategy is restrained.

## Light and dark

When the system has both modes, a design bound to its tokens follows either. Compose each screen once, in one mode, and do not draw a copy per mode unless the request asks for it. Check the other mode with `get_screenshot`'s `theme`, for example `{"Mode": "Light"}`.

## Contrast

`check_design` reports text under the contrast floor (`review.md`). It does not look at anything else, so check in `get_screenshot` that icons, input borders, the selected item and the focused control can be told from their surroundings.

## Landing pages

Marketing and landing pages are the exception: colour may carry the voice there and own large regions. That licence belongs to the page and not to the product behind it.

## When the palette is yours to choose

With no system attached, or when building one (`design-system-editing.md`):

- Build the roles above, not a set of swatches, and name the tokens by role (`color.surface.card`, `color.text.muted`).
- Choose the hue, the colour strategy and light or dark with `direction.md`, from the product and where it is used, not from its category's habit.
- On a screen people work in, neutrals cover most of the surface (roughly 70 to 90 percent), the accent a small share, and status colours only where there is a status. A landing page may give one colour a third or more of the surface.
- One neutral ramp with steps that have jobs: page, raised surface, chrome, border, secondary text, primary text. Keep neutrals true or cool grey; any tint is barely perceptible. Beside a warm accent (orange, red, yellow) a tinted ramp reads brown, so tint toward warmth only when the brief asks for it. Avoid pure black and pure white for the page and the text; near-black and near-white are easier to look at.
- One accent, and a second only with a job the first cannot do; a second differs from the first in both hue and lightness. Give the accent a darker step for text and a full-strength step for fills, since a fill colour is often too light to read as text.
- Text on a fill: a saturated mid-tone fill takes white text, even where a contrast figure narrowly favours black; only a clearly light fill takes dark text. Body text needs a ground near one of the extremes: on a mid-tone ground no text colour reads comfortably at small sizes, so keep mid-tone grounds for large type and put reading text on a lighter or deeper surface.
- Primary text is at least 7:1 on the page; secondary text is the primary pulled part-way toward the ground, keeping its hue, and stays at 4.5:1.
- Status colours share one lightness and strength, so none shouts over the others. A ramp keeps its hue: a blue that drifts toward purple at its light end is a mistake.
- Do not use transparency to stand in for a palette step you did not define.
- Compose the dark mode; do not invert the light one. Surfaces get lighter as they rise, about three points of lightness a level; the hue stays where it was; saturated colours need a little less strength and a little more lightness against dark; a faint light border (white at about 8 percent) reads better than a dark one, and shadows do not show, so depth is surface steps.
- Build a ramp by changing lightness, and lower the saturation toward both ends. A light step at full saturation looks neon; a dark one looks muddy.
- Check each text and fill pair before building on it: 4.5:1 for text, 3:1 for large text, icons and control boundaries.
- Keep the semantic colours the platform and the domain expect, and never use green for "good news" or red for "important" where there is no status.
