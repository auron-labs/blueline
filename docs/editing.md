# Editing designs

This guide covers projects, the canvas, components and comments. New to Blueline? Start with [Getting started](getting-started.md). For shared colours and type, see [Design systems](design-systems.md). For the Agent panel, see [The Agent panel](agent.md). Shortcuts are listed in [Keyboard shortcuts](shortcuts.md).

## Projects and documents

A project is a folder on your machine that Blueline tracks. Its designs are `.ble` files stored in a `.blueline` folder inside it, or in folders below that. A design system is a `.lib.ble` file in the same place, and a design can use one from any folder of its project. Blueline keeps its own files in folders named `assets`, `fonts` and, directly in `.blueline`, `libraries`, `scripts`, `data` and `types`, so designs in those are not listed.

Moving a design to another folder of its project with **File > Move To…** keeps its design system and images.

### Add a project

1. On **Home**, the first screen, choose **Add project**. The **+** beside **Projects** in the sidebar does the same.
2. Select the project's folder.

Blueline names the project after its folder and finds any designs already stored there. The project is listed at the top of **Home** and opens in the sidebar. A folder without a `.blueline` folder shows **Not set up** until its first design: right-click the project in the sidebar and choose **New design**, or choose it on Home and choose **Set up**.

**Home** lists ten projects a page, each with its status, git branch and when you last opened it. Press ⌘F (Ctrl+F on Windows and Linux) to search their names and folders.

Images you import, paste or capture are stored in an `assets` folder beside the design, such as `.blueline/assets/`, named by a hash of their content. The same picture is stored once, however many layers or designs in that folder use it. When you close a design, stored images that no design in the project uses any more are deleted, unless a design's kept undo history can still bring them back.

An agent that needs a photograph it cannot supply leaves a picture slot: a shape marked with a dashed edge and a description of the picture that belongs there. To fill a slot, drop an image file on it, or right-click it and choose **Choose picture…**. The image fills the slot, cropped to cover it.

