# Designs as project files

A project's designs are `.ble` files in its `.blueline` folder. `create_design` and `create_design_system` create the folder when it is missing; never create it yourself.

## App and headless mode

`get_app_state` returns `mode`: `"app"` or `"headless"`.
- `app`: the Blueline app is running. Edits show live in the editor and can be undone there.
- `headless`: the app is not running. There is no window, edits stay in memory until `save` writes the file, and the `browser` tool is not offered.

In headless mode an open design whose file changes on disk (the app, another process, git) is reloaded. Edits you made in this session and had not saved are discarded, and the next call on that design fails once with a message saying so; re-apply your edits to the current version. `save {filePath}` after each coherent set of edits to keep them.

## Designs

- `list_designs` lists the project's designs and design systems with their `filePath`, their `folder` inside `.blueline` when they are in one, whether they are open, and each design's attached system (pass its name as `designSystem` to `create_design`). The project is the Agent panel's, else the focused editor window's, else the one selected on the dashboard. `get_app_state` lists the open designs, node counts and the current selection.
- A design's metadata is text the person attached, such as the route or URL it mocks up; `list_designs` and `get_app_state` return it as `metadata`. Change it with `set_metadata {filePath, metadata}`: a string sets an entry, `null` removes one. Record a design's route there when you create it for a known route. Pass `nodeId` to attach entries to one layer instead, such as the ticket or status of a screen; `get_app_state` returns them as `layerMetadata` and `export_for_agents` lists them on each layer.
- A design holds one feature area or section, with each of its screens as a top-level frame, grouped in a `section` named for the feature when there are several (`execute.md`). Put a new screen in the design that already covers its area (check `list_designs`), and create a design only for a new area or when the user asks for a separate file.
- `create_design {name, designSystem?}` adds a design to the project's `.blueline` folder, opens it and returns its `filePath`. Name it after the area, not one screen. Pass the project's system by name as `designSystem` so the design is attached to it with its modes. A duplicate name gets a number.
- `open_design {filePath}` opens an existing design, or focuses it. `execute` and `get_style` also open a closed design for you.
- `rename_design {filePath, name}` renames a design's file (name without extension) and returns the new `filePath`; use it from then on. Design systems cannot be renamed.
- `delete_design {filePath}` deletes a design. The user is asked first and may decline; then the call fails and nothing is deleted. Delete only a design the user asked you to delete, and say in your summary that you did. Design systems are deleted with `delete_design_system` (`design-system-editing.md`).

## Saving

`save {filePath}` writes the open document to its file. Call it for each design you changed before you finish, and reply with a short summary of what changed and in which files.
