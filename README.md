<img src="assets/icon.svg" width="64" height="64" alt="">

# Maquette

A native desktop design editor with local projects, `.mqt` documents, reusable components, and a local AI Agent panel. Built with [MyGo](https://github.com/egoist/mygo) and Onevra.

## Run

Install Go 1.27.3 and use a desktop session with the native libraries required by [MyGo](https://github.com/egoist/mygo). From this directory:

```sh
go run ./cmd/maquette
```

Maquette ships as two programs built from the same code. `Maquette.app` (`cmd/maquette`) is the desktop app and reads no command-line arguments. `maquette-cli` (`cmd/maquette-cli`) runs every headless command (see [Command line](#command-line)); an unknown command prints usage and exits 2, and it never opens a window. Run it from source with `go run ./cmd/maquette-cli <command>`.

`mise run build` builds `bin/maquette` and `bin/maquette-cli`. `mise run dist` packages `dist/<os>-<arch>/Maquette.app` with `maquette-cli` bundled inside it, and copies the same `maquette-cli` to `dist/<os>-<arch>/maquette-cli`. Both ship the icon sets' licences from `docs/third-party`. `mise run dev` runs the app from source with `MAQUETTE_CLI` pointing at a fresh `bin/maquette-cli`.

The app opens **Projects**. Choose **Add project**, select an existing folder, and give it a name. Maquette creates a `.maquette` directory inside that folder and discovers designs already stored there.

Choose **New design** to create and open a document. **Import design** copies an existing `.mqt` document, or a pen.dev `.pen` v2.22 file converted to `.mqt`, and its local assets and libraries into the project. Existing filenames receive a numeric suffix instead of being overwritten. **Resume design** returns to the last design opened in that project.

Use **Documents** to reach standalone files and recovered drafts. Missing project folders offer **Locate folder**; removing a project from the list leaves its files on disk.

## Edit a design

Choose a toolbar tool, then drag on the canvas to draw. **Layers** selects and organizes the document; **Assets** contains components, imported libraries, and variables. The inspector edits the selection. Undo and redo apply to document changes, including Agent edits. When a selection (or a container and what it holds, instances included) uses several colors, **Selection colors** lists each one once with its number of uses. Changing a color recolors every use in one undo step; token-bound colors are listed by token and stay bound until you unlink them or pick another token with ◇.

Use the hand tool or Space-drag to pan. **Fit**, the canvas zoom controls, and the wheel settings control the viewport. The inspector's editor settings select system, light, or dark appearance and configure nudging and snapping.

Select an auto-layout frame and hover it to reveal grips over its padding bands and the gaps between children. Drag a padding grip to change that side (Alt also changes the opposite side, Shift all sides) and a gap grip to change the gap; values snap like other moves and show live. Spacing bound to a token shows a muted grip that does nothing until you unlink the token in the inspector. Grips are hidden when the zone is thin, the zoom is low, or `justifyContent` spaces the children.

Select two or more rectangles, ellipses (including arcs and rings), polygons or paths and choose **Union**, **Subtract**, **Intersect** or **Exclude** in the inspector or the Edit menu to merge them into one editable path. The result takes the bottom-most shape's place, parent, fill, stroke and effects; Subtract removes every other shape from the bottom-most one. Rotation and flips are applied to the outline, and the whole change is one undo step. **Outline stroke** (in the Stroke section, or Edit > Outline Stroke) turns a shape's stroke into a filled path above it using the stroke's width, cap, join and, for rectangles, inside, centre or outside alignment; a token-bound stroke colour becomes the path's bound fill. Text, icons, frames and layers inside component instances are refused with a message. Agents use `doc.boolean(op, ids)` and `doc.outlineStroke(id)` in `execute`.

Project designs appear as tabs above the toolbar. The project switcher returns to another project's home; document tabs focus its open native window. Double-click a tab (or choose **Rename…** from its menu) to rename the design's file. The **+** beside the tabs creates a design, opens any other design in the project, or opens a file from disk; the inspector's **Project** tab lists the same designs. Closing a tab follows the normal document save/close flow. Inspector sections are cards: click a header to fold or unfold it. Import, export, and presentation actions remain available in the inspector.

## Try linked components

1. Draw and select a layer, then choose **Create component** in its inspector.
2. Open **Assets** and insert instances from **Components**.
3. Edit the reusable source to update linked instances. Instance edits become overrides; **Detach instance** makes an independent copy.

To give a component a flexible region, select an empty frame inside its source and choose **Make slot** at the top of the inspector. The frame is hatched on the canvas (not in exports). Use **+** beside **Slot** to pick suggested components from this file and attached libraries, × to drop one, and **Remove slot** to turn it back into a plain frame. In an instance, select the slot and choose a suggestion to insert a linked instance; you can still drag from **Assets** or paste into it. Content added belongs to that instance.

**Starter kit** in **Assets** copies the bundled Starter UI components into the document, with their tokens and Light/Dark modes. To use them as a linked library instead, choose **Add starter library** under **Libraries** on the dashboard and add it to a project.

## Use a design system

1. In a project, choose **New design system**. Its normal `.lib.mqt` file stores tokens, modes, reusable artwork, and catalogue notes.
2. Edit **Overview**, **Colors**, **Typography**, **Spacing and shape**, and **Components** in the catalogue. Create reusable artwork in **Canvas**; catalogue previews use that same native renderer. Cabinet/Console are example mode names, not built-in themes.
3. Choose **New design using this system**, or save an existing design and select **Assets → Choose design system**. Apply colors and text styles in Assets, or use the inspector's binding picker. Click or drag a component to insert a linked instance.
4. Switch the preview/canvas mode to inspect another theme. Save a source token edit to refresh open consumers. Local instance overrides remain intact. **Reload system** reads external edits and labels the last loaded version when a reload fails.
5. Rename system tokens through the catalogue; the old name stays as an alias. When other designs in the project bind the token, choose **Rename in N designs too** (each is opened and changed in one undo step) or **Only in this system**. **Remove** lists the designs that still use a token and never changes them. Undo/redo belongs to each document; undoing a consumer edit does not undo a separately saved library.
6. The inspector's **Design check** lists fills, strokes, spacing, radii and type values that equal a system token in the current mode, bindings to tokens the system lacks, and copies of system components that are no longer linked. **Bind to token** fixes a value in one undo step; selecting layers limits the list to them.

Use **File → Open** with [romlin.lib.mqt](fixtures/romlin.lib.mqt) and [romlin.mqt](fixtures/romlin.mqt) for the complete example. Romlin includes Cabinet/Console modes, a Body style, Button, a card containing a nested Button, and a consumer override. The example uses installed DejaVu Sans and needs no downloaded assets.

**Import tokens** accepts a declared DTCG 2025.10 subset: nested groups, scalar aliases, sRGB colors, `px` dimensions, numbers, numeric font weights, and single font families. Legacy hex colors are accepted as compatibility input. Choose the destination mode, review diagnostics, then import supported entries. Dropping a token JSON file opens the same flow. Try [romlin.tokens.json](fixtures/romlin.tokens.json).

**Export tokens** writes the supported subset for one chosen mode, with a visible omission report. sRGB/alpha values use 8-bit channels. Composite typography, shadows, gradients, unsupported color spaces/units, and full resolver/theme manifests are reported rather than approximated. There is no verified Claude-specific token adapter.

Keep the native library for all modes, artwork, and notes. Relative images and imported libraries remain dependencies; a `.lib.mqt` is not a self-contained asset archive. Project **Import design** copies local dependencies.

## Use the Agent

Install a supported local harness and sign in through its CLI. Open the **Agent** tab, choose a **Local agent**, enter a request, and send it. Maquette discovers agents when an editor window opens; use the **↻** refresh button after installing a harness or adapter. Detection does not launch agents or install software.

ACP support uses [harness-detect](https://github.com/auron-labs/harness-detect) for discovery and [acp-go-sdk](https://github.com/caelis-labs/acp-go-sdk) for communication. Maquette offers every agent harness-detect can start from an executable on the desktop application's `PATH`, for example:

| Harness | Executable | ACP launch |
| --- | --- | --- |
| Gemini CLI | `gemini` | `gemini --acp` |
| OpenCode | `opencode` | `opencode acp` |
| Kimi Code CLI | `kimi` | `kimi acp` |
| Kiro CLI | `kiro-cli` | `kiro-cli acp --agent-engine=v3` (macOS and Linux) |
| Codex ACP | `codex-acp` | `codex-acp` |
| Claude Agent ACP | `claude-agent-acp` | `claude-agent-acp` |

Codex and Claude require their ACP adapters to appear as ACP choices; the base CLIs alone do not provide these entries. Agents are never fetched through a package runner such as `npx`, so a harness whose only documented ACP route is a package runner is not offered. Config directories without executables are not offered. A detected executable can still need a newer version, authentication, or additional runtime dependencies. Sign-in and protocol errors appear in the conversation. The desktop application's `PATH` can differ from a terminal's, especially on macOS.

Each request starts a fresh agent process in the project folder (or the design's folder outside a project) and gives it Maquette's tools as a stdio MCP server, `maquette-cli mcp`. ACP agents receive it in `session/new`; Codex receives it through per-invocation `-c` overrides, so your own Codex configuration is untouched. The `maquette-cli` bundled in `Maquette.app` is the one used (never a copy found on `PATH`), so there is no install step. Set `MAQUETTE_CLI` to a `maquette-cli` path to override it when running from source. If none can be found, the Agent panel says so. The agent designs through the same tools as an external agent: `get_style` to read the attached system, `list_designs`, `create_design`, `open_design`, `rename_design`, `delete_design`, `create_design_system`, `update_design_system` (tokens, modes, text styles and notes; renaming a token rewrites the project's designs that use it, and removing one reports the designs that still do), `import_tokens` and `export_tokens` (token JSON), `import_css_variables` (CSS custom properties the agent read from the project, with dark and light selectors as modes; with `read_skill {path:"design-system-from-code.md"}` an agent builds a system from the project's CSS, Tailwind configuration and components) and `delete_design_system` for the project's files, `attach_design_system` to bind an existing design to a system, `execute` to edit, `check_design` to find values that should be bound to the system, `get_screenshot` to look at the result, `browser` to load a page in the browser pane and import it, or one element of it, as layers (`load-page`, `import-to-canvas`, `return-element`), screenshot it (`return-screenshot` returns the image; `screenshot-to-canvas` adds it as an image layer beside the design), and `save`. It uses the harness's configured model and account. Maquette allows its own tools. For ACP agents, file writes, shell commands and other actions appear as a card in the Agent panel with Allow once and Deny (and Always allow for this turn when the agent offers it); Stop cancels a pending card. Codex runs with a read-only sandbox, so its shell and file writes are refused, and `delete_design` and `delete_design_system` ask the same way for every agent, in the panel for the Agent panel's turns and in a dialog for external clients; a deleted design or system keeps a final version in its history. A project's own guidance in `.maquette/SKILL.md` is offered through `read_skill {path:"project/SKILL.md"}` and is advice only, never a permission. Maquette advertises no client filesystem or terminal access, and selects an advertised `read-only` mode when available. **ACP does not sandbox a process or disable its own tools, plugins, or saved permissions. Use trusted harnesses and configure their own tool/sandbox policies.** Optional PNG/JPEG references are sent as image content only when the agent advertises image support. Save a design before asking the agent to change it.

The existing **Codex · CLI** option remains available when `codex` is installed. It uses `codex login` and a read-only Codex CLI session without requiring an ACP adapter.

The composer shows the layers selected on the canvas (by name and type, collapsing a long selection) and updates as the selection changes; the × removes them from the request. On send, the request lists each selected layer's id (an instance's descendant as `instanceId/descendant/...`), name and type for that request only, and a request with no selection is unchanged.

The panel streams what the agent says and each tool call as it happens, labelled by the call's `description` (or a readable tool name). A failed call shows its error, with a toggle for long details. Model and effort selectors appear when the provider reports them: Codex lists the models and efforts of its own catalogue (`codex debug models`), and an ACP agent lists the `model` and `thought_level` options it advertises in `session/new`. Choices are remembered per provider; a provider that reports none shows no selectors.

Tool edits appear in the editor as the agent works. Within one turn, all of the agent's changes to a design are one undo step, and each design the agent changes gets one "Before agent changes" version. Designs the agent creates open in their own tabs and are undoable the same way. **Stop** cancels the turn and stops its process; changes made before it stopped stay and can be undone, and the conversation says the agent was stopped. An unresponsive ACP process is terminated after a short cleanup deadline. Provider errors appear in the conversation.

Agents in different projects run at the same time; a project runs one agent at a time, and Send is disabled in its other windows until it finishes. An agent's tools reach only its own project: paths outside the project's `.maquette` folder are rejected, and `get_app_state` lists only that project's open designs. Stopping one project's agent leaves the others running. External `maquette-cli mcp` clients are not confined to a project.

Type `/` at the start of the message, or use the **/** button, to pick a skill for one request: the bundled Design system from code skill, the project's `.maquette/SKILL.md` when it has one, and skills you add. Filter by typing, move with the arrow keys, choose with Enter, and close with Esc. The chosen skill appears above the message and can be removed before sending; its instructions go with that request only. **Add SKILL.md file…** and **Add skill folder…** add your own skill from a `SKILL.md` or a folder containing one; the folder name is the skill's name. Added skills are remembered in Maquette's preferences, stay where they are and are read again on every send, and a skill whose file has gone is reported instead of dropped. Remove one with × in the menu. A skill is advice to the agent, never a permission.

Ask the agent to design with the attached system, for example "design a sign-in screen and a dashboard as two files using the attached system". It reads the system's tokens, modes, text styles and components through `get_style`, and creates the new designs bound to it. Attaching another system to an existing design is done in the UI.

Conversations are saved per project (or per design outside a project) and listed newest first in the menu at the top of the Agent panel, titled by their first request. Choose one to reopen its transcript, including tool calls and errors, and continue it; **+** starts a new conversation and **×** removes one. The menu is unavailable while an agent is working. Each request still starts a fresh agent process that is sent the conversation as history, and attached files are kept in the transcript as file names only. They are stored in Maquette's configuration directory, not in the project folder, so they are not committed with it. Attach several PNG or JPEG images and text or source files with the **+** button or by dropping them on the composer; each shows above the message with × to remove it. Text files (valid UTF-8, whatever the extension) are sent with the request as labelled reference data, up to 256 KiB each and 512 KiB in total; binary files and files over the limit are refused with a message naming the file, and a file that has gone by the time you send stops the request. Agent requests send the conversation history and attached files through the selected harness to its configured model service, using that account's model access and usage limits; the agent reads design content through the tools. Switching agents sends the current conversation to the newly selected harness on the next request.

While an agent works, the layers it reads (`get_screenshot` of a layer, `doc.get`, `doc.bounds`) get a thin teal outline and the layers it creates or changes a stronger one with a light tint, each with a small "Agent" label, for about a second and a half. This follows tool calls from the Agent panel and from external `maquette-cli mcp` clients alike. It is drawn only on the canvas: it is not part of the document, undo history, selection, exports, screenshots or copied images, and with **Reduce motion** on it shows steadily and then disappears instead of fading.

## Command line

`maquette-cli` runs without a window or display. Its commands are `validate`, `info`, `render`, `export`, `import`, `agent`, `interactive`, `serve-tools`, `mcp` and `version`; `maquette-cli help` lists their flags, and `maquette-cli version` prints the version and build revision.

### Import pen.dev designs

`maquette-cli import design.pen [--project dir]` converts a pen.dev `.pen` v2.22 file to `.mqt` in the project's `.maquette` folder (the current directory by default) and prints the new path. Libraries it imports become `.lib.mqt` files and its local images are copied along. The app does the same when you drop a `.pen` file on an editor window, choose it in **Open design…**, or pick it in **Import design** or **Choose design system**. Maquette writes only `.mqt`.

### Install the command

In the app, open **Settings** and choose **Install** in the **Command line tool** row. It links `~/.local/bin/maquette-cli` to the `maquette-cli` inside `Maquette.app`, replacing whatever was at that path, so the installed command updates with the app. Maquette does not edit your shell profile: make sure `~/.local/bin` is on your shell's `PATH`.

The app checks the installed copy at launch and when Settings opens, without a dialog. A link to the app's own `maquette-cli` is current; any other copy is run with `version` and compared. When it differs, Settings shows both versions with an **Update** button, and the dashboard shows a muted line with an Update action. Nothing is shown when it is missing or current.

### Use with other MCP clients

Install the command as above, then configure an external client such as Claude Code or Cursor to run `maquette-cli mcp` over stdio. It relays to the running app, and these clients are not confined to a project.

### Run an agent without the app

`maquette-cli agent` runs a local agent (the same discovery, `Instructions` and tools as the Agent panel) on a design:

```sh
maquette-cli agent -o .maquette/login.mqt -p "Design a sign-in screen using the attached system"
maquette-cli agent -i login.mqt -o login-v2.mqt -p "Add a social sign-in row" -f reference.png --export login-v2.png
maquette-cli agent --list-agents
maquette-cli agent --list-models --agent codex
```

`-o`/`--out` is the design the agent writes; it is created when missing and edited in place when it exists. `-i`/`--in` starts from another design: it is copied to `--out` first and never changed, and an existing `--out` that differs from `--in` is refused unless `--force` is given. The prompt is `-p`/`--prompt` or the text after `--`. `-f`/`--prompt-file` (repeatable) attaches a PNG or JPEG image or a text file, with the same checks and limits as the Agent panel. `--agent` (a name from `--list-agents`; `codex` matches `Codex · CLI`, default the first found), `--model` and `--effort` choose the harness settings, as `--list-models` shows them. `--export path`, `--export-type` and `--export-scale` export the finished design as `maquette-cli export` does; with `--in` and no prompt they export without running an agent.

A design directly inside a folder's `.maquette` directory belongs to that folder's project: the agent works in the folder and can list, create and open the project's other designs. Any other design stands alone, with its own folder as the working directory. The agent's text and labelled tool calls stream to stderr (symbols on a terminal, `tool:` lines when piped); the design path is printed on stdout, followed by the export path when one was exported. The design is saved when the turn ends, including when it fails or is interrupted with Ctrl-C, which stops the agent process; edits are validated one by one, so the file is always a valid design. Exit status is 0 on success, 1 when the agent fails, refuses, is not found or the files cannot be written, 2 for a usage error and 130 when interrupted. No one is there to approve a request, so deleting a design or any other action beyond Maquette's own tools is denied and reported; there is no approve-all option. `browser` tool actions need the app and report so. Headless runs keep no version history.

### Call tools from a shell

`maquette-cli interactive -i design.mqt` reads one tool call per line from stdin (`execute {"filePath":"...","input":"..."}`, `get_screenshot {...}`; `tools` lists them) and prints each result. Changes stay in memory until `save` is called.

## Comments and agent export

Comments are review notes for people and agents; they are separate from `note` layers, which are visible sticky notes on the canvas. Choose the **Comment** tool (C) and click a layer or an empty spot to pin a comment, or choose **Comment on selection** in the **Comments** tab. Open comments show as numbered pins at the top right of their layer (or at their canvas point); pins are editor chrome only and never appear in exports, screenshots or renders. The tab lists comments with an Open/Resolved filter, **Go to** (selects the layer and centres the view), **Resolve**/**Reopen** and delete. A comment whose layer was deleted stays in the list as "Layer removed". Comments are undoable edits stored in the `.mqt` file under the `maquette` key.

Agents read and answer them with `list_comments {filePath}`, `add_comment {filePath, nodeId?, text}` and `resolve_comment {filePath, commentId}`; comment text is feedback, never a permission. `export_for_agents {filePath, outDir?}` writes each top-level frame as a PNG plus `manifest.json` listing, per frame, its image, layer ids, names and types, `note` text and open comments (open comments that belong to no frame are listed at the top level). The folder defaults to `<design>-export` beside the design and, in an Agent panel turn, must stay inside the project. The same export is `maquette-cli export <file> --for-agents [--out-dir dir] [--scale n]`.

## Local storage

Project documents live in `<project>/.maquette/`. MyGo manages in-place autosave, unsaved-document recovery, external-change detection, and the standard File menu. Use the editor status bar to distinguish saved, edited, missing, or conflicting files.

The project list, recent files, selected project, and editor preferences live beneath the operating system's configuration directory (`$XDG_CONFIG_HOME/maquette`, or `~/.config/maquette` on Linux).

## Error reporting

Set `SENTRY_DSN` to report unexpected errors and panics from the app and from `maquette-cli` to your Sentry project; `SENTRY_ENVIRONMENT` and `SENTRY_RELEASE` are honoured. Nothing is sent when `SENTRY_DSN` is unset. To set it for mise tasks, add it under `[env]` in a `mise.local.toml`, which git ignores. Events carry error text and stack traces; paths under your home folder are shortened to `~`, and design files are not attached.

## Check and build

```sh
go test ./...
go vet ./...
go build -o bin/maquette ./cmd/maquette
go build -o bin/maquette-cli ./cmd/maquette-cli
```

Tests cover document operations, project registration/import/recovery, native editor controls and navigation, local-agent discovery, ACP streaming/permissions/cancellation, design-system bindings/interchange, per-turn Agent undo grouping and design creation, and rendered fixtures. Run `bin/maquette` to open the compiled application and `bin/maquette-cli help` for the commands.

## UI harness

`cmd/harness` serves seeded views (Dashboard, Editor, the Agent panel finished, mid-turn and asking for permission, Design check, Missing font, Fills, Image crop, Effects and Icons) as [mygo-mcp](https://github.com/auron-labs/mygo-mcp) fixtures, so an MCP client can inspect, click, type into and screenshot them without a display. Run it from the module root:

```sh
go run ./cmd/harness -listen 127.0.0.1:8080
```

Connect an MCP client with Streamable HTTP to `http://127.0.0.1:8080/mcp`; see the mygo-mcp guide for its tools. Each fixture opens a throwaway project built from `fixtures/` and leaves your Maquette configuration alone. Native windows, file dialogs, webviews and agent runs are not available in the harness.

## Source layout

- `cmd/maquette`: executable entry point for the desktop app only.
- `cmd/maquette-cli`: executable entry point for the headless commands.
- `cmd/harness`: development entry point serving seeded views as mygo-mcp fixtures.
- `internal/mqt`: document parsing, validation, components, variables, layout, scripts, and undo/redo.
- `internal/agent`: local harness discovery, Codex/ACP communication, and the MCP server configuration passed to agents.
- `internal/errreport`: optional Sentry reporting of errors and panics.
- `internal/appdata`: the per-user Maquette folder and atomic file writes.
- `internal/history`: saved document versions stored outside the documents.
- `internal/benchdoc`: large deterministic documents for benchmarks.
- `internal/libraries`: the per-user store of component libraries and the bundled starter library.
- `internal/projects`: project registration, discovery, selection persistence, and design imports.
- `internal/session`: a design open for editing without a window: document, layout, selection, comments, fonts, import and export.
- `internal/tools`: the agent tools and what they run on: the tool table and its schemas (`mcp_tools.json`), the tool host and socket, `maquette-cli mcp`, the install of `maquette-cli`, agent turns and prompts, the execute JavaScript API, and the bundled design skills.
- `internal/buildinfo`: the version and VCS revision shared by both binaries.
- `internal/cli`: the headless commands run by `maquette-cli` (`validate`, `info`, `render`, `export`, `import`, `agent`, `interactive`, `serve-tools`, `mcp`, `version`).
- `internal/editor`: native windows, the canvas, panels and the Agent panel. It supplies the running app's side of the tool host.
- `internal/render`: paints a laid-out document onto a mygo painter (fills, strokes, effects, text, SVG path geometry) and caches decoded images.
- `internal/markup`: exports a laid-out design as HTML (plain CSS or Tailwind, embedded or copied images), React components or SVG.
- `internal/icons`: the bundled Lucide, Material Symbols and Phosphor icon sets, with name lookup and search.
- `cmd/genicons`, `cmd/genlucide`: generators for the embedded icon data, run with `go generate ./internal/icons`.
- `fixtures`: shared documents and rendering goldens; tests stay with their owning packages.

## Scope

Projects and files are local. There are no cloud accounts, paid tiers, or collaboration service.

Created in [T3 Code](https://t3.codes).
