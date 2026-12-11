# Charts and figures

Read this before drawing a chart, a stat or a table of figures. A chart is drawn from layers like anything else (`rectangle` for bars, `path` for lines, `text` for labels); when it should follow project data, `scripting.md`. Colours are the system's tokens.

## A chart answers a question

- Write the question the chart answers ("which week was slowest?"). If there is none, there is no chart: a chart, sparkline or ring with no data behind it is decoration.
- Use values that are plausible for the product and that vary as real data does: an uneven week, one outlier, a gap. Evenly rising bars read as fake. Never draw a claim about the product itself that the request did not supply.
- A delta needs a real baseline and says what it is compared with. A sparkline needs a real series.

## Choose the form from the question

| The question | Draw |
| --- | --- |
| One value | a figure with its label and unit, never a one-bar chart or a gauge |
| Change over time | a line; bars when the periods are few and separate |
| Compare categories | bars, sorted by value; horizontal when the labels are long or there are more than about eight |
| More than about a dozen categories, or exact values matter | a table |
| Parts of a whole | one stacked horizontal bar with direct labels; a donut only for two or three parts |
| A value against a target | a bar with a target mark |
| A relationship between two measures | a scatter plot |
| Stages that lose people | horizontal bars in order, each with its count and the share that continued |
| Place | a map with a quiet base and rates or densities, never raw counts by area |

Fewer than four points is a figure or a sentence, not a line chart. More than five or six lines is several small charts.

## Drawing it

- **Bars** start at zero, are at most about 24 thick, with a 2 to 4 gap inside a group. Flat fills; no gradients, glows or rounded tops larger than 2.
- **Lines** are 2 thick. Mark points only where a value is called out. An area fill under a line is one flat tint.
- **Gridlines** are solid, 1 thick, low contrast, three to five of them, horizontal only. No box around the plot.
- **Axes** carry units once, in the axis label or the title. Use round tick values and as few as read. Dates are unambiguous.
- **Label directly.** Name each series at the end of its line or on its bar instead of a legend; keep a legend only when direct labels would collide, and put it beside the chart.
- **Never two vertical axes.**
- A main chart is about 240 to 320 high in a dashboard; a sparkline about 32 to 40.

## Colour

- One series: the neutral text colour or one hue. Emphasise the bar or point the question is about with the accent, and keep the rest quiet.
- Several series of one kind: steps of lightness in one hue, clearly apart. Categories that are unlike: at most six to eight distinct hues, and never a rainbow inside one series.
- A sequence from low to high is one hue from light to dark. A scale with a meaningful middle is two hues around a neutral.
- Status colours mean status only. Gain and loss, or pass and fail, also carry a sign, an arrow or a word.
- Text never takes a series colour; label in the text colour beside a swatch or on the mark.

## Figures and stats

- A stat is the figure, its label and its unit, in tabular figures. The unit is about half the size of the number. It gets a comparison when one is true.
- Amounts never wrap, keep their currency and sign, and use thousands separators. A negative is written with a minus sign.
- One figure may lead a screen when the screen is about that figure. Keep large figures subordinate when the person needs to work with another object on the screen.
- A real figure that matters gets a sentence beside it saying what it means.

## Around the chart

- A title that states the finding or the question, the period, the source or how fresh the data is.
- The empty state of a chart is a sentence and the action that produces data, not an empty axis.
- For a dashboard, use `screen-dashboard.md` to choose what should lead and which supporting views help.

## Checks

1. Can a stranger say what the chart shows and in what unit without the surrounding screen?
2. Is every mark backed by a value you could write down?
3. Is the thing the chart is about the most visible mark on it?
4. Would the chart still be readable in grey?
