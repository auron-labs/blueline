# Command line

`blueline-cli` runs Blueline's headless commands. It needs no window or display and never opens one.

Blueline ships as two programs built from the same code:

- `Blueline.app` (`cmd/blueline`) is the desktop app. It reads no command-line arguments.
- `blueline-cli` (`cmd/blueline-cli`) runs every headless command.

From source, run it with `go run ./cmd/blueline-cli <command>`. An unknown command or flag, or a missing argument, prints the problem and exits with status 2.

## Commands

| Command | What it does |
| --- | --- |
| `validate <file.ble>` | Checks the schema and references. |
| `info <file.ble>` | Prints document statistics. |
| `render <file.ble> -o out.png` | Rasterises the document. |
| `export <file.ble> ...` | Exports to an image, PDF, SVG or HTML. See [Export](#export). |
| `import <file.pen> [--project dir]` | Imports a pen.dev design. See [Import pen.dev designs](#import-pendev-designs). |
| `agent ...` | Runs a local agent on a design. See [Run an agent without the app](#run-an-agent-without-the-app). |
| `exec <file.ble> <script.js\|script.ts\|->` | Runs an `execute` snippet on a design and saves it. See [Run a script](#run-a-script). |
| `interactive -i <file.ble>` | Calls tools by name from a line-based shell. See [Call tools from a shell](#call-tools-from-a-shell). |
| `mcp [--project dir]` | Runs a stdio MCP server for the running app, or for the project's files when the app is not running. See [Use with other MCP clients](#use-with-other-mcp-clients). |
| `mcp install [--project dir]` | Adds the MCP server to the project's `.mcp.json`. See [Use with other MCP clients](#use-with-other-mcp-clients). |
| `version` | Prints the version and build revision. |

`blueline-cli help` lists the commands, and `blueline-cli help <command>` shows a command's arguments and flags. `blueline-cli completion <shell>` prints shell completions for bash, zsh, fish or PowerShell.

## Install the command

1. In the app, open **Settings**.
2. In the **Command line tool** row, choose **Install**.

This links `~/.local/bin/blueline-cli` to the `blueline-cli` inside `Blueline.app`, replacing whatever was at that path. The installed command then updates with the app.

Blueline does not edit your shell profile. Make sure `~/.local/bin` is on your shell's `PATH`.

The app checks the installed copy at launch and when Settings opens, without a dialog. A link to the app's own `blueline-cli` is current. Any other copy is run with `version` and compared. When it differs, Settings shows both versions with an **Update** button, and the dashboard shows a muted line with an Update action. Nothing is shown when the command is missing or current.

## Import pen.dev designs

```sh
blueline-cli import design.pen [--project dir]
```

This converts a pen.dev `.pen` v2.22 file to `.ble` in the project's `.blueline` folder and prints the new path. The project is the git repository holding the current directory (the main worktree's folder in a linked worktree), else the nearest parent folder with a `.blueline` folder, else the current directory. `--project` names the project instead.

- Libraries it imports become `.lib.ble` files.
- Its local images are copied along.
- Blueline writes only `.ble`.

The app does the same when you drop a `.pen` file on an editor window, choose it in **Open design…**, or pick it in **Import design** or **Choose design system**.

## Use with other MCP clients

MCP, the Model Context Protocol, lets a tool call Blueline's design tools. To use it from an external client such as Claude Code or Cursor:

1. [Install the command](#install-the-command).
2. Configure the client to run `blueline-cli mcp` over stdio. For clients that read a project's `.mcp.json`, such as Claude Code, run `blueline-cli mcp install` in the project folder, or pass `--project dir`. It adds a `blueline` server to the file, creating it when missing, and leaves the other servers alone. If a `blueline` server is already there, it changes nothing.

When the Blueline app is running, the command passes each call to it, so edits appear live in the open editor and can be undone there. These clients are not confined to a project.

When the app is not running, the command works on the project's files directly, with no window or display. The project is the git repository holding the current directory, or the main worktree's folder when the current directory is in a linked worktree. Outside git, it is the nearest parent folder with a `.blueline` folder; if there is none, the client's user is asked for the folder on the first tool call, and a client that cannot ask gets an error. `--project dir` names the project instead. Designs open when a tool first uses them, and edits are written to the file when the client calls `save`. If an open design's file changes meanwhile, because another process or you in the app saved it, the command reloads it from the file. Edits not yet saved are discarded, and the next call on that design fails once to say so. Edits keep the same version history as in the app, and `rename_design` renames the design file. Anything that needs a decision from you is refused, and `browser` needs the app. The command picks which of the two it uses when it starts, so start it again after you open or quit the app.

The available tools are listed in the [tool reference](agent.md#tools). The implementation tracking tools are offered only when the project the client starts in has [turned tracking on](implementation.md).

Clients that support [MCP Apps](https://github.com/modelcontextprotocol/ext-apps), such as T3 Code, show `get_screenshot`, `check_design` and `list_comments` results as an interactive view in the conversation. It shows the rendered design, and selecting a finding or comment shows that layer. From the view you can refresh a screenshot, bind suggested tokens, resolve comments, or ask the agent to fix findings or address open comments. Changes still go through the running app, and the client may ask before each one.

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
| Project | A design directly inside a folder's `.blueline` directory belongs to that folder's project. The agent works in the folder and can list, create and open the project's other designs. |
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

## Call tools from a shell

```sh
blueline-cli interactive -i design.ble
```

This reads one tool call per line from stdin, such as `execute {"input":"return doc.tree()"}`, and prints each result: text as it is, anything else as one line of JSON. Errors go to stderr. `read_skill` lists the reference files, `read_skill {"path":"execute.md"}` explains `execute`'s `doc` API, and `tools` lists the tool names.

- A tool that takes a `filePath` acts on the design given with `-i` when the payload has none.
- `get_screenshot` writes the PNG to a temporary file and prints its path as `image`, with the image's size and bounds.
- Changes stay in memory until you call `save`. Unsaved changes are discarded when the shell exits.

## Run a script

```sh
blueline-cli exec design.ble build.js
blueline-cli exec design.ble build.ts
blueline-cli exec design.ble - < build.js
```

This runs a JavaScript or TypeScript file as one `execute` snippet on the design, with the same `doc` API (see `read_skill {"path":"execute.md"}` in the shell). When the snippet changes the design, the design is saved. It prints the result as one line of JSON, such as `{"ok":true,"result":"frame-1"}`.

If the snippet fails, the error goes to stderr, nothing is saved, and the exit status is 1.

## Export

`blueline-cli export <file.ble>` writes the design in several forms:

```sh
blueline-cli export design.ble -f png|jpg|webp|pdf|svg|html -o out [--scale n]
blueline-cli export design.ble -f html -o out.html [--html-mode plain|tailwind|react|react-tailwind] [--assets embed|files] [--scaffold single|project]
blueline-cli export design.ble --node a,b -o layers.zip [-f webp]
blueline-cli export design.ble --node a,b -f pdf -o pages.pdf
blueline-cli export design.ble --slides -o slides.pdf
blueline-cli export design.ble --for-agents [--out-dir dir] [--scale n]
```

- `--node a,b` with a zip output writes one file per layer. With `-f pdf` it writes one page per layer.
- `--slides` writes one PDF page per frame.
- `--for-agents` writes each top-level frame as a PNG plus a `manifest.json`. It cannot be combined with `-f`, `--export-type`, `-o`, `--node`, `--slides`, `--html-mode`, `--assets` or `--scaffold`. The scale defaults to 2.
- The manifest lists, per frame, its image, layer ids, names and types, `note` text and open comments. See [`export_for_agents`](agent.md#tools) for the details.
