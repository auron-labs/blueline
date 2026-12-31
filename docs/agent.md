# The Agent panel

The Agent panel lets you ask an AI agent that runs on your machine to create and change designs. The agent uses the model and account of its own command-line tool. Blueline gives it a set of design tools and shows what it does as it works.

> [!WARNING]
> ACP does not sandbox a process or disable its own tools, plugins or saved permissions. Use trusted harnesses and configure their own tool and sandbox policies.

A harness is an agent command-line tool, such as Gemini CLI or OpenCode. ACP, the Agent Client Protocol, is the standard Blueline uses to talk to it. MCP, the Model Context Protocol, is the standard Blueline uses to give the agent its design tools.

## Set up an agent

1. Install a supported harness and sign in through its command-line tool.
2. Open the **Agent** tab in an editor window.
3. Choose the model button under the message, then pick an **Agent** at the top of the menu.

Blueline looks for agents when an editor window opens, and the button says so until it has finished. After you install a harness or adapter, choose the refresh button beside the agent in the same menu. Detection does not launch agents or install software.

### Supported harnesses

Blueline uses [harness-detect](https://github.com/auron-labs/harness-detect) for discovery and [acp-go-sdk](https://github.com/caelis-labs/acp-go-sdk) for communication. It offers every agent that harness-detect can start from an executable on the desktop application's `PATH`. Examples:

| Harness | Executable | ACP launch |
| --- | --- | --- |
| Gemini CLI | `gemini` | `gemini --acp` |
| OpenCode | `opencode` | `opencode acp` |
| Kimi Code CLI | `kimi` | `kimi acp` |
| Kiro CLI | `kiro-cli` | `kiro-cli acp --agent-engine=v3` (macOS and Linux) |
| Codex ACP | `codex-acp` | `codex-acp` |
| Claude Agent ACP | `claude-agent-acp` | `claude-agent-acp` |

Keep these points in mind:

- Codex and Claude appear as ACP choices only when their ACP adapters are installed. The base command-line tools alone do not provide these entries.
- Agents are never fetched through a package runner such as `npx`. A harness whose only documented ACP route is a package runner is not offered.
- Config directories without executables are not offered.
- A detected executable can still need a newer version, authentication or extra runtime dependencies. Sign-in and protocol errors appear in the conversation.
- The desktop application's `PATH` can differ from a terminal's, especially on macOS.

The **Codex · CLI** option is also available when `codex` is installed. It uses `codex login` and a read-only Codex CLI session, and it does not need an ACP adapter.

## Send a request

1. Save the design you want the agent to change.
2. Type a request in the box at the foot of the panel and send it with Enter (or **Send**). The box grows as you write. Shift+Enter starts a new line; on a bullet (`- `) or numbered (`1.`) line it starts the next item, and on an empty item it ends the list.

For example: "design a sign-in screen and a dashboard as two files using the attached system".

To send an earlier request again, press ↑ on the first line of the message to step back through what you sent, and ↓ to come forward.

Your request and the agent's reply read as a chat: the request on the right, then what the agent says and does on the left as it happens. Everything the agent does between two messages is one line that names its latest action, such as "Editing Home.ble". Open the line to see each call, and open a call to see what it holds: a command's output, a file change as a diff, or a tool's input and result. A line starts closed even when one of its calls failed, and says so. A plan lists its steps and marks the current one; you can fold it to one line. Notices from the agent, such as a retry, a warning or "Context compacted", appear between its messages.

The last line of a running turn says how long the agent has been working, how many sub-agents need you and how many tasks run in the background. It reads "Waiting for you" while the agent waits for your answer.

The conversation follows new messages while you are at its end. Scroll back to stop it moving. A bar above the composer then shows what the agent is doing, its sub-agents, the turn's time and any request that waits for you, and its arrow returns you to the end.

Sub-agents appear together in the order they were started, under a count of those running, needing you, done and failed. Each has a lane with its state and elapsed time; unless it is done, the lane also shows its latest step, the request it is waiting on or its error, and its step count. Open a lane to see the brief the sub-agent was given and its calls. How much a lane shows depends on the agent: Codex reports a sub-agent's brief but not its calls.

When a turn finishes, its work folds to one line, "Worked for 1m 12s", above the agent's answer. Open it to see everything again. Warnings, errors and sub-agents that did not finish stay visible under the line. A turn you stopped, or that failed, stays unfolded and ends by saying so, such as "You stopped after 40s". If a failed call ended the turn, it is open on its error.

Copy a message with the button under it. A request also shows when you sent it, and a reply when it finished, with its tokens and cost when the agent reports them. These stay visible under the latest reply; for other messages, point at the message or move to it with Tab.

A meter beside **Send** shows how full the agent's context is, or the tokens used when the agent doesn't report a context size. Click it for a popover with the context use and the conversation's token and cost totals. What is shown depends on the agent: Claude reports cost and context size, Codex reports tokens only, and ACP agents vary. Nothing is shown for what an agent doesn't report.

### Write while the agent works

You can write and send more messages while the agent works. Each one waits at the end of the conversation with a dashed outline, marked **Queued**, and is sent when the turns before it finish. It takes along the files, skill, references and selected layers it had when you sent it.

- The pencil puts a waiting message back in the box so you can change it. The × removes it.
- If you stop a turn, it fails, or a waiting message cannot be sent, the waiting messages stay, marked **Not sent**, until you choose **Send now** on the first one. It is then sent at once, or after the turn that is running, and the others follow in order.
- You can still send other messages while some are marked **Not sent**. Between turns a new message is sent at once, ahead of them; while the agent works it joins the end of them.
- If you close the design you wrote a waiting message in, it is sent from the design you are viewing. The agent is told which design it was about, but not which layers were selected.
- While the box is empty its button is **Stop**. Once you write something it becomes **Send**. Esc twice stops the turn either way.

Waiting messages belong to their conversation and are not kept when you quit Blueline.

### Choose an agent and model

The button under the message names the model and reasoning level in use. Its menu holds the agent, its models and, for a model that has them, the reasoning levels. Type to search the models, and right-click one to pin it to the top.

Your choices are remembered for each agent. You can change them between turns. An agent that offers no models shows its own name on the button. Codex lists the models and efforts of its own catalogue (`codex debug models`). An ACP agent lists the `model` and `thought_level` options it advertises.

### Select layers for the request

The layers selected on the canvas appear above your message, by name and type; a long selection is shortened. They follow your selection as it changes. The × leaves them out of the request.

When you send, the request lists each selected layer's id, name and type for that request only. A request with no selection is unchanged.

### Attach files

Attach PNG or JPEG images and text or source files with the paperclip button, by dropping them anywhere on the panel, or by pasting them. Each file shows above the message with × to remove it. You can send once every file has finished loading.

- Images are sent as image content only when the agent says it supports images.
- Text files are sent with the request as labelled reference data. They must be valid UTF-8, whatever their extension.
- The limit is 256 KiB per file and 512 KiB in total.
- Binary files and files over the limit are refused with a message naming the file.
- If a file has gone by the time you send, nothing is sent and your message and its files return to the box.

### Reference a file or design

Type `@` in the message to reference something in the project. The list offers the project's designs, then its files, and filters as you type. Move with the arrow keys, choose with Enter or a click, and close with Esc. The choice is written into the message as `@path`.

- A referenced file is sent with the request like an attached file, with the same type and size limits. It is read when you send, so the agent sees its current contents.
- A referenced design is named in the request, and the agent opens it with its tools.
- A reference you delete from the message is not sent.

The list skips hidden folders and `node_modules`. Outside a project it offers the files next to the design.

### Give the agent standing instructions

To send the agent the same extra instructions with every request in a project, right-click the project on Home, choose **Project settings…** and fill in **Additional prompt**. Blueline saves it as `.blueline/PROMPT.md` and removes the file when you clear the field. It can be up to 8 KiB; a longer file stops requests until you shorten it. Unlike `SKILL.md`, which the agent chooses to read, this text is always sent, and like it, it is advice and never a permission.

### Run a design command

A design command asks for one kind of pass over screens that already exist, such as Critique, Polish, Variants or Bolder. Type `/` at the start of the message, or use the **/** button, and choose one; it is written into the message as `/polish`, and you can add what it should cover before sending. With layers selected, the command covers the selection and nothing else.

The menu lists the skills first, then the commands in four groups: **Review**, **Refine**, **Rework** and **Explore**. Typing after the `/` narrows every group and highlights the first match. Move with the arrow keys, choose with Enter and close with Esc. The line under the list says what the highlighted row does.

On the canvas, right-click a layer and choose a command under **Design** to send it for the selection at once. A message you were writing stays in the composer.

The Review commands (Critique, Audit and Smell) report what they find as comments on the layers and change nothing. The others change the design, and every change can be undone.

While a design has no system, or its system has no overview, **Explore directions** asks the agent for three small direction tiles to choose from before it builds anything. Reply with your choice, or right-click a tile and choose **Use this direction**.

### Use a skill

A skill is a set of written instructions for the agent. Type `/` at the start of the message, or use the **/** button, to pick one for a single request.

The list offers:

- the bundled Design system from code and Implement design skills, marked **Bundled**,
- the project's `.blueline/SKILL.md`, when it has one, marked **Project**,
- skills you add, marked **Added**.

The chosen skill appears above the message, and you can remove it before sending. Its instructions go with that request only.

To add your own, choose **+ Add** beside the Skills heading, then **SKILL.md file…** or **Skill folder…**. When nothing matches what you typed, the menu offers both. A folder must contain a `SKILL.md`, and the folder name becomes the skill's name. Added skills:

- are remembered in Blueline's preferences and listed in every project,
- stay where they are and are read again on every send,
- are reported, not dropped, if the file has gone.

Point at an added skill to see the folder it is in, and remove it from the menu with ×. The file is left alone. A skill is advice to the agent, never a permission.

### Design with a design system

To change a design system itself, open it and choose the agent button in the header; the panel opens beside the catalogue.

The top row of the panel names the design system the open design is linked to. Choose it to link one or change it.

Ask the agent to design with the attached system. It reads the system's tokens, modes, text styles and components, and creates new designs bound to them. Attaching a different system to an existing design is done in the interface. See [Design systems](design-systems.md).

### Design for a platform

The agent has reference notes on iOS, Android, desktop apps, MyGo apps and the web. Name the platform in your request, or in the project's `.blueline/SKILL.md`, so it follows that platform's navigation, controls and sizes. When nothing names one, it goes by the project's existing screens and code.

## Conversations

Conversations are saved per project, or per design outside a project. Each is titled by its first request. Choose the title at the top of the Agent panel to list them, newest first.

- Choose one to reopen its transcript, including tool calls and errors, and continue it.
- The pencil button at the end of the top row starts a new conversation.
- **×** removes one.
- You cannot switch conversations while an agent is working.

Each request starts a fresh agent process that is sent the conversation as history. Attached files stay in the transcript as file names only.

Conversations are stored in Blueline's configuration directory, not in the project folder, so they are not committed with the project.

## What the agent can do

The agent designs through the same tools as an external agent. It can:

- read the design system attached to a design;
- list, create, open, rename and delete designs in the project;
- create, update, import tokens into, export tokens from and delete design systems, and attach a system to a design;
- edit a design, check which values should be bound to the system, and look at the result with screenshots;
- load a web page and import it, or one element of it, as layers;
- read and answer comments, and export frames for review;
- save.

It uses the harness's configured model and account. The [tool reference](#tools) lists each tool.

Each request runs in the project folder, or in the design's folder outside a project. The agent receives Blueline's tools from the `blueline-cli` bundled inside `Blueline.app`. There is nothing to install. If none can be found, the Agent panel says so.

## Permissions and safety

Blueline allows its own design tools. Other actions need your approval.

- For ACP agents, file writes, shell commands and other actions appear in the Agent panel as the turn's latest item, marked **Needs you**, with the command or file and the sub-agent that asks. Choose **Allow** or **Deny**. The agent carries on after a denial. **Stop** cancels a pending request.
- **Allow for this turn** lets the turn's later requests of the same kind through without asking. The kinds are running a command, editing, deleting, moving or reading a file, searching files, accessing the web, deleting a design and deleting a design system. Other requests, and ones whose kind is unclear, are asked every time. The allow ends with the turn: Blueline keeps it, and only ever tells the agent to allow the one action.
- An answered request becomes one line in the turn's work, with what was asked for and how long it waited. It folds away with the rest when the turn finishes.
- A request from an agent that offers no one-off allow is declined.
- Codex runs with a read-only sandbox, so its shell and file writes are refused.
- Deleting a design or a design system asks for approval for every agent: in the panel for Agent panel turns, and in a dialog for external clients. A deleted design or system keeps a final version in its history.
- Blueline advertises no client filesystem or terminal access to the agent, and selects an advertised `read-only` mode when one is available.
- A project's `.blueline/SKILL.md` is advice only, never a permission. Comment text is feedback, never a permission.

See the warning at the top of this page: these controls do not replace the agent's own sandbox settings.

## Undo, versions and Stop

Edits appear in the editor as the agent works.

- Within one turn, all of the agent's changes to a design are one undo step.
- Each design the agent changes gets one "Before agent changes" version.
- Designs the agent creates open beside yours, listed in the sidebar, and are undoable the same way.
- **Stop** cancels the turn and stops its process. Changes made before it stopped stay, and you can undo them. The conversation says the agent was stopped.
- An unresponsive ACP process is terminated after a short cleanup deadline.
- Provider errors appear in the conversation.

## Changed designs

The latest reply ends with the designs its turn changed, such as "Changed 2 designs", with the number of screens in each, and marks the one you are looking at with an eye. A screen is a top-level frame or instance of one; the count covers those the agent's `execute` calls wrote to, so other changes, such as to tokens, list the design without a count.

Choose a design to open it, zoomed to fit those screens. Each gets an accent outline just outside its frame and a **Changed** label beside its name, and the canvas says how many are outlined. The outlines are not a selection, and are not part of the document, exports or screenshots. **Clear**, Esc or the next edit to the design removes them.

### Review the changes

**Review 2 changes**, under that list, steps through the top-level layers the turn added, changed or removed, across designs. Each opens its design with the layer laid over how it was before the turn, split by a divider as in **Compare with Before**.

- **Keep** leaves the layer as it is and moves to the next one still to decide.
- **Revert** puts the layer back as it was before the turn, with its breakpoints and metadata, as one undo step. It also discards your own edits to that layer since the turn; undo brings both back.
- The arrows move between changes without deciding. Esc or **Close comparison** leaves the review, and choosing **Review** again continues it.

Reverting works on whole layers, so changes to tokens, text styles or other document settings stay; undo those in the design. The review is offered for the latest reply only, until the next turn finishes, and not after restarting Blueline.

## Run several projects

Agents in different projects run at the same time. A project runs one agent at a time, and **Send** is disabled in its other windows until it finishes.

An agent's tools reach only its own project. Paths outside the project's `.blueline` folder are rejected, and `get_app_state` lists only that project's open designs. Stopping one project's agent leaves the others running.

With the app running, an external `blueline-cli mcp` client acts on the project it was started in when that project is registered in Blueline, and otherwise on the focused project. See [Command line](cli.md#use-with-other-mcp-clients).

## Canvas highlights

While an agent works, Blueline outlines what it touches, each with a small "Agent" label, for about a second and a half:

- layers it reads get a thin teal outline;
- layers it creates or changes get a stronger outline with a light tint.

This follows tool calls from the Agent panel and from external `blueline-cli mcp` clients. The highlight is drawn only on the canvas. It is not part of the document, undo history, selection, exports, screenshots or copied images. With **Reduce motion** on, it shows steadily and then disappears instead of fading.

## What is sent to the model service

Agent requests send the conversation history and attached files through the selected harness to its configured model service. That service uses the account's model access and usage limits. The agent reads design content through the tools.

Switching agents sends the current conversation to the newly selected harness on the next request.

## Tools

This section is for people integrating an agent or an MCP client. The same tools are available to the Agent panel and to external clients through `blueline-cli mcp`.

How they are delivered: ACP agents receive the tools as a stdio MCP server, `blueline-cli mcp`, in `session/new`. Codex receives it through per-invocation `-c` overrides, so your own Codex configuration is untouched. The `blueline-cli` bundled in `Blueline.app` is always the one used, never a copy found on `PATH`. Set `BLUELINE_CLI` to a `blueline-cli` path to override it when running from source.

| Tool | What it does |
| --- | --- |
| `get_style` | Reads the attached design system (all of it, or the parts named in `sections`), or lists and reads the starter looks. |
| `list_designs` | Lists the project's designs, design systems and art files, in any folder of `.blueline`, with their metadata. |
| `create_design` | Creates a design. |
| `open_design` | Opens a design. |
| `rename_design` | Renames a design file. |
| `delete_design` | Deletes a design. Asks for approval. |
| `create_design_system` | Creates a design system, empty or copied from a starter look. |
| `update_design_system` | Changes tokens, modes, text styles and notes. Renaming a token rewrites the project's designs that use it. Removing one reports the designs that still do. Returns only the entries it changed. |
| `delete_design_system` | Deletes a design system. Asks for approval. |
| `attach_design_system` | Binds an existing design to a system. |
| `create_art {name, designSystem?}` | Creates an [art file](art.md) with one empty artboard. |
| `import_svg {filePath, svg \| svgFile, name?, parentId?, x?, y?}` | Adds SVG markup as editable layers and reports what it could not show. In an Agent panel turn, `svgFile` must be inside the project. |
| `place_art {filePath, art, artboard, parentId?, x?, y?, width?, height?}` | Places an artboard in a design as linked artwork. |
| `export_svg {filePath, nodeId, outPath}` | Writes one layer or artboard as SVG and reports what SVG could not hold. In an Agent panel turn, `outPath` must be inside the project. |
| `import_tokens` | Imports token JSON. |
| `export_tokens` | Exports token JSON. |
| `import_css_variables` | Imports CSS custom properties the agent read from the project, with dark and light selectors as modes. |
| `execute` | Edits a design with the JavaScript API. |
| `define_helpers {name, source}` | Defines JavaScript that runs before each later `execute` call in the same agent session. |
| `check_design` | Finds values that should be bound to the system, repeated subtrees that may deserve components, fonts that fell back, placeholder copy, picture slots still to fill, and visual patterns to review in context (marked `advisory`). Keep style choices that serve the design. Values the person chose to keep as is are left out. `nodeIds` limits it to those nodes and their descendants (a section covers its screens). `counts` gives the totals by kind; `findings` lists at most 50, defects first. `bind: true` connects literals to their suggested tokens first. Component conversion remains manual. |
| `get_screenshot` | Returns an image of the design or a layer, or of a [screen at a breakpoint or width](responsive.md). |
| `browser` | Loads a page in the browser pane and works with it. Actions are listed below. |
| `write_project_file {path, content}` | Writes a script (`scripts/**/*.ts`) or data file (`data/**/*.json`) in the project's `.blueline` folder, checks it first and reports the script nodes that use it. |
| `delete_project_file {path}` | Deletes one of those files. |
| `save` | Saves a design. |
| `get_app_state` | Lists the open designs and their metadata. In a project, only that project's. |
| `deal_direction` | Offers optional colour and type prompts for an open visual brief, varied across projects. |
| `read_skill` | Returns the skill's index of reference files, or one of them with `read_skill {path}`, or the project's guidance with `read_skill {path:"project/SKILL.md"}`. |
| `list_libraries` | Lists component libraries in the app-wide store and in the project. |
| `create_library` | Creates a component library in the app-wide store and opens it. |
| `add_library_to_project` | Copies a library from the app-wide store into the project. |
| `use_library` | Lets a design place a project library's components. |
| `stop_using_library` | Removes a library from a design. Refused while the design still uses its components or tokens. |
| `bind_library_tokens` | Binds a project library's tokens to a design system. |
| `get_library_update` | Previews updating a project's library copy, without changing anything. |
| `apply_library_update` | Replaces a project's library copy with the current app-wide revision. |
| `list_comments {filePath}` | Lists a design's comments. |
| `add_comment {filePath, nodeId?, text}` | Adds a comment, optionally on a layer. |
| `resolve_comment {filePath, commentId}` | Resolves a comment. |
| `set_metadata {filePath, nodeId?, metadata}` | Sets entries in a design's metadata, or in one layer's with `nodeId`; a `null` value removes one. A layer's entries record that an agent set them. |
| `find_image {filePath, nodeId, query, orientation?}` | Fills a rectangle or frame with a freely licensed photo from Openverse and keeps its credit with the layer. Only the query is sent. Turn it off with **Settings › Agents › Search for pictures**. |
| `export_for_agents {filePath, outDir?}` | Writes each top-level frame as a PNG plus a `manifest.json`, which lists the credits of found pictures. |
| `mark_implemented {filePath, nodeId, codePaths?}` or `{filePath, items: [{nodeId, codePaths?}]}` | Links a screen or component to the code that implements it; `items` links several nodes of one design in one call, all or none. Only offered when the project tracks [implementation](implementation.md). |
| `get_implementation_status {filePath?}` | Reports each design's links, whether the design or the code changed since, the screens with no link and the code with no design. Only offered when the project tracks implementation. |
| `unlink_implementation {filePath, nodeId}` | Removes a link. Only offered when the project tracks implementation. |
| `ignore_implementation {codePath \| filePath + nodeId, ignored}` | Sets aside code or a screen that is not meant to be tracked. Only offered when the project tracks implementation. |

Notes on specific tools:

- `read_skill {path:"design-system-from-code.md"}` lets an agent build a system from the project's CSS, Tailwind configuration and components, with `import_css_variables`.
- `read_skill {path:"implement.md"}` guides an agent that can edit the project's code through implementing a design in it: reading the system and the screens, mapping them to the code's theme and components, comparing the result with the design, and recording it when the project tracks [implementation](implementation.md).
- `browser` actions: `load-page`, `import-to-canvas`, `return-element`, `return-screenshot` (returns the image) and `screenshot-to-canvas` (adds it as an image layer beside the design and records the page address as the design's `url` metadata). `import-to-canvas` keeps the first 20 items of each long repeated list unless `maxRepeats` says otherwise (`0` keeps all). `browser` needs the app.
- In `execute`, agents merge shapes with `doc.boolean(op, ids)` and outline a stroke with `doc.outlineStroke(id)`. See [Combine shapes](editing.md#combine-shapes).
- While an agent works, `get_screenshot` of a layer, `doc.get` and `doc.bounds` count as reads for the [canvas highlight](#canvas-highlights).
- `export_for_agents` lists, per frame, its image, layer ids, names and types, `note` text and open comments. Open comments that belong to no frame are listed at the top level. The folder defaults to `<design>-export` beside the design and, in an Agent panel turn, must stay inside the project. The command-line form is `blueline-cli export <file> --for-agents`. See [Command line](cli.md#export).
- A request's selection lists a descendant of an instance as `instanceId/descendant/...`.
