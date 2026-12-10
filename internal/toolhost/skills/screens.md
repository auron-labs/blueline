# Kinds of screen

Read this with `craft.md` before composing a screen people work in. Find the work the screen does, then the kind of screen it is, and read that entry. The platform file still decides navigation and controls; a number below gives way to the system's token for the same thing.

## The work decides the composition

Name the dominant work before any layout. A grid of cards, a centred hero and a row of figures are answers to particular work; they are not a house style.

| Work | The screen is built from | Colour is spent on | Wrong when |
| --- | --- | --- | --- |
| Monitor | status bands, feeds, alert lists, a timeline | urgency, status, freshness, thresholds | status sits inside equal cards and alerts have no order |
| Operate | a canvas or document, a command bar, an inspector | the tool in use, the selected object, feedback | tools are far from the object and nothing shows the selection |
| Compare | tables, matrices, split views, ranked lists | the same meaning in every row, column and legend | items to compare are in separate cards with nothing aligned |
| Configure | grouped settings, a summary or preview, a place to commit | dependency, validation, the risk of a change | settings are arranged for balance, not by what depends on what |
| Learn | a reading column, steps in order, progress | pacing and where you are | content the reader needs in order is laid out as tiles |
| Explore | search, filters, results, a map or gallery | the active filters and the selected item | search, filters and the way back are afterthoughts |
| Decide | proof, answers to objections, one action | proof and the action | several equal actions, proof below decoration: see `landing.md` |

Someone opening the screen for the eleventh time today should move without thinking. The first run after sign-up may carry more colour; the working screens get calmer.

## Build in this order

1. **Structure.** What the regions are and what leads. If this is wrong, nothing later fixes it.
2. **Space.** Rhythm and grouping, before colour and type.
3. **Surface.** Colour and type, for the resting state.
4. **States.** Each region that holds data has four: loading, empty, failed and full. A screen that draws only the full one has drawn a quarter of it; draw the others as frames or variants when the request covers a flow or a component, and choose the telling one when it is a single screen.
5. **Hard content throughout.** The longest name, the emptiest list, the largest number.

## The shell

- A sidebar is earned by more than about seven destinations, or by a tree; fewer go in a top bar. A sidebar is 220 to 260 wide, with the current place marked.
- At most five to seven top-level destinations. One primary action in a view, one or two secondary, the rest in a menu. Four or fewer choices at a decision point.
- Toolbars put the strongest action where the eye ends its scan. A group of joined buttons is for choosing within one dimension.
- Pointer controls are 32 to 40 high; touch targets 44 (iOS) or 48 (Android). An input is the height of the button beside it. Two button sizes at most.
- The screen has one object it is known by: the ledger, the queue, the timeline, the board. That object leads; a greeting above four stat cards does not.

## Dashboard and overview

- **Job:** answer "how are things, and what needs me?" in three seconds. Decide which one this dashboard answers: a personal summary may lead with one figure, operations with a queue, monitoring with a timeline.
- One leading figure or chart, one supporting view, one table or list of things to act on. Six equal tiles decide nothing.
- A figure has a label, a unit and a comparison that says against what ("vs last week"). A figure that moves over time shows its recent history, with the point where something changed marked. No icon tile, no gradient, no trend arrow nobody measured.
- State the scope and how fresh the data is: the period, the filter, "updated 2 min ago".
- A zero is drawn as 0. A failed tile shows its own error while the rest render. An unknown value is a dash, never an invented number.
- Charts: `charts.md`.

## Table and list

- **Job:** find a row, compare rows, act on a row.
- Rows of the same kind are a table or a list, never a stack of cards. Row height 32 to 40 compact, 44 to 48 standard, 56 spacious; at least 44 on touch.
- Bottom borders only, with the header boundary a step stronger. No zebra striping with borders as well. A hovered or selected row changes background, not border.
- Text aligns left, numbers right in tabular figures with units in the header. One column leads (the name), in the stronger text colour; the rest recede.
- Status is a word with a colour, not a dot alone. Row actions appear once, at the row's end or in a menu, not as a button on every cell.
- Above the table: what is listed and how many, search, the filters in force, and the primary action. Selecting rows replaces that bar with the actions for the selection.
- Draw at least one awkward row: a long name, a missing value, a failed state.
- Empty, no results and failed are three different states (`copy.md`).

## Detail

