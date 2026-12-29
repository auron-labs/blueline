# Responsive screens

A screen can adapt to other widths through breakpoints. Its layer tree is the desktop design, and each breakpoint holds only the properties it changes on individual layers. People and agents define breakpoints, and the editor and `blueline-cli` render them.

## Format

Breakpoints are under `blueline.responsive` in a `.ble` file, keyed by the id of a top-level frame:

```json
{
  "blueline": {
    "schemaVersion": 1,
    "responsive": {
      "dashboard": {
        "breakpoints": [
          {
            "id": "tablet", "name": "Tablet", "maxWidth": 1023, "previewWidth": 768, "previewHeight": 1024,
            "overrides": { "sidebar": { "width": 72 }, "content": { "padding": 24 } }
          },
          {
            "id": "mobile", "name": "Mobile", "maxWidth": 767, "previewWidth": 390, "previewHeight": 844,
            "overrides": {
              "sidebar": { "enabled": false },
              "content": { "padding": 16 },
              "stats-row": { "layout": "vertical", "gap": 12 }
            }
          }
        ]
      }
    }
  }
}
```

| Field | Meaning |
| --- | --- |
| `id` | Unique among the screen's breakpoints. |
| `name` | Optional label. |
| `maxWidth` | The breakpoint applies at this width and below. Unique among the screen's breakpoints. |
| `previewWidth`, `previewHeight` | The size it is designed and previewed at. `previewWidth` is at most `maxWidth` and above every narrower breakpoint's `maxWidth`. |
| `overrides` | Properties by layer id. The layers belong to this screen. |

## Resolution

At a given width, every breakpoint whose `maxWidth` is at or above it applies, widest first. At 390 both breakpoints above apply, so Mobile inherits the sidebar width from Tablet and replaces the content padding. A property with no override keeps the layer's own value.

The screen takes the width it is shown at. At a breakpoint's preview size it also takes `previewHeight`; at any other width it keeps its own height unless a breakpoint overrides `height`.

Resolution never rewrites layers. Overrides hold token references like any property, so a design-system change reaches every breakpoint. Removing a layer removes its overrides.

## What a breakpoint can override

| Group | Properties |
| --- | --- |
| Visibility | `enabled` |
| Layout | `layout`, `gap`, `padding`, `justifyContent`, `alignItems` |
| Size and position | `width`, `height`, `x`, `y`, `layoutPosition` |
| Typography | `fontFamily`, `fontSize`, `fontWeight`, `fontStyle`, `letterSpacing`, `lineHeight`, `textAlign`, `textAlignVertical`, `textGrowth`, `underline`, `strikethrough` |
| Order | `childOrder`: child ids, first to last. Children left out follow in their own order. |

- A screen's own `width`, `x`, `y` and `enabled` cannot be overridden.
- A layer that any breakpoint shows or hides takes no space while it is hidden, at every width.
- Layers cannot move to another parent between breakpoints.
- Layers inside a component instance, and layers a script generates, cannot be overridden. The instance or script node itself can.
- Duplicating, copy-pasting or moving a screen to another design takes its breakpoints along. A duplicated layer inside a screen does not take its overrides.
- A screen that is put inside another layer is no longer a screen, and loses its breakpoints.
- [Implementation tracking](implementation.md) does not report a change to breakpoints alone.

## In the editor

A screen with breakpoints has a switcher above it while it is pointed at or selected: Desktop, each breakpoint, or All. Each screen is previewed on its own; the preview is not saved in the design and is not an undo step. With a screen selected, the Responsive section adds, edits and removes its breakpoints.

While a screen shows a breakpoint, or you are editing its copy under All:

- Changes to the properties above, in the inspector or on the canvas, are written as that breakpoint's overrides. The inspector marks what the breakpoint overrides and resets it.
- Other properties, such as text and fills, are shared by every width.
- Adding, deleting, grouping and moving layers to another parent apply to every width.
- Rotating by dragging, scaling, editing path points and combining shapes are done on the desktop design.
- Dragging the screen's side or corner handle changes the width it is previewed at, going through the breakpoints as it does. The design's width does not change. Its top or bottom handle overrides the height.

### All sizes

All shows Desktop and every breakpoint side by side, widest first, each named. The desktop design stays where the screen sits and the others stand to its right, or in the nearest free space below or further right. No other screen moves.

- Each copy is the same screen. Select, move, resize, reorder, hide or edit text in any of them.
- The copy you act in is the size being edited: in Mobile a change writes Mobile's overrides, in Desktop it changes the desktop design. Text, fills and layer changes show in every copy.
- Only that copy has handles, and the inspector shows its values. The selected layer is outlined lightly in the others; clicking it there switches sizes and keeps it selected.
- A breakpoint's copy keeps its preview width, so the screen has only top and bottom handles there. The desktop copy's handles resize the design. Choose a breakpoint on its own to try other widths.

Agent tools and exports of the saved file see the design as saved, whatever the editor previews. Exports made from the editor show what is on the canvas; under All they show each screen once, where it sits, at the size being edited.

## Render a width

```sh
blueline-cli export design.ble --node dashboard --breakpoint mobile -o mobile.png
blueline-cli export design.ble --node dashboard --width 900 -o narrow.png
```

`--node` names the screen, or one layer in it. See [Export](cli.md#export).

## Agents

In `execute`, `doc.breakpoints`, `doc.setBreakpoint` and `doc.removeBreakpoint` read and define breakpoints, and `doc.set(id, property, value, {breakpoint})` sets or, with `null`, clears an override. `get_screenshot` takes `breakpoint` or `width` with `nodeId`.
