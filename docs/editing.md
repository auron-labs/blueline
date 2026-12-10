# Editing designs

This guide covers projects, the canvas, components and comments. New to Blueline? Start with [Getting started](getting-started.md). For shared colours and type, see [Design systems](design-systems.md). For the Agent panel, see [The Agent panel](agent.md). Shortcuts are listed in [Keyboard shortcuts](shortcuts.md).

## Projects and documents

A project is a folder on your machine that Blueline tracks. Its designs are `.ble` files stored in a `.blueline` folder inside it. A design system is a `.lib.ble` file in the same place.

### Add a project

1. On **Home**, the first screen, choose **Add project**. The **+** at the bottom of the rail does the same.
2. Select the project's folder.

Blueline names the project after its folder, creates the `.blueline` folder and finds any designs already stored there. The project opens on the rail.

Images you import, paste or capture are stored in `.blueline/assets/`, named by a hash of their content. The same picture is stored once, however many layers or designs use it. When you close a design, stored images that no design in the project uses any more are deleted, unless a design's kept undo history can still bring them back.

An agent that needs a photograph it cannot supply leaves a picture slot: a shape marked with a dashed edge and a description of the picture that belongs there. To fill a slot, drop an image file on it, or right-click it and choose **Choose picture…**. The image fills the slot, cropped to cover it.

