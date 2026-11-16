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
- Inactive and disabled things lose colour. Full saturation on something that cannot be used is misleading.
- Text on a coloured fill takes that fill's on-colour token. Secondary text on a coloured surface is a tint of the surface or of its foreground, not the grey used on neutral surfaces.

## Light and dark

When the system has both modes, a design bound to its tokens follows either. Look at each mode the request covers; a screen composed in one is not checked in the other.

## Contrast

`check_design` reports text under the contrast floor (`review.md`). It does not look at anything else, so check in `get_screenshot` that icons, input borders, the selected item and the focused control can be told from their surroundings.

## Landing pages

Marketing and landing pages are the exception: colour may carry the voice there and own large regions. That licence belongs to the page and not to the product behind it.

## When the palette is yours to choose

With no system attached, or when building one (`design-system-editing.md`):

- Build the roles above, not a set of swatches, and name the tokens by role (`color.surface.card`, `color.text.muted`).
- Take the hue from what the product means and where it is used, not from its category's habit. Choose light or dark by the same test: who uses it, where, in what light.
- A plain grey neutral is fine. Tint the neutrals toward the brand hue only when that makes the palette hold together.
- Compose the dark mode; do not invert the light one. Surfaces get lighter as they rise, and saturated colours need less chroma against dark.
- Keep the semantic colours the platform and the domain expect.
