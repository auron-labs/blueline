# Editing designs

This guide covers projects, the canvas, components and comments. For shared colours and type, see [Design systems](design-systems.md). For the Agent panel, see [The Agent panel](agent.md).

## Projects and documents

A project is a folder on your machine that Blueline tracks. Its designs are `.ble` files stored in a `.blueline` folder inside it. A design system is a `.lib.ble` file in the same place.

### Add a project

1. Open **Projects**, which is the first screen.
2. Choose **Add project**.
3. Select an existing folder and give the project a name.

Blueline creates the `.blueline` folder and finds any designs already stored there.

Images you import, paste or capture are stored in `.blueline/assets/`, named by a hash of their content. The same picture is stored once, however many layers or designs use it. When you close a design, stored images that no design in the project uses any more are deleted. Until then, undo can still bring a removed image back.

### Create, import and resume designs

- **New design** creates a document and opens it.
- **Import design** copies an existing `.ble` document into the project. It also accepts a pen.dev `.pen` v2.22 file, which is converted to `.ble`. Local assets and libraries are copied too. If a filename already exists, Blueline adds a number to the new one instead of overwriting.
- **Resume design** returns to the last design you opened in that project.

### Standalone files and missing folders

Use **Documents** to reach standalone files and recovered drafts.

If a project's folder has moved, the project offers **Locate folder**. Removing a project from the list leaves its files on disk.

### Saving

Blueline saves in place as you work, recovers unsaved documents, and detects changes made outside the app. The standard File menu is available. The editor status bar shows whether a file is saved, edited, missing or in conflict.

## The canvas and tools

Choose a tool in the toolbar, then drag on the canvas to draw.

- **Layers** selects and organises the layers in the document.
- **Assets** holds components, imported libraries and variables. A variable is a named value, such as a colour or a size, that layers can use.
- The inspector edits whatever is selected.

Undo and redo apply to document changes, including changes made by the Agent.

### Move around the canvas

Use the hand tool, or hold Space and drag, to pan. **Fit**, the zoom controls and the wheel settings control the view.

The inspector's editor settings select system, light or dark appearance and set nudging and snapping.

### Selection colours

When a selection uses several colours, **Selection colors** lists each colour once, with the number of places it is used. A selected container counts everything it holds, including instances.

Change a colour there and every use changes together, as one undo step. A colour bound to a token is listed by token. It stays bound until you unlink it or pick another token with the ◇ button.

### Auto-layout grips

An auto-layout frame arranges its children in a row or column with padding and gaps. To change the spacing by dragging:

1. Select an auto-layout frame and hover over it. Grips appear over the padding bands and the gaps between children.
2. Drag a padding grip to change that side. Hold Alt to change the opposite side too, or Shift to change all sides.
3. Drag a gap grip to change the gap.

Values snap like other moves and show live while you drag.

Spacing bound to a token shows a muted grip. It does nothing until you unlink the token in the inspector. Grips are hidden when the zone is thin, when the zoom is low, or when `justifyContent` spaces the children.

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

The editor window holds every project you have open. The rail down its left edge shows one tile per project; the tabs above the toolbar are the open designs of the project shown. A design outside every project opens in a window of its own.

- Choose a tile, or press ⌘1–⌘9, to show that project. Each project keeps its own tabs, selection and Agent conversation, and its agent keeps working while another project is shown. A dot on the tile marks a running agent or unsaved changes.
- Hover a tile to see the project's folder and open designs, and choose a design to show it.
- The home button at the top of the rail returns to the Projects screen, and **+** opens another project. The gear opens Settings.
- Opening a design from another project adds that project to the rail. A project leaves the rail when its last tab closes.
- Double-click a tab, or choose **Rename…** from its menu, to rename the design's file.
- The **+** beside the tabs creates a design, opens another design in the project, or opens a file from disk. The inspector's **Project** tab lists the same designs.
- **File > Close Tab** (⌘W) closes the design shown, and **Close Window** (⇧⌘W) closes the window with every project in it. Both follow the normal save and close flow.

Inspector sections are cards. Click a header to fold or unfold it. Import, export and presentation actions stay in the inspector.

## Components

A component is a reusable layer. Places where you use it are instances, and they stay linked to the source.

1. Draw and select a layer, then choose **Create component** in its inspector.
2. Open **Assets** and insert instances from **Components**.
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

**Starter kit** in **Assets** copies the shadcn-style Starter UI components into the document, with their tokens and Light and Dark modes.

To use them as a linked library instead, choose a starter's **Add** button under **Libraries** on the dashboard, then add it to a project. Two starters are bundled: Starter UI (shadcn-style) and Starter UI (UIArc-style).

## Metadata

A design can carry metadata: text entries, each a name and a value, such as `route` = `/login`. With nothing selected, the **Design** tab of the right sidebar has a **Metadata** box where you add, edit and remove entries. Agents see a design's metadata in `list_designs` and `get_app_state`.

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
