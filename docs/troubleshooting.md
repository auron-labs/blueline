# Troubleshooting

## Installing and opening

### macOS says it cannot verify Blueline

Releases are not signed yet. Open **System Settings → Privacy & Security**, scroll to **Security**, and choose **Open Anyway** next to Blueline.

### Windows shows "Windows protected your PC"

Choose **More info**, then **Run anyway**.

### Linux: `install.sh` says WebKitGTK is missing

Blueline needs WebKitGTK, and `install.sh` does not install it. The script prints the command that installs it for your distribution. Run that command, then open Blueline.

### "Blueline's fonts did not load, so text may look different"

Restart the app. If the message stays, install Blueline again.

## Projects and files

### A project shows "Folder not found"

The project's folder was moved, renamed or deleted. Choose the project on Home and locate the folder. To drop it from the list, right-click it and choose **Remove from Home**. This never deletes files.

### "The project … is open in …. Close it there, then try again."

A project is worked on in one place at a time: the app, one browser tab, the background process that runs agents' tool calls, or `blueline-cli agent`. The message names the place and its process. Close the project there. To stop the background process, run `blueline-cli daemon stop`. See [One place per project](cli.md#one-place-per-project).

### A message says the file changed on disk

Another program changed or replaced the design's file, for example a git checkout. Blueline shows the message over the canvas. The design's undo history is cleared when its file changes outside Blueline.

### Missing fonts

A design can use a font that is not installed on your computer:

- **Google Fonts** are downloaded for you and kept in your user cache folder, so you need to be online the first time a font or a new weight is used. Blueline sends Google only the family name and the weights.
- **Any other font** can be kept with the project: select a text layer, open the font list in the inspector and choose **Add font file…** (`.ttf`, `.otf`, `.woff` or `.woff2`). The file is copied to a `fonts` folder next to the design. Share that folder along with the design, and check that the font's licence allows it. A font added to a design system also loads in the designs that use it.

If a font can be found in neither place, Blueline shows a fallback font and lists the missing fonts. Install the font, add its file, or select the layers with **Select layers** and choose **Replace font** in the inspector.

### I need an earlier state of a design

Use undo, or restore a saved version. See [Version history](editing.md#version-history).

## The Agent panel

### No agents are listed

The panel says "No supported local agents found." Blueline offers only agents it can start from an executable on your `PATH`.

1. Install a supported agent tool and sign in through its own command line. See [Supported harnesses](agent.md#supported-harnesses).
2. Check that its command runs in a terminal, for example `gemini --version`.
3. In the Agent panel, open the menu under the message and choose the refresh button.

Codex and Claude need their ACP adapters, `codex-acp` and `claude-agent-acp`. The **Codex · CLI** entry needs only `codex`. An agent that can only be started through a package runner such as `npx` is not offered.

### The agent reports a sign-in or protocol error

The error comes from the agent tool and appears in the conversation. Sign in again with the tool's own command line, or update the tool, then send the request again.

### Send is disabled

**Send** needs a message and an agent, and waits until attached files have finished loading.

A project runs one agent at a time. If it is working in another window of the project, wait for it to finish or choose **Stop** there. In the window where it works you can keep sending: [messages wait their turn](agent.md#write-while-the-agent-works).

### The agent's request to write a file or run a command was refused

Blueline allows its own design tools. Other actions need your approval in the panel, and Codex runs in a read-only sandbox that refuses them. See [Permissions and safety](agent.md#permissions-and-safety).

## The command line

### `blueline-cli: command not found`

Install the command from **Settings**, in the **Command line tool** row. Then make sure `~/.local/bin` is on your shell's `PATH` and open a new terminal. See [Install the command line tool](install.md#install-the-command-line-tool).

### Home says "The installed blueline-cli is out of date."

The copy at `~/.local/bin/blueline-cli` is from a different build than the app. Choose **Update**.

### Find out what runs an agent's tool calls

`blueline-cli daemon status` prints who runs tool calls: `app`, `daemon` or `nobody`, with its process id and build. The background process logs to `daemon.log` in Blueline's log folder; see [where Blueline keeps its files](install.md#where-blueline-keeps-its-files). See [Use with other MCP clients](cli.md#use-with-other-mcp-clients).

### `blueline-cli serve` does not start

The web editor does not start while the desktop app runs, because the app owns the tool calls. Close the app first. See [Use Blueline in a browser](cli.md#use-blueline-in-a-browser).

## The browser panel

### An address is refused

The browser panel loads `https` addresses, and `http` only for `localhost` and hosts on your local network. Other kinds of address are not supported.

### Capture Window does nothing on macOS

Blueline needs Screen Recording access. Allow it in **System Settings → Privacy & Security → Screen Recording**, then quit and reopen Blueline.

### Capture Window does nothing on Windows

Bring the window you want to the front, then press the shortcut (Ctrl+Alt+Shift+I by default). It adds the window to the design shown in Blueline, so a design must be open. If another app already uses the shortcut, choose another one in **Settings → Keyboard shortcuts**.

Window capture is not available on Linux yet.

## Icons show a dashed `?`

Icons are downloaded from Iconify on demand rather than bundled. An icon not yet in Blueline's cache needs network access to `api.iconify.design`; offline it draws the placeholder until a later open, edit, check, screenshot or export can fetch it, and icon search in the inspector does not work. Cached icons work offline. The inspector and `check_design` say whether the icon set or name is malformed, Iconify does not serve it, downloading failed, or it is still loading.
