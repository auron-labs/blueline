# Command line

`blueline-cli` runs Blueline's headless commands. It needs no window or display and never opens one.

It is installed with the desktop app. To run it from a terminal, see [Install the command](#install-the-command). The desktop app itself reads no command-line arguments.

An unknown command or flag, or a missing argument, prints the problem and exits with status 2. To run it from a source checkout, see [Development](development.md#build-and-run).

## Configuration

Any flag can take its default from the environment or a config file. A flag is named by its command and name: `serve --port` is the variable `BLUELINE_SERVE_PORT`, or `port` under `serve` in the file, and `daemon run --host` is `BLUELINE_DAEMON_RUN_HOST` or `host` under `run` under `daemon`. A flag on the command line wins over the environment, which wins over the file.

The file is `config.yaml`, `config.toml` or `config.json` in Blueline's app data folder, or the file named by `--config`:

```yaml
serve:
  host: 0.0.0.0
  port: 7430
agent:
  agent: codex
```

## Commands

| Command | What it does |
| --- | --- |
| `validate <file.ble>` | Checks the schema and references. |
| `repair <dir-or-file>... [--dry-run]` | Fixes files that fail to load because of unescaped quotes in strings. See [Repair a design](#repair-a-design). |
| `info <file.ble>` | Prints document statistics. |
| `render <file.ble> -o out.png` | Rasterises the document. |
| `export <file.ble> ...` | Exports to an image, PDF, SVG or HTML. See [Export](#export). |
| `import <file.pen> [--project dir]` | Imports a pen.dev design. See [Import pen.dev designs](#import-pendev-designs). |
| `merge --output-name name <design>... [--delete-merged] [--project dir]` | Combines designs into a new one. See [Merge designs](#merge-designs). |
| `status [--project dir] [--json] [--check]` | Reports which designs are implemented in code and what drifted. See [Check implementation status](#check-implementation-status). |
| `diff <rev> [<rev>] [--out dir] [--project dir]` | Shows how designs differ between git revisions, as before and after pictures. See [Compare designs between revisions](#compare-designs-between-revisions). |
| `agent ...` | Runs a local agent on a design. See [Run an agent without the app](#run-an-agent-without-the-app). |
| `eval --briefs file --out dir ...` | Runs a set of briefs through a local agent and measures how alike the results look. See [Measure agent output](#measure-agent-output). |
| `eval compare <dirA> <dirB>` | Prints two eval summaries side by side. |
| `eval measure <dir>` | Measures an eval's runs again with this build's checks. |
| `exec <file.ble> <script.js\|script.ts\|->` | Runs an `execute` snippet on a design and saves it. See [Run a script](#run-a-script). |
| `interactive -i <file.ble>` | Calls tools by name from a line-based shell. See [Call tools from a shell](#call-tools-from-a-shell). |
| `mcp [--project dir]` | Runs a stdio MCP server for the running app, or through the background process when the app is not running. See [Use with other MCP clients](#use-with-other-mcp-clients). |
| `mcp install [--project dir]` | Adds the MCP server to the project's `.mcp.json`. See [Use with other MCP clients](#use-with-other-mcp-clients). |
| `daemon start [--serve [--host host] [--port port]]` | Makes sure the app or the background process is running tool calls, starting the background process if not. With `--serve` it starts it serving the editor to web browsers, taking over from a running one. See [Use Blueline in a browser](#use-blueline-in-a-browser). |
| `daemon stop` | Saves designs with unsaved edits and stops the background process. Does nothing when the app runs tool calls or when nothing runs. |
| `daemon status` | Prints who runs tool calls (`app`, `daemon` or `nobody`), with its process id and build, and the web UI address when it is serving. |
| `daemon run [--serve [--host host] [--port port]]` | Runs the background process in the foreground. Calls start it for you, so you rarely need this. With `--serve` it also serves the editor to web browsers. See [Use Blueline in a browser](#use-blueline-in-a-browser). |
| `serve [--host host] [--port port]` | The same as `daemon run --serve`. |
| `extension key [--new]` | Prints the pairing key for the [browser extension](browser.md#send-a-page-from-your-browser), creating it when missing. `--new` replaces it, so the old key stops working. |

`blueline-cli help` lists the commands, and `blueline-cli help <command>` shows a command's arguments and flags. `blueline-cli --version` prints the version and build revision. `blueline-cli completion <shell>` prints shell completions for bash, zsh, fish or PowerShell.

## Install the command

1. In the app, open **Settings**.
2. In the **Command line tool** row, choose **Install**.

This links `~/.local/bin/blueline-cli` to the `blueline-cli` inside `Blueline.app`, replacing whatever was at that path. The installed command then updates with the app.

Blueline does not edit your shell profile. Make sure `~/.local/bin` is on your shell's `PATH`.

The app checks the installed copy at launch and when Settings opens, without a dialog. A link to the app's own `blueline-cli` is current. Any other copy is run with `version` and compared. When it differs, Settings shows both versions with an **Update** button, and Home shows a muted line with an Update action. Nothing is shown when the command is missing or current.

## Repair a design

```sh
blueline-cli repair <dir-or-file>... [--dry-run]
```

Fixes `.ble` and `.lib.ble` files that fail to open with an error such as `invalid character 'c' after object key:value pair` because a string holds unescaped double quotes, for example `"content":"Edit route "coder""`. Give it files, folders, or both. For a project folder or its `.blueline` folder, the `.ble` and `.lib.ble` files at any depth in `.blueline` are checked; for any other folder, only those directly in it. A file that is not a `.ble` file is skipped, so `blueline-cli repair *` works. Files that already load are skipped.

Inside a string, a `"` ends the string only when the next character that is not whitespace or a comment is `,`, `}`, `]` or `:`; any other `"` is escaped as `\"`. Escapes already present are kept. A string that holds a quote followed by a comma, such as `"say "hi", ok"`, cannot be told apart from the end of the string, so such a file stays unrepaired.

A fix is kept only when the result loads and validates. Truncated files, wrong versions and every other problem are left untouched and reported with the reason. For each file the command prints what was wrong with its line and column, the number of quotes escaped, and the start of each changed string with its line.

- `--dry-run` reports what would change and writes nothing.
- Before writing, the command takes the project's lock and stops with a message when the app or another session has the project open.
- The original is first copied to `<file>.bak-<timestamp>` beside it. The project does not list backups as designs.
- It exits with status 1 when a file could not be repaired, like `validate` does for an invalid file.

## Import pen.dev designs

```sh
blueline-cli import design.pen [--project dir]
```

This converts a pen.dev `.pen` v2.22 file to `.ble` in the project's `.blueline` folder and prints the new path. The project is the git repository holding the current directory (the main worktree's folder in a linked worktree), else the nearest parent folder with a `.blueline` folder, else the current directory. `--project` names the project instead.

- Libraries it imports become `.lib.ble` files.
- Its local images are copied along.
- Blueline writes only `.ble`.

The app does the same when you drop a `.pen` file on an editor window, choose it in **Open design…**, or pick it in **Import design** or **Choose design system**.

## Merge designs

```sh
blueline-cli merge --output-name "Checkout" Cart Payment Receipt [--delete-merged] [--project dir]
```

This combines two or more designs from the project's `.blueline` folder into `Checkout.ble`, tidies its canvas as **Tidy canvas** does in the app, and prints the new path. Name each design by its path inside `.blueline`, with or without `.ble`. It is an error if the new design already exists. The project is chosen as for `import`.

- The design system is that of the first design that has one. Layers from designs using another system move to its token or component of the same name; the rest keep using their own, and a note says which.
- Layers, variables and comments whose ids or names are already taken are renamed, and everything that refers to them follows.
- `--delete-merged` deletes the merged designs, keeping a last version of each in its history, and moves their [implementation](implementation.md) links to the new design. It is refused while the project is [open elsewhere](#one-place-per-project).

## Check implementation status

```sh
blueline-cli status [--project dir] [--json] [--check]
```

For a project that [tracks implementation](implementation.md), prints every design's links that are not in sync, with what changed behind each (the code files with lines added and removed, how many layers changed in the design, or for a design system's tokens how many values changed or differ from the code), the screens and components that have no link, the code in the project's interface folders that no link names, and a count of each. It reads the files on disk, so unsaved edits in the app are not included. The project is chosen as for `import`. A project that does not track implementation is an error.

- In a linked git worktree it compares that worktree's code with the main worktree's designs, unless you pass `--project`.
- `--json` prints the report as the `get_implementation_status` tool returns it.
- `--check` exits with status 1 when any link is not in sync. Screens and components without a link, and code with no design, do not fail it.

## Compare designs between revisions

```sh
blueline-cli diff <rev> [<rev>] [--out dir] [--project dir]
```

This compares the designs, design systems and art files in the project's `.blueline` folder at two git revisions. With one revision it compares that revision with the working tree, uncommitted and untracked designs included.

```sh
blueline-cli diff HEAD
blueline-cli diff main my-branch --out design-diff
```

It writes `index.html` into the `--out` folder, or into a new folder in the temporary folder, prints a line for each file that differs and then the page's path. The page lists each file that was added, removed or changed, and under it each screen (top-level frame) that was added, removed or changed, with its picture before and after. The pictures are part of the page, so you can move or share it on its own.

| What | Counts as changed when |
| --- | --- |
| Screen | Its layers or their properties differ, as [implementation tracking](implementation.md) compares them (layer names and the screen's place on the canvas do not count), or its picture differs, as after a change to a token, component, image or font it uses. A screen whose layers differ but whose pictures are identical is marked "looks the same". Screens are matched by layer id. |
| File | Its content differs, or one of its screens does. A design system change therefore shows on the system's file and on each design whose screens it alters. A file can be listed with no screens, for example after an edit to comments or to a token that no screen shows. |

- Screens are drawn at 1x.
- A revision is read as git would check it out: its `.blueline` folders and the designs, images and fonts elsewhere in the repository. A file a design names outside the repository is read as it is now.
- The project is chosen as for `import`, except that in a linked git worktree it is that worktree's revisions and files that are compared.
- It exits with status 0 whether or not anything differs, and with status 1 when a revision or a design cannot be read. The page is still written for the designs that can be.

## Use with other MCP clients

MCP, the Model Context Protocol, lets a tool call Blueline's design tools. To use it from an external client such as Claude Code or Cursor:

1. [Install the command](#install-the-command).
2. Configure the client to run `blueline-cli mcp` over stdio. For clients that read a project's `.mcp.json`, such as Claude Code, run `blueline-cli mcp install` in the project folder, or pass `--project dir`. Inside a git repository it writes the `.mcp.json` at the repository root (the main worktree's folder for a linked worktree), wherever in the repository you run it. It adds a `blueline` server to the file, creating it when missing, and leaves the other servers alone. If a `blueline` server is already there, it changes nothing.

When the Blueline app is running, the command passes each call to it, so edits appear live in the open editor and can be undone there. A client acts on the project it was started in when that project is registered in Blueline, and otherwise on the focused project.

When the app is not running, the command passes each call to a background process that works on the project's files directly, with no window or display. The first call starts it, and every agent shares it, so agents on one project work on the same open designs and see each other's unsaved edits. A `save` by either writes both. The background process exits after 30 minutes without a call, and when the app opens. Its log is `daemon.log` in Blueline's log folder; see [where Blueline keeps its files](install.md#where-blueline-keeps-its-files). The project is the git repository holding the current directory, or the main worktree's folder when the current directory is in a linked worktree. Outside git, it is the nearest parent folder with a `.blueline` folder; if there is none, the client's user is asked for the folder on the first tool call, and a client that cannot ask gets an error. `--project dir` names the project instead.

Designs open when a tool first uses them, and edits are written to the file when the client calls `save`. Unsaved edits are saved when the background process exits. If an open design's file changes meanwhile, because another process or you in the app saved it, the background process reloads it from the file. Edits not yet saved are discarded, and the next call on that design fails once to say so. Edits keep the same version history as in the app, and `rename_design` renames the design file. Anything that needs a decision from you is refused, and `browser` needs the app. State such as `define_helpers` lives in the process that runs the calls, so it is lost when the app opens or the background process exits.

The command follows the app as it opens and quits, so agents keep working without a restart. The tool list is fixed when the command starts, so start it again only to gain or lose `browser`, which is offered when the app is running at that moment.

The available tools are listed in the [tool reference](agent.md#tools). The implementation tracking tools are offered only when the project the client starts in has [turned tracking on](implementation.md).

Clients that support [MCP Apps](https://github.com/modelcontextprotocol/ext-apps), such as T3 Code, show the screens the agent changed when it saves a design. Each is drawn as it is now, so reopening an earlier conversation shows later edits. Nothing is shown for a design system.

## One place per project

A project is worked on in one place at a time: the app, one browser tab connected to [`serve`](#use-blueline-in-a-browser), the background process running agents' tool calls, or `blueline-cli agent`. Opening a design in a project that is open somewhere else is refused with a message naming where, for example "The project shop is open in the Blueline app (process 4120). Close it there, then try again."

- The app holds a project while one of its designs is open and lets go when the last one closes.
- Agents' MCP calls run in whichever of the app, a browser tab or the background process holds the project, so their edits show live in that editor. A call on a project open somewhere it cannot reach is refused.
- The background process holds each project it has run a call on until it exits.
- A process that quits or crashes lets go of its projects at once.

## Use Blueline in a browser

```sh
blueline-cli daemon start --serve [--host 127.0.0.1] [--port 7420]   # in the background
blueline-cli daemon run --serve [--host 127.0.0.1] [--port 7420]     # in the foreground
```

This serves the editor at `http://host:port` from the [background process](#use-with-other-mcp-clients). It works on the projects in your project list, reading and saving their files on the computer running it. Open a project from Home, and switch between open projects in the sidebar as in the app. Add projects in the app first: a browser cannot choose a folder. `blueline-cli serve` is a shorter name for `daemon run --serve`, and `--host` and `--port` need `--serve`.

The serving process runs agents' tool calls in place of the plain background process, and stays until stopped instead of exiting when idle. It takes over from a background process that is already running, which saves and exits first. A call on a project open in a browser tab runs in that tab's editor, so the edit shows there and can be undone. It does not start while the app runs, because the app owns the tool calls: close the app first. When the app opens later, it takes over the tool calls and the web UI stops. `daemon status` prints the web UI address.

| Topic | What happens |
| --- | --- |
| Access | There is no sign-in. Anyone who can reach the address can read and change your projects, so keep the default host, `127.0.0.1`, unless you trust the network. |
| Closing a tab | Its projects are released when the tab closes, or 90 seconds after it stops responding. A tab that lost the server shows that changes can't be saved; reload it. |
| Agent panel | Works as in the app. The agents are the ones installed on the computer running the web UI, and they run there, in the project folder. |
| Not available | Opening or saving files through file dialogs, the browser panel, screen capture and installing `blueline-cli`. |
| Platforms | macOS and Linux. |

Stop it with Ctrl-C, or with `blueline-cli daemon stop` when it runs in the background. Designs agents left unsaved are saved first.

## Run an agent without the app

`blueline-cli agent` runs a local agent on a design. It uses the same discovery, instructions and tools as the [Agent panel](agent.md).

```sh
blueline-cli agent -o .blueline/login.ble -p "Design a sign-in screen using the attached system"
blueline-cli agent -i login.ble -o login-v2.ble -p "Add a social sign-in row" -f reference.png --export login-v2.png
blueline-cli agent --list-agents
blueline-cli agent --list-models --agent codex
```

### Flags

| Flag | Meaning |
| --- | --- |
| `-o`, `--out` | The design the agent writes. Created when missing, edited in place when it exists. |
| `-i`, `--in` | Start from another design. It is copied to `--out` first and never changed. An existing `--out` that differs from `--in` is refused unless `--force` is given. |
| `-p`, `--prompt` | The prompt. You can also put the text after `--`. |
| `-f`, `--prompt-file` | Attach a PNG or JPEG image or a text file. Repeatable. Same checks and limits as the Agent panel. |
| `--agent` | A name from `--list-agents`. `codex` matches `Codex · CLI`. Default: the first one found. |
| `--model`, `--effort` | Harness settings, as `--list-models` shows them. |
| `--list-agents` | List the agents found. |
| `--list-models` | List models and efforts, for `--agent` if given. |
| `--force` | Allow `--out` to replace an existing design that differs from `--in`. |
| `--export path` | Export the finished design as `blueline-cli export` does. |
| `--export-type` | Export format: `png`, `jpeg`, `webp`, `pdf`, `svg` or `html`. |
| `--export-scale` | Export scale. |

With `--in` and no prompt, the design is exported without running an agent.

### Behaviour

| Topic | What happens |
| --- | --- |
| Project | A design inside a folder's `.blueline` directory, at any depth, belongs to that folder's project. The agent works in the folder and can list, create and open the project's other designs. |
| Standalone design | Any other design stands alone, with its own folder as the working directory. |
| Output | The agent's text and labelled tool calls stream to stderr: symbols on a terminal, `tool:` lines when piped. The design path is printed on stdout, followed by the export path when one was exported. |
| Saving | The design is saved when the turn ends, including when it fails or is interrupted with Ctrl-C, which stops the agent process. Edits are validated one by one, so the file is always a valid design. |
| Permissions | No one is there to approve a request. Deleting a design, or any other action beyond Blueline's own tools, is denied and reported. There is no approve-all option. |
| Browser | `browser` tool actions need the app and report so. |
| History | Versions are kept as in the app: before the agent changes a design, and when it is saved. They appear in the app's version list for that design. |

| Exit status | Meaning |
| --- | --- |
| 0 | Success. |
| 1 | The agent fails, refuses or is not found, or the files cannot be written. |
| 2 | Usage error. |
| 130 | Interrupted. |

## Evaluate designs

`blueline-cli eval` runs each brief through a local agent, as `agent` does. Use the same harness, model, briefs, fixture revision and trial count on both builds. Run each build's binary against the same briefs file. Set `model` to the model ID for both runs.

```sh
blueline-cli eval --briefs internal/evalharness/testdata/eval-briefs.json --tags quality --out eval/main --label main --agent codex --model "$model"
blueline-cli eval --briefs internal/evalharness/testdata/eval-briefs.json --tags quality --out eval/next --label next --agent codex --model "$model"
blueline-cli eval review eval/main eval/next --out eval/review
blueline-cli eval compare eval/main eval/next
```

The briefs file is a JSON list of `{"id", "prompt", "tags", "seed"}`. IDs use lowercase letters, digits and hyphens. The optional `seed` is a design path relative to the briefs file. Each trial imports a fresh copy into its project, including the referenced design system and assets. Briefs sharing a `pair:<name>` tag are repeat requests used by the spread report.

`internal/evalharness/testdata/eval-briefs.json` includes ten `quality` briefs covering a desktop incident console, mobile finance, a coffee storefront, native desktop email, a recipe collection, an infrastructure landing page, healthcare scheduling, attached system fidelity, five-screen onboarding, and an existing dashboard redesign. The two seeded tests use the Romlin library screen and Switchboard Routes dashboard fixtures. Use builds that support `seed` on both sides for those tests. Earlier binaries start those briefs from a blank design. Ten briefs are also tagged `daily` for the existing variation checks.

| Flag | Meaning |
| --- | --- |
| `--briefs` | The briefs file. Required. |
| `--out` | A new or empty folder for the results. Required. |
| `--tags` | Run briefs with any of these tags. |
| `--trials` | Runs per brief. Default 1. |
| `--agent`, `--model` | As for `agent`. |
| `--label` | The name to use in the summary. Defaults to the output folder's name. |

### Blind PNG review

Open the path printed by `eval review` in a browser. Give the reviewer the generated `review/` folder, including its PNG subfolders, and keep `answer-key.json` private until they have recorded their preferences. Each brief and trial matched between the two runs gets an independent A/B assignment. The page shows every exported screen and links to the full-size PNGs. For seeded cases, give the reviewer the unchanged starting design as a shared reference.

The rubric covers brief coverage, task clarity, composition, typography, identity and system fidelity, content, coherence across screens, and readiness to ship. Record A, B or tie, a short reason and any blocker for each pair. Reveal the answer key afterwards and tally wins, losses and ties by trial.

Matching uses brief ID and trial number. The command reports unmatched runs and rejects differences in recorded prompts or seed paths when both runs have that metadata. Older eval outputs can be reviewed directly. Verify their brief text and inputs from the original brief file. Give reviewers the original brief alongside pairs with no recorded prompt.

### Measurements and agent activity

Each trial writes a project at `<out>/<id>-<trial>/`.

| File | Contents |
| --- | --- |
| `.blueline/` | The trial's designs. |
| `frames/` | A PNG per exported top-level frame and the export manifests. |
| `agent.log`, `tools.json` | The agent's activity and recorded tool calls. |
| `metrics.json` | Page fills, accent and coverage, font families and fallbacks, type sizes, radii, borders, checker findings and skills read. The `activity` field carries the recorded tool-call count and usage reported by the provider. |

`summary.json` and `summary.md` aggregate the existing measurements, including page-colour bands, accent hue buckets, font families, checker findings and the spread score. A separate activity table reports tool calls and available input and output token counts per trial. A dash denotes unavailable usage. Some providers report context use or cost without distinct input/output totals. Use the counts alongside the human review to assess the cost of changes. Spread and advisories describe the output and are independent of preference.

A run whose agent fails is measured when it has a design. Ctrl-C stops the current run and writes the summary of the runs so far. Use `blueline-cli eval measure <dir>` on older output to recompute measurements with the current checker without running the agent. It preserves recorded activity and can recover legacy tool counts from `tools.json`. Compare the results with `eval compare`.

## Call tools from a shell

```sh
blueline-cli interactive -i design.ble
```

This reads one tool call per line from stdin, such as `execute {"input":"return doc.tree()"}`, and prints each result: text as it is, anything else as one line of JSON. Errors go to stderr. `read_skill` lists the reference files, `read_skill {"path":"execute.md"}` explains `execute`'s `doc` API, and `tools` lists the tool names.

- A tool that takes a `filePath` acts on the design given with `-i` when the payload has none.
- `get_screenshot` writes the PNG to a temporary file and prints its path as `image`, with the image's size and bounds.
- Changes stay in memory until you call `save`. For a design in a project, they stay in the Blueline app, or in its background process when the app is closed, and are saved when it leaves. Any other design is edited in the shell's own memory, and unsaved changes are discarded when the shell exits.

## Run a script

```sh
blueline-cli exec design.ble build.js
blueline-cli exec design.ble build.ts
blueline-cli exec design.ble - < build.js
```

This runs a JavaScript or TypeScript file as one `execute` snippet on the design, with the same `doc` API (see `read_skill {"path":"execute.md"}` in the shell). A design in a project is edited through the Blueline app when it is running, so the edit shows in the editor and can be undone there; with the app closed, the background process makes the edit. When the snippet changes the design, the design is saved. It prints the result as one line of JSON, such as `{"ok":true,"result":"frame-1"}`.

If the snippet fails, the error goes to stderr, nothing is saved, and the exit status is 1.

## Export

`blueline-cli export <file.ble>` writes the design in several forms:

```sh
blueline-cli export design.ble -f png|jpg|webp|pdf|svg|html -o out [--scale n]
blueline-cli export design.ble -f html -o out.html [--html-mode plain|tailwind|react|react-tailwind] [--assets embed|files] [--scaffold single|project]
blueline-cli export design.ble --node a,b -o layers.zip [-f webp]
blueline-cli export design.ble --node a,b -f pdf -o pages.pdf
blueline-cli export design.ble --slides -o slides.pdf
blueline-cli export design.ble --node screen --breakpoint id|--width n -o out.png
blueline-cli export design.ble --for-agents [--out-dir dir] [--scale n]
blueline-cli export design.ble --for-agents --all [--out-dir dir] [--scale n]
```

- `--node a,b` with a zip output writes one file per layer. With `-f pdf` it writes one page per layer.
- `--slides` writes one PDF page per frame.
- `--breakpoint id` shows the screen named by `--node` (or holding it) at that [breakpoint](responsive.md)'s preview size, and `--width n` shows it that wide with the breakpoints that apply there. Use one of them.
- `--for-agents` writes each top-level frame as a PNG plus a `manifest.json`. It cannot be combined with `-f`, `--export-type`, `-o`, `--node`, `--slides`, `--breakpoint`, `--width`, `--html-mode`, `--assets` or `--scaffold`. The scale defaults to 2.
- `--all` is only allowed with `--for-agents`. It exports every design in the file's project, each into `<out-dir>/<design-name>/` with the name in lower case and punctuation turned into hyphens (`My Design.ble` becomes `my-design`). Design systems and designs without frames are skipped. `--out-dir` defaults to `blueline-export` in the project folder.
- The manifest lists, per frame, its image, layer ids, names and types, `note` text and open comments. See [`export_for_agents`](agent.md#tools) for the details.
