# Structure and spacing

Layout turns what matters on a screen into reading order, grouping and rhythm. Find the structural problem before moving boxes. Layout properties themselves (`layout`, `gap`, `padding`, sizes) are in `execute.md`.

## Decide the structure

- Name the path first: what is read or done first, what follows, what belongs together and what must stand apart.
- Choose the simplest structure that shows those relationships. Columns, rows of cards and repeated sections suit items that really are equivalent. Content of different kinds deserves different treatment, not the same box.
- Density follows use. A tool someone works in all day can be dense, with tables and panels close-set; something opened now and then wants more room. Keep similar screens at the same density.

## Group by distance

- Related things sit closer to each other than to anything else. Try proximity before adding a border, a card or a background: a container is for something that is a separate object, not for every group.
- Use at least two clearly different intervals: tight inside a group, generous between groups. One gap repeated everywhere gives every element the same weight.
- A heading belongs to what follows it, so leave more space above it than below.
- With a system attached, every interval is a step of its spacing scale. Choose the step; do not pick a number and look for a token afterwards.

## Build it to hold

- Make each group a frame with `layout: "horizontal"` or `"vertical"`, with its own `gap` and `padding`. Spacing is then one decision per group, and the structure survives a longer label or one more row. Keep free `x` and `y` for placing screens on the canvas and for artwork.
- Decide what gives when content grows: what fills (`"fill_container"`), what hugs (`"fit_content"`), what wraps, and what scrolls. Then try it with long text, an empty list and a long one.
- Align to a few shared edges. Each extra alignment line makes the screen look less settled.

## Depth

- A shadow is for something that floats over the screen: a menu, a popover, a dialog. Layers that sit in the page are told apart by a border or a step in surface colour.
- Keep corner radii in one family: one radius for controls, and the same or one step more for the surfaces that hold them.

## Other sizes

A screen that must work at another width is restructured, not scaled: panes collapse, columns stack, navigation changes shape. The platform file says how. Show the other size as its own frame.

## Checking

In `get_screenshot`: do the groups read as groups before any text is read? Are tight and generous intervals plainly different? Does anything touch an edge, or crowd its neighbour? Would the screen survive the longest and the emptiest content?

## When the scale is yours to choose

With no system attached, or when building one: a scale on a base of 4 (4, 8, 12, 16, 24, 32, 48) gives the middle steps that an 8-only scale lacks. Name the tokens by step or role, never by their value.
