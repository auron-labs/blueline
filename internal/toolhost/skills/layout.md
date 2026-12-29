# Structure and spacing

Layout turns what matters on a screen into reading order, grouping and rhythm. Find the structural problem before moving boxes. Layout properties themselves (`layout`, `gap`, `padding`, sizes) are in `execute.md`.

## Decide the structure

- Name the path first: what is read or done first, what follows, what belongs together and what must stand apart.
- Choose the simplest structure that shows those relationships. Columns, rows of cards and repeated sections suit items that really are equivalent. Content of different kinds deserves different treatment, not the same box.
- Density follows use. A tool someone works in all day can be dense, with tables and panels close-set; something opened now and then wants more room. Keep similar screens at the same density.

## Group by distance

- Related things sit closer to each other than to anything else. Try proximity before adding a border, a card or a background: a container is for something that is a separate object, not for every group.
- Use at least two clearly different intervals: tight inside a group, generous between groups, the second at least twice the first. One gap repeated everywhere gives every element the same weight.
- When space is not enough, a step in surface colour comes next and a separator line last, where space would cost too much: dense tables, long settings lists.
- Without a system's scale, an app screen works at about 8 to 12 inside a control group, 16 inside a section, 24 between regions and 32 to 48 between sections, with 24 to 32 of page padding. Landing pages take far more between sections (`landing.md`).
- A heading belongs to what follows it, so leave more space above it than below.
- With a system attached, every interval is a step of its spacing scale. Choose the step; do not pick a number and look for a token afterwards.

## Build it to hold

- Make each group a frame with `layout: "horizontal"` or `"vertical"`, with its own `gap` and `padding`. Spacing is then one decision per group, and the structure survives a longer label or one more row. Keep free `x` and `y` for placing screens on the canvas and for artwork.
- Decide what gives when content grows: what fills (`"fill_container"`), what hugs (`"fit_content"`), what wraps, and what scrolls. Then try it with long text, an empty list and a long one.
- Align to a few shared edges. Each extra alignment line makes the screen look less settled. An icon two units off the text edge, or a card padded differently from its neighbour, reads as noise even when nobody can name it.
- Cards in a row share a top and a height, and sit either a real gap apart (16 to 24) or joined as one bordered group with dividers. Two borders a few units apart look like a mistake.
- Something that can be pressed looks different from something that cannot. A badge shaped like the button beside it collects dead clicks.
- Controls need room: about 12 between neighbouring filled or bordered controls, 24 around borderless text and icon buttons, where the space is the only boundary.
- A row that scrolls sideways shows 16 to 32 of the next item at its edge. One that ends exactly at the edge looks complete.
- A grid's last row is full, or the grid is rearranged: one item alone on a last row looks like a mistake.
- Space is earned by what it frames. A large gap around a large block is air; the same gap around a thin one is a hole. Fix a thin region by giving it something with mass (a picture, a table, a larger heading), not by adding words.

## Depth

- A shadow is for something that floats over the screen: a menu, a popover, a dialog. Layers that sit in the page are told apart by a border or a step in surface colour.
- Keep corner radii in one family: one radius for controls, and the same or one step more for the surfaces that hold them. A corner inside another is the outer radius minus the padding between them, so the curves stay parallel; past about 24 of padding the two read as separate surfaces and each takes its own radius. Fully round ends belong to at most one kind of control, not to every button, badge and field.
- Borders come in three strengths with jobs: subtle for dividers and resting surfaces, standard for inputs, strong for the selected thing. A table takes bottom borders only, with the header's a step stronger.
- When a layer does float, build its shadow from small parts: a 1 ring of black at about 6 percent, a 1 to 2 lift at 6 percent and a 2 to 4 ambient blur at 4 percent. A blur of 40 or more under a card is theatre. One light direction for the whole screen.
- An image on a similar ground takes a 1 inside outline of black at 10 percent (white in dark mode), never a tinted or accent line.
- A shadow is soft and sits below its layer. A coloured glow with no offset is decoration, and so is a heavy shadow on a card that rests in the page.

## Other sizes

A screen that must work at another width is restructured, not scaled: panes collapse, columns stack, navigation changes shape. The platform file says how. Draw it as breakpoints of the same screen (`responsive.md`). Where the other size needs layers to move to another parent, show it as its own frame.

## Checking

In `get_screenshot`: do the groups read as groups before any text is read? Are tight and generous intervals plainly different? Does anything touch an edge, or crowd its neighbour? Would the screen survive the longest and the emptiest content?

## When the scale is yours to choose

With no system attached, or when building one: a scale on a base of 4 (4, 8, 12, 16, 24, 32, 48) gives the middle steps that an 8-only scale lacks. Name the tokens by step or role, never by their value.
