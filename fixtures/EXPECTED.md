# Expected results for fixtures

What each fixture is meant to show, for reading alongside it. Tests do not
read this file: in `internal/editor/compare_test.go`, `TestCompareFixtures`
checks layout against `golden/` and rendering against `rendered/`, and
`TestCompareMalformed` checks the malformed files' errors. Regenerate both with
`UPDATE_GOLDEN=1 go test -run TestCompare ./internal/editor`.

## nested-frame.ble

- `card` lays out `title` at content origin (24,24) padded box, then
  `cta` 12 below `title`'s resolved height.
- `primary-button` hugs its `label`: height = 20 + label height.
- `cta-instance` inherits `primary-button` geometry/children; `label`
  reads "Get started" with fill `#FFF7CC`; all other properties equal
  the origin's.
- Editing `primary-button`'s `fill` updates `cta` and `cta-instance`
  (unoverridden), not overridden descendant fields.

## layout-flex.ble

- `row`: content box x=20..380, y=10..90. `a` at x=20 (w50), `c` fills
  the gap minus `b` and gaps: b gets 60, c = 380-20-50-60-20(gaps) = 230.
  `space_between` with a fill child behaves as start. `a`/`b`/`c` are
  vertically centered in 80 content height.
- `hug`: fit_content => width = 8+80+8 = 96, height = 8+20+4+30+8 = 70.
- `abs`: `pinned` at parent-relative (150,60); `flow` starts layout at
  padding origin.
- `justify-end`: `j2` right edge at x=160 (frame width), `j1` before it.

## appearance.ble

- Fills paint in order; stroke `inner` keeps all 4 units inside bounds.
- `shadowed` has a drop shadow outside its rounded box and a white inner
  highlight along its top edge.
- `poly` is a regular pentagon rotated 18° CCW about its top-left.
- `arc` renders a 270° clockwise ring sector, thickness 40% radius.
- `path-shape` stroke-only, round caps/joins.
- `flipped` draws mirrored horizontally with 0.6 alpha, rotated -30°.

## shadows.ble

- Shadows of a path, polygon, text, stroked open path and a frame with no fill
  or border follow what each paints, not its box: the ring's hole stays open and
  the frame casts its two circles. `hollow` also has an inner shadow inside the
  triangle.
- `clipped` keeps its own drop shadow although it clips its content.

## noise.ble

- Grain stays inside each layer's paint: the card's rounded box, the ellipses,
  the path, the glyphs and the group's two shapes. The group's shadow is cast
  by the grained shapes, the path's by the path alone.
- `sheet` has no fill: its grain lies over the two layers under it, inside its
  own rounded box.
- `ball` stacks a dark and a light grain on different cells.
- `glass` has a translucent fill, so its grain is faint as the fill is.
- `turned` rotates with its grain.
- `fine` has cells under a pixel: an even grey.

## components.ble

- `save-alert` resolves: message text replaced; ok-button/label "Save";
  cancel-button/label "Discard Changes" red. No other descendants differ
  from `alert`.
- `menu-sidebar` `content` children are the three button instances in
  order; `header`/`footer` unchanged.
- `icon-button` is itself reusable; its `label` descendant is replaced
  by a lucide `check` icon node.
- `slot: ["round-button"]` marks `content` as a slot.

## themes.ble

- Light frame: bg `#FFFFFF`, text `#333333`, title size 72.
- Dark frame: bg `#000000`, text `#AAAAAA`, title size 72.
- Dark+condensed: bg `#000000`, text `#AAAAAA`, title size 36.
- `name.holder` is a string variable aliasing the color `$color.text`;
  the type mismatch is reported as a warning, not an error.

## imports.ble / library.lib.ble

- `kit:lib-badge` resolves through `imports.kit` → `./library.lib.ble`.
- `badge-2` label reads "Imported"; both badges render accent fill.

## romlin.lib.ble / romlin.ble

- Cabinet is the persisted default; Console changes page/card/ink colors.
- `color.action.primary` aliases `palette.accent`. Imported Button fills resolve the library token, even though the consumer has a same-named local token.
- Game card contains a linked nested Button. `custom-card` overrides its fill with the consumer's `$palette.accent` and label with "Continue"; the other card remains bound to the source.
- Body recipes persist font family/size/weight and ink token references. Example text uses the bundled Inter font.
- `romlin.tokens.json` supplies supported colors, an alias, px spacing and scalar font tokens.

## Malformed files

Each is rejected when opened, and the file on disk is untouched:

- `bad-version.ble`: unsupported `.ble` version.
- `broken.ble`: not a `.ble` document (invalid JSON).
- `missing-ref.ble`: a `ref` targets a missing node.
- `cycle.ble`: a reusable node references itself.
- `dup-ids.ble`: duplicate ids.

## script-node.ble / generator.ts

- Runs the default export's `generate(ctx)` (a TypeScript module using
  `defineScript`) with `ctx.inputs`, `ctx.width`, `ctx.height`.
- Produces 3 `#5646E5` rectangle children, 200×20 each, stacked at y
  0/24/48. Derived children are read-only output.
- Missing script file and runtime errors surface on the node.

## text-typography.ble

- `auto` sizes to its text; `wrapped` wraps inside its 200 width with
  1.4 line height and 0.5 letter spacing.
- `fixed` keeps its 180×40 box, centred both ways, bold italic with
  underline and strikethrough, and may overflow.

## text-multilingual.ble

- `multilingual` mixes Latin, Japanese, Arabic and emoji on one line. It is a
  smoke-rendered fallback-font fixture, not an exact pixel reference.

## browser-node.ble

- Persists url/device/zoom/scroll. Without a web runtime it renders a
  framed placeholder with the URL.

## exports.ble

- SVG export contains one `card` group with the text run and rounded
  chip, plus the ellipse, in document order. The card's shadow is written as
  a filtered copy of its box.
- PNG export at 1× and 2× covers the union of bounds, not the window.
- HTML export produces absolutely positioned divs or a flex layout
  mirroring `layout` settings.

## pen/romlin.pen / pen/romlin.lib.pen

pen.dev `.pen` v2.22 files, kept in their original format as import input.
Importing them into a project yields `.ble` and `.lib.ble` files at format
version 1 with the `penpoc` metadata key stored as `blueline`.
