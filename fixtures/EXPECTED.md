# Expected results for reference fixtures (BASE-02)

Values below come from the pinned schema semantics
(`reference/docs/for-developers_the-pen-format.html`); rendering
tolerance: ±0.5 layout unit, ±1/255 per color channel. Font metrics are
renderer-dependent — text bounds checks accept ±10%.

## nested-frame.mqt

- `card` lays out `title` at content origin (24,24) padded box, then
  `cta` 12 below `title`'s resolved height.
- `primary-button` hugs its `label`: height = 20 + label height.
- `cta-instance` inherits `primary-button` geometry/children; `label`
  reads "Get started" with fill `#FFF7CC`; all other properties equal
  the origin's.
- Editing `primary-button`'s `fill` updates `cta` and `cta-instance`
  (unoverridden), not overridden descendant fields.

## layout-flex.mqt

- `row`: content box x=20..380, y=10..90. `a` at x=20 (w50), `c` fills
  the gap minus `b` and gaps: b gets 60, c = 380-20-50-60-20(gaps) = 230.
  `space_between` with a fill child behaves as start. `a`/`b`/`c` are
  vertically centered in 80 content height.
- `hug`: fit_content => width = 8+80+8 = 96, height = 8+20+4+30+8 = 70.
- `abs`: `pinned` at parent-relative (150,60); `flow` starts layout at
  padding origin.
- `justify-end`: `j2` right edge at x=160 (frame width), `j1` before it.

## appearance.mqt

- Fills paint in order; stroke `inner` keeps all 4 units inside bounds.
- `poly` is a regular pentagon rotated 18° CCW about its top-left.
- `arc` renders a 270° clockwise ring sector, thickness 40% radius.
- `path-shape` stroke-only, round caps/joins.
- `flipped` draws mirrored horizontally with 0.6 alpha, rotated -30°.

## components.mqt

- `save-alert` resolves: message text replaced; ok-button/label "Save";
  cancel-button/label "Discard Changes" red. No other descendants differ
  from `alert`.
- `menu-sidebar` `content` children are the three button instances in
  order; `header`/`footer` unchanged.
- `icon-button` is itself reusable; its `label` descendant is replaced
  by a lucide `check` icon node (missing icon libraries render a
  documented placeholder, not an error).
- `slot: ["round-button"]` marks `content` as a slot.

## themes.mqt

- Light frame: bg `#FFFFFF`, text `#333333`, title size 72.
- Dark frame: bg `#000000`, text `#AAAAAA`, title size 72.
- Dark+condensed: bg `#000000`, text `#AAAAAA`, title size 36.
- `name.holder` resolves through the alias to the themed text color's
  string form is invalid for a string var — evaluation reports the
  resolved color string; type mismatch is a reported warning, not fatal.

## imports.mqt / library.lib.mqt

- `kit:lib-badge` resolves through `imports.kit` → `./library.lib.mqt`.
- `badge-2` label reads "Imported"; both badges render accent fill.

## romlin.lib.mqt / romlin.mqt

- Cabinet is the persisted default; Console changes page/card/ink colors.
- `color.action.primary` aliases `palette.accent`. Imported Button fills resolve the library token, even though the consumer has a same-named local token.
- Game card contains a linked nested Button. `custom-card` overrides its fill with the consumer's `$palette.accent` and label with "Continue"; the other card remains bound to the source.
- Body recipes persist font family/size/weight and ink token references. All example fonts are installed DejaVu Sans.
- `romlin.tokens.json` supplies supported colors, an alias, px spacing and scalar font tokens.

## Malformed files

- `bad-version.mqt`: rejected with an unsupported-version error; the
  file on disk is untouched.
- `broken.mqt`: JSON parse error reported; nothing created.
- `missing-ref.mqt`: `ref` to absent id — opening succeeds only if the
  reference product tolerates it; our engine reports a validation error
  and renders a placeholder marked "missing".
- `cycle.mqt`: self-referencing reusable node — validation rejects it.
- `dup-ids.mqt`: duplicate ids rejected.

## script-node.mqt / generator.js

- Runs `generate(ctx)` with `ctx.inputs`, `ctx.width`, `ctx.height`.
- Produces 3 `#5646E5` rectangle children, 200×20 each, stacked at y
  0/24/48. Derived children are read-only output.
- Missing script file and runtime errors surface on the node.

## browser-node.mqt

- Persists url/device/zoom/scroll. Without a web runtime it renders a
  framed placeholder with the URL.

## exports.mqt

- SVG export contains one `card` group with the text run and rounded
  chip, plus the ellipse; ordering preserved; shadow maps to a
  `feDropShadow` filter or documented omission.
- PNG export at 1× and 2× covers the union of bounds, not the window.
- HTML export produces absolutely positioned divs or a flex layout
  mirroring `layout` settings.

## pen/romlin.pen / pen/romlin.lib.pen

pen.dev `.pen` v2.22 files, kept in their original format as import input.
Importing them into a project yields `.mqt` and `.lib.mqt` files at format
version 1 with the `penpoc` metadata key stored as `maquette`.
