# Design passes

A request may be a single verb, alone or with a target: `/polish`, "critique this", "make the hero bolder". Each names one kind of pass over screens that already exist. With a canvas selection or a named layer, the pass covers that and nothing else.

## Rules for every pass

- **The target is the whole scope.** Do not restyle its neighbours or move the design to a new idea. A pass uses the colours, type and components the system already has; when it truly needs a new token or component, say what and why, and ask before a change that reaches other designs.
- **Refining keeps the identity.** Only `redesign` replaces a look. If the concept itself is wrong, say so and suggest `redesign` instead of smuggling one in.
- **Look first.** `get_screenshot` each target before deciding anything, and again after.
- **Call the case.** *Heavy*: problems across colour, type, layout and copy; do the full pass. *Light*: a few things; fix only those. *Healthy*: say so, change nothing, and offer at most two small refinements. Never change a good screen to make it different.
- **Remove before adding.** Most screens improve by losing containers, colours, captions and copy.
- **Keep what works where it is:** frequently used controls, the primary action, real content, and the user's own claims and wording.
- **Honour a narrow request.** "Tighten the header" is the header. A broad verb with no target is the whole screen or selection.
- **A fix holds** when the choice would survive the request changing and creates no new pattern from the refuse list. Swapping one default for its neighbour is not a fix.

## Passes that report

These change no layers, even when the fix is obvious; the user runs a changing pass next. Pin findings to their layers with `add_comment` so the user can review them on the canvas, and summarise them in your reply, most serious first.

- **A finding** has a severity, the layer, what is there now, the concrete change, and why. Without a location and a concrete change it is an observation; leave it out.
- **Severity.** *High:* blocks a task, misleads, hides content or a control, risks losing data, or repeats across the design. *Medium:* the visitor gets there but pays for it. *Low:* isolated polish. Within a severity, a fix in a token or a shared component outranks the same symptom in one layer.
- **High on sight,** however small the screen: a control that does not say what it is; text without contrast; a difference carried by hue alone; an irreversible action drawn like a safe one; a placeholder doing a label's job; a failed load drawn as an empty state.
- **One cause is one finding** with all its locations, not twelve findings.
- **Start with the first impression** in a sentence, and name two or three things that work and must be kept.
- **List two to five things you looked at and chose not to report,** so the user can tell restraint from oversight.
- **End with one verdict:** *Block* (a high finding stands), *Needs changes*, or *Approve*. No numeric scores.

| Verb | Does |
| --- | --- |
| `critique` | Reviews hierarchy, clarity and fit for the visitor's job. Judge first whether another product could use the screen unchanged. Then run the checks at the end of `craft.md` (with `landing.md` or `screens.md` for the kind of screen) and report each failure. Walk it as a first-time visitor and as a returning one in a hurry. Count what competes: more than one primary action, more than four choices at a decision, more than five top-level destinations. Start with what blocks the task, then what misleads, then how it looks. |
| `audit` | Reports what can be measured: `check_design` findings (`font-fallback`, `placeholder-copy`, `low-contrast` and the binding, overflow and overlap kinds), contrast, target sizes for the platform, text below the platform's smallest size, missing states, values off the system. |
| `smell` | Reports only the patterns in "Patterns to refuse" (`craft.md`) and the wording in `copy.md`, with where each occurs. Start from the advisory `check_design` findings (`default-font`, `stock-accent`, `warm-default`, `border-and-shadow`, `nested-cards`, `heavy-shadow`, `side-stripe`, `gradient-text`, `emoji-icon`, `tracked-caps`, `type-sizes`, `flat-type`, `text-at-edge`, `copy-tell`; `empty-picture` is a slot waiting for an image, not a smell), then look for what they cannot see. |

## Passes that change the design