- **Job:** understand one object and act on it.
- The object's name and state lead, with its primary action beside them. Then its facts as label and value pairs in a quiet grid, not a card for each.
- Related lists (activity, items, history) follow as sections with headings, each a list or table.
- A second column, where there is room, holds properties and metadata; the first holds the content.
- Destructive actions sit apart from the safe ones and are not the loudest thing in the header.

## Form and settings

- **Job:** get it filled in correctly, once.
- One column. Label above the field, visible always; a placeholder shows a format, never the label. Required or optional is marked on whichever is rarer.
- Spacing in tiers that double: 4 to 8 from label to field, 16 to 24 between fields, 32 to 48 between sections.
- Field width hints at the answer: a postcode is short, an address long.
- Errors sit below their field, say what is wrong and how to fix it, and carry an icon as well as colour. Draw one. The submit button stays enabled; a disabled one hides what has to be fixed.
- A toggle's label says what happens when it is on. Two to four exclusive options are a segmented control or radios; more are a select.
- Settings: grouped by what they affect, each group headed; a summary or preview where a change has consequences; a danger zone apart at the end. Long forms are a page, never a dialog.
- A flow of steps shows where you are and uses one word to go on ("Continue" or "Next", chosen once).

## Editor and canvas

- **Job:** work on one thing for a long time.
- The canvas or document takes most of the window. Tools sit near it, an inspector at the side follows the selection, and both are quieter than the content.
- Show a selection, with the inspector describing it. An editor drawn with nothing selected explains nothing.
- Chrome is neutral so the content keeps its colours true. Shortcuts appear in menus and tooltips.

## Chat and assistant

- **Job:** ask, read the answer, act on it.
- The conversation is one reading column 60 to 75 characters wide, not full width. The two sides are told apart by alignment or a quiet surface step; bubbles for both in bright colours is a messaging app, not an assistant.
- The composer is the primary control: anchored at the bottom, with its attachments and send action.
- Answers are content: draw a real one, with a list, a code block or a table, and its sources beside the claims they support.
- Generated content is labelled as such where it could be mistaken for a person's. No sparkle icons, no purple, no glow.
- The empty state offers real starting points taken from the product, not three generic suggestion cards.

## Feed and inbox

- **Job:** triage a stream.
- Rows are full width with a clear unit: who, what, when. Unread or new is carried by weight and a marker, not by colour alone.
- The row's most used action is reachable from the row. Time is relative for recent items and exact for old ones.
- On a wide screen, list and detail sit side by side with the selected row marked.

## Search and explore

- **Job:** narrow down, compare candidates, go back.
- The query and the filters in force are always visible, each removable. The result count is stated.
- Results are a list when text decides, a grid when pictures decide, a map when place decides. Mixed result kinds are grouped under headings.
- No results is its own state: say what was searched and offer the nearest way forward.

## Checkout and booking

- **Job:** finish without doubt.
- The summary of what is being bought or booked stays visible, with the total including every charge. The price never changes between steps without saying why.
- One primary action per step, naming what it does ("Pay $48.00"). No navigation that leads out of the flow except back.
- Only the fields the step needs. Show the state after: a confirmation with the reference, what happens next and when.

## Onboarding, sign-in and first run

- **Job:** get to the first useful moment.
- One idea and one action per screen, progress shown when there is more than one step. Three screens that differ only by an icon and a headline are a carousel nobody reads.
- Sign-in is the form and the product's mark; nothing else competes. On a phone it is not a website hero inside a frame.
- First run shows the product's real screen in its empty state, with the action that fills it, rather than a tour.
- Empty states say what will appear and offer the action that fills it. On desktop they are terse: an icon and a line.

## Document and help

- **Job:** read and find.
- A column of 60 to 75 characters with body at 16 or more. Navigation at one side, the page's own headings at the other when there is room.
- The frame may have character (masthead, section openers, how code, tables and callouts are set); the column stays plain. Mono is for code and parameters, never running text or headings.
- Include the hardest content the page holds: a code sample, a reference table, a diagram.

## Checks for a working screen

Add these to the checks in `craft.md`.

1. Does the screen open on the thing the visitor came to do, or on a greeting and a row of figures?
2. Is the one object this product is known by the largest thing on its main screen?
3. Can each figure answer "of what, in what unit, compared with what, as of when"?
4. Are things to compare aligned in rows and columns?
5. Is there a state other than the tidy full one in what you drew?
6. Is it at least as clear as the best-known product of this kind, and still plainly not that product?
