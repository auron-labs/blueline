# Design systems

A design system is the one place a project keeps its shared values and parts. It is stored as a normal `.lib.ble` file and holds:

- tokens: named values such as a colour, a size or a font, which designs bind to instead of copying the value;
- modes: sets of token values, such as a light and a dark theme, that you switch between;
- text styles and reusable artwork, including components;
- catalogue notes that describe how to use them.

When you edit the system, every design bound to it updates.

## Create and use a design system

1. In a project, choose **New design system**. Start it empty, or from one of the [starter looks](#starter-looks), which is copied into the project under the name you give it.
2. In the catalogue, fill in **Overview**, **Colours**, **Typography**, **Spacing and shape** and **Components**. Create reusable artwork in **Canvas**; **Catalogue** and **Canvas** in the header switch between them. The catalogue previews use the same renderer as the editor. Cabinet and Console are example mode names, not built-in themes.
3. Choose **New design using this system**. Or save an existing design and [attach the system to it](#attach-switch-or-detach-a-system).
4. In **Assets**, apply colours and text styles from **Tokens**, or use the inspector's binding picker. Click or drag a component to insert a linked instance.
5. Switch the preview mode in the catalogue, or the canvas theme in [**Properties**](editing.md#preview-another-theme), to inspect another theme.

## Attach, switch or detach a system

With nothing selected, **Design system** in **Properties** names the design's system, counts its tokens, text styles and components, sets the **Mode** the design shows and counts the values bound to the system. **N to bind** opens the **Design** tab, which lists values that could be bound. **…** opens the system file or detaches it.

Choose the system's name, or **Attach a design system**, to search the project's systems and the [starter looks](#starter-looks). A starter look is copied into `.blueline`. **Browse…** picks a system file elsewhere, and **New system from code…** prepares a request in the [Agent panel](agent.md).

- **Attach.** A design with no system gets it at once. Values that match its tokens are bound, and the rest stay as they are.
- **Switch.** Blueline first says what will change, and changes nothing until **Switch**. Values bound to a token of the same name move to the new system, as do text styles and components. Other bound values keep their current look in each mode, as plain values. A component instance with no match stays linked to the old system, and a script layer that would otherwise look different becomes ordinary layers.
- **Detach.** **Detach system** keeps every value's current look as a plain value. Component instances stay linked to the system, which is then listed under **Component libraries**.

Each is one undo step. Undo leaves a copied starter look in the project.

## Find your way round the catalogue

- The tabs choose a section, and show how many items each holds.
- Search names, groups and usage notes in the field beside the tabs, or press ⌘F (Ctrl+F on Windows and Linux). It searches every section at once, and the tab counts follow. Choose a result to open its section. Escape clears the search.
- **Preview** in **Typography** and **Components** chooses the mode and the surface behind the artwork; **Contract** offers the mode alone. A system with more than one mode axis also offers **Preview** above its tokens, with the axis whose modes are listed side by side.
- The agent button in the header opens the [Agent panel](agent.md#design-with-a-design-system) beside the catalogue.
- Select a token, text style or component to edit it in the inspector on the right. With nothing selected, the inspector edits the system: choose the open tab again, or another tab, to get back to it.

### Colours, spacing and shape

**Colours** is one table with a column per mode. A linked value shows the token it points at and the colour that resolves to. **Spacing and shape** shows radius tokens as tiles and lists the rest, with a bar for each length at four times its size. A number that differs between modes is listed once per mode.

Fold a group from its heading. Values are edited in the [inspector](#edit-with-the-inspector).

- **New colour**, or **New token** for a number, text or true/false value, opens a row under the selected token of the same kind, copying its values and group. Type the name and press Enter to add it, or Escape to drop it.
- Double-click a token to rename it in place.

### Typography and components

**Typography** lists each text style with its family, size and weight, a specimen at that size and its usage note. **Components** shows each component's artwork from Canvas with its name and id. Fold a group from its heading, and select a style or component to edit it in the [inspector](#edit-with-the-inspector).

- **New text style** asks for a name. Press Enter to add it, or Escape to drop it.
- **Create in Canvas** opens Canvas, where you make components.

### Overview and guidance

**Overview** counts what the system holds and shows its guidance, which people and agents read. Each count opens its section. **Edit guidance** turns the text into a Markdown editor: **Save** (⌘S, or Ctrl+S) keeps it and **Cancel** (Escape) drops the changes.

## Edit with the inspector

| Selection | What you can change |
| --- | --- |
| The system | Title and modes. **Show in folder** opens the system file's folder. |
| Token | Name (press Enter), value, group and usage notes. A colour has a value for each mode. A number or text that is the same in every mode has one value; **Set a value per mode** in the **...** menu splits it. The link button points a value at another token. |
| Text style | Family, size, weight, letter spacing, style, colour, group and usage notes. |
| Component | Name, group and usage notes. **Edit in Canvas** opens the definition; the copy button takes the reference designs place it by. |

**Delete token** and **Delete text style** are at the bottom of the inspector. Deleting a text style keeps its `type.<name>.*` tokens. A new group is made with **New group…** in the **Group** list.

### Modes

Under **Modes** in the system inspector:

- **Add mode** adds one that starts as a copy of the mode you pick. **Add mode axis** in the **...** menu starts a second set of modes, such as density beside light and dark.
- The first mode of an axis is its default; **Make default** in a mode's menu changes it.
- **Rename** a mode from its menu, or an axis in its name field. When other designs in the project name it, you choose whether to rename it in those designs too, one undo step each. Designs left on the old name no longer follow it.
- **Remove mode** drops the mode and its values. When other designs name it, Blueline lists them first and does not change them.

## Keep designs and the system in step

- Save a source token edit to refresh open designs that use it. Local instance overrides stay intact.
- **Reload system** reads edits made outside Blueline. If a reload fails, the system labels the last version it loaded.
- Undo and redo belong to each document. Undoing an edit in a design does not undo a separately saved library.

### Rename and remove tokens

Rename a token in its inspector, or by double-clicking it in the catalogue. The old name stays as an alias.

When other designs in the project bind the token, you choose:

- **Rename in N designs too**: Blueline opens each design and changes it in one undo step.
- **Only in this system**.

**Delete token** lists the designs that still use it first. It never changes them.

### Design check

The inspector's **Design** tab lists what is wrong with the design. It shows the number of errors, and groups the findings by what is wrong, errors first:

| Group | Findings |
| --- | --- |
| **Missing tokens** (error) | Bindings to tokens the system does not have, or that have no value in the mode shown. **Choose…** swaps in another token. |
| **Unlinked copies** (error) | Copies of system components that are no longer linked. |
| **Missing icons**, **Script errors** (errors) | Icons that cannot be drawn and scripts that fail. |
| **Not using tokens** | Fills, strokes, spacing, radii and type values that equal a system token in the current mode. |
| **Spills past its frame**, **Overlapping screens**, **Broken links**, **Low contrast**, **Generated ids**, **Placeholder text** | Layout and content problems, such as content past a frame's edge or "Lorem ipsum". |
| **Suggestions** | Patterns that make a design look generated, such as a default typeface on a design with no system, a card inside a card or more than six font sizes on one screen, and layers that repeat. They do not count as problems. |

Click a finding's layer to select it, or the locate button to zoom to it.

**Not using tokens** has one row for each value and the token it matches. **Bind** fixes every layer in the row, and **Bind N values to tokens** fixes the whole design, each in one undo step. Open a row to see its layers. To leave a value as it is, choose **Keep as is** from the layer's menu: the choice is saved with the design, `check_design` respects it, and undo takes it back. A kept value that you change is checked again.

With layers selected, the tab narrows to them: each value with the token it should use, and **Bind all**. Choose **Whole design** to see everything again. Picking a layer from the whole list keeps the whole list.

**Make component**, under **Suggestions**, turns layers that repeat within the design into one component and instances of it. What differs between the copies becomes instance overrides. Blueline does not offer it for repeated screens, or when a copy could not be kept as it is: when the first copy sets a property that another leaves unset, or when a layer inside a copy has comments, metadata or a component of its own.

## Dependencies

Keep the `.lib.ble` library for all modes, artwork and notes. Relative images and imported libraries remain dependencies. A `.lib.ble` is not a self-contained asset archive.

Project **Import design** copies local dependencies.

## Example: Romlin

Use **File → Open** with [romlin.lib.ble](../fixtures/romlin.lib.ble) and [romlin.ble](../fixtures/romlin.ble) for a complete example.

Romlin includes Cabinet and Console modes, a Body style, a Button, a card containing a nested Button, and a consumer override. It uses the installed DejaVu Sans font and needs no downloaded assets.

## Import and export tokens

### Import tokens

**Import tokens** accepts a declared subset of DTCG 2025.10 (the Design Tokens Community Group format):

- nested groups,
- scalar aliases,
- sRGB colours,
- `px` dimensions,
- numbers,
- numeric font weights,
- single font families.

Legacy hex colours are accepted as compatibility input.

1. Choose **Import tokens**, or drop a token JSON file onto the window.
2. Choose the destination mode.
3. Review the diagnostics.
4. Import the supported entries.

To try it, use [romlin.tokens.json](../fixtures/romlin.tokens.json).

### Export tokens

**Export tokens** writes the supported subset for one mode you choose, with a visible report of anything left out. sRGB and alpha values use 8-bit channels.

These are reported, not approximated:

- composite typography,
- shadows,
- gradients,
- unsupported colour spaces and units,
- full resolver and theme manifests.

There is no verified Claude-specific token adapter.

## Design with an agent

An agent can read a system's tokens, modes, text styles and components and create designs bound to it. See [The Agent panel](agent.md#design-with-a-design-system). A system's tokens can also be [linked to the code's theme files](implementation.md#link-a-design-systems-tokens), so a changed token shows up as work to do.

### Starter looks

You can start a new system from a starter look, and so can an agent when a project has no system and the request leaves the look open. Starter looks are complete systems with tokens, text styles, eight components and an overview saying what each is for. A look is copied into the project's `.blueline` folder under a new name, so the copy is the project's own; an agent then changes it to fit the product.

| Look | For |
| --- | --- |
| Switchboard | Dense dark operations tools: dispatch, monitoring, queues |
| Kanton | Calm, exact information products on true grey, light and dark |
| Glasshouse | Consumer phone apps drenched in one deep green |
| Duplex | Programmes and listings in two print inks |
| Pebble | Friendly everyday apps on mint, light and dark |
| Datum | Engineering and inventory tools drawn like a technical drawing |