Agents can also fill a picture with a freely licensed photo they find on [Openverse](https://openverse.org). Only the picture's subject is sent. Each found picture keeps its title, author, source page and licence, and `export_for_agents` lists them, so you can credit them where the licence asks. To stop agents searching, turn off **Settings › Agents › Search for pictures**.

Pasting an HTML snippet adds it to the canvas as layers, keeping its structure, text, images and common inline styles. Stylesheets and classes are not applied, and inline SVG becomes an empty box.

### Open, create and import designs

- Choose a project on Home, or its tile on the rail. A project with no design open opens the design you showed last, else its first design, or a new design when it has none.
- The **+** beside the tabs offers **New design**, the project's designs that are not open, and **Browse…** for any file. A pen.dev `.pen` v2.22 file is converted to `.ble` and copied into the project.
- Right-click a project on Home and choose **Import design…** to copy a `.ble` or `.pen` file into it, with its local assets and libraries. If a filename already exists, Blueline adds a number to the new one instead of overwriting.

### Project settings and missing folders

Right-click a project on Home for **Project settings…** (its name, an additional prompt for the agent, and implementation tracking), its **Libraries…**, **New design system…**, **Locate folder…** and **Remove from projects**. Removing a project from the list leaves its files on disk.

A project whose folder has moved shows **Folder not found** on Home. Choose it to locate the folder.

### Saving

Blueline saves in place as you work, recovers unsaved documents, and detects changes made outside the app. The standard File menu is available. A tab shows a dot while its design has unsaved changes, and a message appears over the canvas when its file changed on disk, was deleted or is read only.

### Version history

Blueline keeps earlier versions of each design as you save. To go back to one:

1. Choose the clock button in the header, **Browse Versions…**.
2. Select a version to preview it. Each is labelled with its time and why it was kept.
3. Choose **Restore this version**.

Restoring is one undo step, and Blueline keeps the design as it was as a "Before restoring a version" entry.

| Label | Kept |
| --- | --- |
| Autosaved | As you save changes, at most one per five minutes. |
| Before agent changes | Before an agent changes the design, once per request. |
| Before restoring a version | Before you restore an earlier version. |
| Before deleting | Before a design is deleted. |

Blueline keeps every version from the last day, the newest of each hour for the last week, and the newest of each day for the last month. Versions are stored in [Blueline's own folder](install.md#where-blueline-keeps-its-files), not in the project, so they are not committed with it.

### Compare with before

To see what a change did to a layer:

1. Select one layer.
2. Choose **Edit → Compare with Before**, or right-click the layer and choose **Compare with Before**.

Blueline lays the earlier layer over the current one, split by a divider. Drag the divider to move between **Before** and **After**. **Earlier change** and **Later change** step through the design's undo steps. The step before the oldest one is the version saved before you opened the design.

Press Esc or choose **Close comparison** to finish.

## The canvas and tools

Choose a tool in the strip on the canvas's left edge, then drag on the canvas to draw. The shape tool holds rectangle, ellipse, line and polygon; choose it to pick one.

- **Layers** selects and organises the layers in the document.
- **Assets** holds the design system, components and tokens. **Components** lists what you can place; **Tokens** lists the system's colours, sizes and text styles, and this design's variables. A variable is a named value, such as a colour or a size, that layers can use.
- The inspector has four tabs. **Properties** edits whatever is selected, **Design** lists the design's [errors and warnings](design-systems.md#design-check), **Project** lists the project's designs and design systems, and **To Dos** keeps the project's [to do list](#to-dos).

Undo and redo apply to document changes, including changes made by the Agent.

Undo history is kept after you close a design or quit, so you can undo your last 500 changes when you open it again. Redo is not kept. The history is cleared when the file changes outside Blueline, for example when you check out another version with git or edit the design with the command line while it is closed.

### To dos

The **To Dos** tab is a checklist for the project. Select **+** to add a task. It is kept with the layer you have selected, if any, and the design that is open. Tick a task to mark it done, or select **×** to delete it.

Agents work from the same list. They can read it, add tasks for things they notice but were not asked to change, tick off the ones they finish, and delete ones that no longer apply. See [Agent tools](agent.md#tools).

The list is stored in `.blueline/todos.json` in the project folder, so it is committed with the designs. Changes to it are not part of a design's undo history.

### Sections

A section groups screens on the canvas: a faint outline with a title, behind the screens in it. It draws nothing in exports or screenshots, and its screens stay ordinary top-level layers.

- Select screens and choose **Section** in the tool strip, or press S, to put a section around them. With nothing selected, drag on the canvas, or click, to add an empty one.
- Double-click the title to rename it, or edit **Name** in Properties.
- Drag a screen so its centre lands inside a section to add it; drag it outside to remove it. A screen is in one section at most.
- Drag a section by its title or outline to move it with its screens. Dragging inside it selects screens as on bare canvas.
- A section fits itself around its screens as they move, resize or are removed. An empty section keeps its size.
- Delete removes the section and keeps its screens.
- **Tidy canvas** arranges each section as one block, and the screens within it.

### Move around the canvas

Use the hand tool, or hold Space and drag, to pan. The zoom level at the canvas's bottom-right opens zooming, snapping to objects, pixel units and the pixel grid, the editor settings and the keyboard shortcuts. The wheel settings control the view too.

The inspector's editor settings select system, light or dark appearance and set nudging and snapping.

### Preview another theme

With nothing selected, **Theme** in **Properties** changes the mode the whole design shows. Select a top-level frame, or anything inside one, to show just that frame in another mode; **Same as design** or the reset button returns it. Neither choice is saved or added to undo. Exports and agent screenshots of the open design show what the canvas shows.

### Selection colours

When a selection uses several colours, **Selection colors** lists each colour once, with the number of places it is used. A selected container counts everything it holds, including instances.

Change a colour there and every use changes together, as one undo step. A colour bound to a token is listed by token. It stays bound until you detach it or choose another token from its menu.

### Auto-layout grips

An auto-layout frame arranges its children in a row or column with padding and gaps. To change the spacing by dragging:

1. Select an auto-layout frame and hover over it. Grips appear over the padding bands and the gaps between children.
2. Drag a padding grip to change that side. Hold Alt to change the opposite side too, or Shift to change all sides.
3. Drag a gap grip to change the gap.

Values snap like other moves and show live while you drag.

Spacing bound to a token shows a muted grip. It does nothing until you detach the token in the inspector. Grips are hidden when the zone is thin, when the zoom is low, or when `justifyContent` spaces the children.

### Combine shapes

Select two or more rectangles, ellipses (including arcs and rings), polygons or paths. Then choose **Union**, **Subtract**, **Intersect** or **Exclude**, in the inspector or the Edit menu. The shapes merge into one editable path.

- The result takes the place, parent, fill, stroke and effects of the bottom-most shape.
- **Subtract** removes every other shape from the bottom-most one.
- Rotation and flips are applied to the outline.
- The whole change is one undo step.

### Outline stroke

**Outline stroke** turns a shape's stroke into a filled path above it. Find it in the Stroke section, or in Edit > Outline Stroke.

The new path uses the stroke's width, cap and join. For rectangles it also uses the stroke's inside, centre or outside alignment. A stroke colour bound to a token becomes a fill bound to the same token.

Blueline refuses to combine or outline text, icons, frames and layers inside component instances, and shows a message.

### Projects and tabs

Blueline works in one window. The rail down its left edge shows Home and a tile for each open project; the tabs in the header above are the open designs of the project shown. **+** opens a new design, one of the project's closed designs, or **Browse…** and **Import…**. A design outside every project gets a tile of its own.

- Choose a tile, or press ⌘1–⌘9, to show that project. Each project keeps its own tabs, selection and Agent conversation, and its agent keeps working while another project is shown. A dot on the tile marks a running agent or unsaved changes.
- Hover a tile to see the project's folder and open designs, and choose a design to show it. Right-click it to show its folder, copy its path, or close the project or the others.
- The home button at the top of the rail, or **Window > Home** (⇧⌘D), shows Home in the same window. It lists the projects you have opened before, those on the rail first, and the component libraries. Choose a project to show it.
- Opening a design from another project adds that project to the rail. A project stays on the rail until you close it from its menu.
- Double-click a tab, or choose **Rename…** from its menu, to rename the design's file.
- **File > Close Tab** (⌘W) closes the design shown; closing a project's last design shows Home. **Close Window** (⇧⌘W) closes the window with every project in it. Both follow the normal save and close flow.

Click an inspector section's header to fold or unfold it. Export and Present are in the header. See [Export and present](export.md).

In **Properties**, a filled field is one you can edit. A field with a hexagon and an outline is set by a token and locked: click it to choose another token, **Detach** it to keep its current value, or **Go to token** to open the design system that defines it. A muted field with a lock is set by auto layout, such as the position of a layer it places or the size of a layer that fills its space. With nothing selected, Properties shows the design's system, imports and theme.

## Components

A component is a reusable layer. Places where you use it are instances, and they stay linked to the source.

1. Draw and select a layer, then choose **Create component** in its inspector.
2. Open **Assets** and click a component under **Components** to insert an instance, or drag it onto the canvas. **+** beside the search also makes a component of the selection.
3. Edit the source to update every linked instance.

Edits made to an instance become overrides on that instance only. **Detach instance** makes an independent copy.

### Slots

A slot is a flexible region inside a component where each instance can hold its own content.

1. In the component's source, select an empty frame.
2. Choose **Make slot** at the top of the inspector. The frame is hatched on the canvas. The hatching does not appear in exports.
3. Use **+** beside **Slot** to pick suggested components from this file and from attached libraries. Use × to drop one.
4. Choose **Remove slot** to turn the slot back into a plain frame.

In an instance, select the slot and choose a suggestion to insert a linked instance. You can also drag a component from **Assets** into it, or paste. Content you add belongs to that instance.

### Starter kit

**Add starter kit** in **Assets** (in the empty list, or in the **⋯** menu of the **Design system** row) copies the shadcn-style Starter UI components into the document, with their tokens and Light and Dark modes.

To use them as a linked library instead, choose **Add starter library** under **Libraries** on Home, then add it to a project from the project's **Libraries…**. Two starters are bundled: Starter UI (shadcn-style) and Starter UI (UIArc-style). See [Component libraries](libraries.md).

## Metadata

A design can carry metadata: text entries, each a name and a value, such as `route` = `/login`. With nothing selected, the **Properties** tab of the right sidebar has a **Metadata** box where you add, edit and remove entries. Agents see a design's metadata in `list_designs` and `get_app_state`.

Layers carry metadata too, with the same entries plus who set each one, a person or an agent. Select a layer and use **Metadata** in Properties; keys are lowercase and unique per layer. Agents read layer metadata in `get_app_state` and the agent export, and set it with `set_metadata` and a `nodeId`.

Taking a screenshot of a page in the browser adds the page's address as the `url` entry, replacing any earlier value.

## Comments

Comments are review notes for people and agents. They are separate from `note` layers, which are visible sticky notes on the canvas.

To add a comment:

- Choose the **Comment** tool (C) and click a layer or an empty spot, or
- Choose **Comment on selection** in the **Comments** tab.

Open comments show as numbered pins at the top right of their layer, or at their canvas point. Pins are editor chrome only. They never appear in exports, screenshots or renders.

The **Comments** tab lists comments with an Open or Resolved filter. For each one you can:

- choose **Go to** to select the layer and centre the view,
- choose **Resolve** or **Reopen**,
- delete it.

A comment whose layer was deleted stays in the list as "Layer removed". Comments are undoable edits and are stored in the `.ble` file under the `blueline` key.

Agents can read and answer comments. See the [tool reference](agent.md#tools).