Agents can also fill a picture with a freely licensed photo they find on [Openverse](https://openverse.org). Only the picture's subject is sent. Each found picture keeps its title, author, source page and licence, and `export_for_agents` lists them, so you can credit them where the licence asks. To stop agents searching, turn off **Settings › Agents › Search for pictures**.

Pasting an HTML snippet adds it to the canvas as layers, keeping its structure, text, images and common inline styles. Stylesheets and classes are not applied, and inline SVG becomes an empty box.

Pasting or importing an SVG file adds a frame the size of the artwork, with its shapes, paths, text, gradients, groups and layer names. What Blueline cannot show, such as masks other than a clip path of one shape, filters, patterns, embedded images and animation, is left out and named in the status message.

### Open, create and import designs

- Choose a project on Home to open it in the sidebar. A project with no design open opens the design you showed last, else its first design, or a new design when it has none.
- Choose a design in the sidebar to show it. An open design is shown, not opened again.
- A project's menu in the sidebar has **New design** and **Open design…** for any file. A pen.dev `.pen` v2.22 file is converted to `.ble` and copied into the project.
- In the same menu, **Import design…** copies a `.ble` or `.pen` file into the project, with its local assets and libraries. If a filename already exists, Blueline adds a number to the new one instead of overwriting.

### Project settings and missing folders

A project's menu in the sidebar has **Project settings…** (its name, an additional prompt for the agent, implementation tracking, **Locate…** for its folder, and **Remove** to take it off your projects), its **Libraries…**, **New design system…**, and **Locate folder…** (when its folder is missing). On Home, right-click a project, or choose **…** on its row, for **Open**, showing its folder, **Project settings…** and **Remove from Home**. Removing a project from the list leaves its files on disk.

A project whose folder has moved shows **Folder not found** on Home. Choose it to locate the folder.

### Saving

Blueline saves in place as you work, recovers unsaved documents, and detects changes made outside the app. The standard File menu is available. A design shows a dot in the sidebar while it has unsaved changes, and a message appears over the canvas when its file changed on disk, was deleted or is read only.

### Version history

Blueline keeps earlier versions of each design as you save. To go back to one:

1. Choose the clock button in the header, **Browse Versions…**. The design's versions open under it, grouped by day, newest first. Each shows its time and why it was kept.
2. Select a version to preview it and see how many screens it has.
3. Choose **Restore this version**.

To close the list without restoring, click outside it or press **Escape**.

Restoring is one undo step, and Blueline keeps the design as it was as a "Before restoring a version" entry.

Versions stay with a design that you rename or move to another folder. A restored version still finds the design system, images and fonts that are where they were, or that moved with the design.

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
- The inspector has three tabs. **Properties** edits whatever is selected, **Design** lists the design's [errors and warnings](design-systems.md#design-check), and **Project** lists the project's designs and design systems. Under every tab, **Export…**, **Import…** and **Present** act on the design, and **…** opens the project folder.

Undo and redo apply to document changes, including changes made by the Agent.

Undo history is kept after you close a design or quit, so you can undo your last 500 changes when you open it again. Redo is not kept. The history is cleared when the file changes outside Blueline, for example when you check out another version with git or edit the design with the command line while it is closed.

### Sections

A section groups screens on the canvas: a faint outline with a title, behind the screens in it. It draws nothing in exports or screenshots, and its screens stay ordinary top-level layers.

- Select screens and choose **Section** in the tool strip, or press S, to put a section around them. With nothing selected, drag on the canvas, or click, to add an empty one.
- Double-click the title to rename it, or edit **Name** in Properties.
- Drag a screen so its centre lands inside a section to add it; drag it outside to remove it. A screen is in one section at most.
- Drag a section by its title or outline to move it with its screens. Dragging inside it selects screens as on bare canvas.
- A section fits itself around its screens as they move, resize or are removed. An empty section keeps its size.
- Delete removes the section and keeps its screens.
- **Tidy canvas** arranges each section as one block, tallest first, so blocks of similar size sit together. Inside a section, screens are arranged the same way, with notes and components in a strip below them.

### Names on the canvas

The canvas names what it shows according to the zoom:

| Zoom | Names |
| --- | --- |
| Below 15% | Section titles only, set into each section's top edge. |
| 15% to 40% | Section titles, the screens whose whole name fits, and one **◆ components** count for each section (and one for the components in none). |
| 40% and up | Every section, screen and component, cut to its width. |

The layer under the pointer and a selected layer are always named; when several are selected, their names are placed first. Inside a section, a name leaves out the section's own prefix: **Agent feed / Live bar** reads **Live bar** in **Agent feed**. A name that would cover another is left out.

### Move around the canvas

Use the hand tool, or hold Space and drag, to pan. The zoom level at the canvas's bottom-right opens zooming, snapping to objects, pixel units and the pixel grid, the editor settings and the keyboard shortcuts. The wheel settings control the view too.

The inspector's editor settings select system, light or dark appearance and set nudging and snapping.

### Find text on the canvas

Press ⌘F (Ctrl+F on Windows and Linux), or choose **Edit > Find…**, to search the text of the design. The find bar opens at the canvas's top right. Text you have selected inside a text layer becomes the search.

- Find searches what visible text layers say, including those inside component instances. To find a layer by name, search the Layers tab.
- Matches are tinted as you type, and the current one is solid. Enter and ⇧Enter move to the next and previous match, screen by screen. The canvas pans only to bring a match into view.
- **Match case** and **Whole word** narrow the search.
- **List matches** shows every match by screen, with the layer it is in. Choose a row to go to it.
- **Select all** in the list, or ⌥Enter (Alt+Enter), selects every layer with a match, so you can restyle them together in Properties.
- Press ⌘F again to select the search. Escape closes find and selects the current match's layer.

### Preview another theme

With nothing selected, **Mode** under [**Design system**](design-systems.md#attach-switch-or-detach-a-system) in **Properties** changes the mode the whole design shows. Select a top-level frame, or anything inside one, and use **Mode** under **Appearance** to show just that frame in another mode; **Same as design** or the reset button returns it. Neither choice is saved or added to undo. Exports and agent screenshots of the open design show what the canvas shows.

### Selection colours

When a selection uses several colours, **Selection colours** lists each colour once, with the number of places it is used. The section starts folded. A selected container counts everything it holds, including instances.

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

**Outline stroke** turns a shape's stroke into a filled path above it. Find it in the Stroke section of Properties, or in Edit > Outline Stroke.

The new path uses the stroke's width, cap and join. For rectangles it also uses the stroke's inside, centre or outside alignment. A stroke colour bound to a token becomes a fill bound to the same token.

Blueline refuses to combine or outline text, icons, frames and layers inside component instances, and shows a message.

### Search projects and files

Press ⌘K (Ctrl+K on Windows and Linux), or Shift twice, from any view to search every project on Home, open or not, and the designs and design systems in them.

- Before you type, it lists the projects in the sidebar, with the current one selected, then the files edited most recently.
- Type part of a name or folder to narrow the list. Press Tab to switch between **All**, **Projects** and **Files**.
- Use the arrow keys and Enter to open a project or file. A file that is already open is marked **Open**, and Enter shows it.
- **Open folder…** adds a project that is not listed. Escape closes the search.

### Projects and the sidebar

Blueline works in one window. The sidebar down its left edge holds **Home**, the open projects and **Settings**. Any number of projects can be open. Under each project are its design systems, folders and designs, as they are in `.blueline`; the tree follows the files as they change. A design outside every project has a row of its own.

- Choose a design to show it, or press ⌘1–⌘9 to show that project's last design. Each project keeps its own Agent conversation, and its agent keeps working while another project is shown.
- A project's row shows its git branch, a spinner while its agent is working and a dot when the agent has replied since you last looked. A folded project also shows whether a design has unsaved changes.
- Choose a project or folder to fold or unfold it. A folder also unfolds when a design is moved or created into it.
- Click **Search** at the top of the sidebar and type part of a name to list the matching designs of every open project, under their folders. Use the arrow keys and Enter to open one. Escape clears the search and folds the tree as it was.
- Right-click a project, or choose **…** on its row, to create, open or import a design, create a folder or a design system, open its libraries or settings, show its folder, copy its path, or close the project or the others.
- Right-click a folder to create a design (⌘N) or a folder (⇧⌘N) in it, rename it, show it in the file manager or delete it. Deleting asks first, and names the designs outside the folder that use a design system or images in it. Each design in the folder keeps a final version in its version history.
- Right-click a design to rename, move or delete its file, show it, copy its path, import into, export or present the design shown, or close it. Double-clicking a design renames its file.
- **Home** at the top of the sidebar, or **Window > Home** (⇧⌘D), shows Home in the same window. It lists your projects, the most recently opened first, and the component libraries. Choose a project to show it.
- Opening a design from another project adds that project to the sidebar. A project stays there until you close it from its menu.
- Drag the sidebar's edge to resize it, or hide it with the button at its top. While it is hidden, a narrow rail keeps **Home** and a tile for each project in the sidebar: choose a tile to switch to its project, and a red dot marks one whose agent replied while you were away. The button at the top of the rail brings the sidebar back.
- The header above a design shows its project, folders and name. Choose the project or a folder to show it in the sidebar; in a deeper path, **…** stands for the folders above the last two. Choose the name for the same actions the design has in the sidebar. **Read only**, **Conflict**, **Missing** or **Unsaved draft** appears beside the name when it applies. A design system also has its [**Catalogue** and **Canvas**](design-systems.md) switch there; in the catalogue the header offers **Import tokens**, **Export tokens**, undo, redo and the panels, and the inspector's **Export…** and **Present** and the header's **Browse Versions…** are in **Canvas**.
- In a narrow window, the tabs of the side panels that are not chosen show their icons alone.
- **File > Close Design** (⌘W) closes the design shown; closing a project's last design shows Home. **Close Window** (⇧⌘W) closes the window with every project in it. Both follow the normal save and close flow.
- **Window > Toggle Left Panel** (⌘\\) hides or shows the Agent, Layers, Assets and Comments panel.

Click an inspector section's header to fold or unfold it. Export, import and present are at the bottom of the inspector. See [Export and present](export.md).

## Layer properties

Select a layer to edit it in **Properties**. The top of the panel has its name, the eye that hides or shows it, and **…**, which groups, duplicates, deletes or makes a component of the selection and selects a parent layer. The sections below follow:

- **Layout**: position, rotation, size and auto layout. Choose Fixed, Hug or Fill inside **W** and **H**. A frame or group with auto layout has a grid that places its children, **Gap** (with Packed, Between or Around) and **Padding**, set for all sides or one side at a time. A layer placed by auto layout takes its position from its parent; **Ignore auto layout** lets you place it yourself.
- **Appearance**: opacity, corner radius, the frame's mode and **Clip content**.
- **Fill** and **Stroke**: **+** adds one. Each row shows or hides, and removes, its paint. Choose the row to open its choices beside the panel: a fill's type (solid, gradient, image or mesh), its blend mode and opacity, or a searchable list of colour tokens.
- **Link**: the frame that clicking the layer goes to while presenting. **+** adds it. See [Link screens together](export.md#link-screens-together).
- **Effects**: **+** adds a drop or inner shadow, a layer or background blur, or **Noise**. Noise is a grain for film, felt or paper texture, with a **Size**, a **Density** and a colour. It covers the box of a rectangle, a frame with a fill or a border, a note, script, browser or image, and otherwise what the layer paints, so on a group it covers everything in the group. Add it to an unfilled rectangle laid over an artboard to grain the whole artboard.
- **Metadata** and **Export**: **+** adds the first entry.

A field with a hexagon is set by a token: click it to choose another token, **Detach** it to keep its current value, or **Go to token** to open the design system that defines it. A bound fill or stroke offers them in the choices beside the panel. With nothing selected, Properties shows the design itself: its [design system](design-systems.md#attach-switch-or-detach-a-system), [component libraries](libraries.md#add-a-library-to-a-project), [metadata](#metadata) and [export](export.md).

## Components

A component is a reusable layer. Places where you use it are instances, and they stay linked to the source.

1. Draw and select a layer, then choose **Create component** from **…** at the top of the inspector.
2. Open **Assets** and click a component under **Components** to insert an instance, or drag it onto the canvas. **+** beside the search also makes a component of the selection.
3. Edit the source to update every linked instance.

Edits made to an instance become overrides on that instance only. **Overrides** in the instance's properties lists each one; reset them one at a time, or with **Reset all overrides**. The component's name under the instance's name goes to the source, and **Detach instance** under **…** makes an independent copy.

### Slots

A slot is a flexible region inside a component where each instance can hold its own content.

1. In the component's source, select an empty frame.
2. Under **Slot** in the inspector, choose **Make slot**. The frame is hatched on the canvas. The hatching does not appear in exports.
3. Use **+** beside **Slot** to pick suggested components from this file and from attached libraries. Use × to drop one.
4. Choose **Remove slot** to turn the slot back into a plain frame.

In an instance, select the slot and choose a suggestion to insert a linked instance. You can also drag a component from **Assets** into it, or paste. Content you add belongs to that instance.

### Starter kit

**Add starter kit** in **Assets** (in the empty list, or in the **⋯** menu of the **Design system** row) copies the shadcn-style Starter UI components into the document, with their tokens and Light and Dark modes.

To use them as a linked library instead, choose **Add starter library** under **Component libraries** on Home, then add it to a project from the project's **Libraries…**. Two starters are bundled: Starter UI (shadcn-style) and Starter UI (UIArc-style). See [Component libraries](libraries.md).

## Metadata

A design can carry metadata: text entries, each a name and a value, such as `route` = `/login`. With nothing selected, use **Metadata** in the **Properties** tab of the right sidebar to add, edit and remove entries (**+** adds one). Agents see a design's metadata in `list_designs` and `get_app_state`.

Layers carry metadata too, with the same entries plus who set each one, a person or an agent. Select a layer and use **Metadata** in Properties (**+** adds the first entry); keys are lowercase and unique per layer. Agents read layer metadata in `get_app_state` and the agent export, and set it with `set_metadata` and a `nodeId`.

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