| Verb | Does |
| --- | --- |
| `polish` | The last pass before handing over. Fix alignment, uneven spacing, wrapped or cut-off text, inconsistent styles for the same role, mixed icon sets, corners that do not nest. Order: broken or misleading things, missing states, drift from the system, then cosmetics. For each drift, decide whether a token is missing, a layer is a one-off, or the idea itself does not fit, and fix it at that level. Bring the whole target to one standard instead of perfecting a corner. Open review comments on the target are the backlog (`review.md`). |
| `distill` | Strip to what earns its place: one primary action, fewer containers, fewer colours and sizes, copy said once. Do not remove anything the visitor needs to decide or act. |
| `bolder` | Raise a flat target to the conviction the rest of the design already has. A flat section is usually one that opted out of the system's own strongest moves: use them at full strength; make one decisive change completely, then quiet what surrounds it. If everything got louder, it got flatter. More effects is the opposite of bold. Test: with the words removed, is the structure itself bolder, or only the type size? |
| `quieter` | Reduce intensity without going generic: fewer accents, weights a step or two lighter, fills a little less saturated, fewer borders. Keep a few anchors and the character; quiet is not grey text on white, one weight and identical cards. |
| `typeset` | Rework type only: roles, the fewest styles that keep them apart, line length, wrapping, numbers (`typography.md`). |
| `recolor` | Rework colour only: roles, where the accent goes, status, contrast, both modes (`color.md`). |
| `relayout` | Rework structure only: reading order, grouping, rhythm, density, what gives when content grows (`layout.md`, `screens.md`). Spacing and alignment changes cannot be the whole of it. At least one of these changes: what leads, how a section is composed, the order of sections, the relation of text to its proof, where navigation or the main action sits, or the kind of structure (grid, table, split, list). The before and after read differently as thumbnails. |
| `deslop` | Remove what makes the screen look generated: fix what `smell` would report, in this order: composition, colour, type, depth, decoration, copy. A new palette on a broken layout is still broken. Tells clustered in one section mean that section is rebuilt from the work it does; tells across the whole screen mean it is rebuilt as one system, not patched. Do not swap one default for another; read both lists in `craft.md` first. When the tells are gone, look once more: if what is left is safe and flat, strengthen one decision. |
| `style` | Apply a named style from `styles.md` to the target, with a system attached only as far as its tokens allow; a style that needs new tokens is a change to the system, so say so and ask when other designs share it. It changes how the target looks, not what it holds. |
| `stress` | Fill the target with hard content and fix what breaks: the longest name, a label a third longer as a translation would be, an amount with many digits, no items, one item, hundreds, a missing image, a person without permission. Show the awkward cases as frames. |
| `clarify` | Rewrite the words only (`copy.md`). Keep meaning, claims and the product's terms. |
| `states` | Add the frames or variant components the target is missing: empty, loading, error, selected, disabled, long content. |
| `adapt` | Make the target work at another width or platform as its own frame, restructured rather than scaled (the platform file). |
| `variants` | Build two or three alternatives beside the target as their own frames, without changing it, adding no content the original lacks. Write down each variant's choice on these axes: composition (what leads, how the space divides, the navigation), density, edges and depth, controls; and, only when the look is open, palette and type. No two variants share a choice on composition, and they share as few others as the system allows. They are plainly different at thumbnail size. Name what each one bets on. Do not average them or favour the easiest. |
| `redesign` | Replace the look. Keep the content, the function and the brand's confirmed colours and marks; treat the old look as what not to repeat, and say what the new direction is not. Choose the new one with `direction.md`, then rebuild with `craft.md`. The change in composition is visible before colour or type is noticed, and old tokens do not carry forward by accident. If the old and new buttons, cards and headings could be swapped without anyone noticing, it did not go far enough. Different does not mean louder. |

## Choosing a direction

| Verb | Does |
| --- | --- |
| `directions` | Propose looks before building, when the design has no system or its system's overview is empty. Choose three directions with `direction.md` that differ in ground, type class and shape, and build each as a small top-level frame named `Direction / ` and its source (the place, object or tradition it comes from), side by side: the ground, a type sample, a button and one row of the product's real content. Build nothing else. When the user chooses one, by replying or with "Use this direction" on its tile, record it in the design system as `direction.md` says, remove the other tiles, and carry on with what they asked for. |

A request that fits none of these is ordinary design work: `craft.md`.

## Finishing a pass

Run the checks at the end of `craft.md` on each changed screen, then say in your summary what the case was, what changed, and what you saw but left alone because it was outside the target.
