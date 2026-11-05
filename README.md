<img src="assets/icon.svg" width="64" height="64" alt="">

# Penpoc

A native desktop design editor with local projects, `.pen` documents, reusable components, and a local AI Agent panel. Built with [MyGo](https://github.com/egoist/mygo), Onevra, and [mygo-framework](https://github.com/auron-labs/mygo-framework). The interface follows [penpoc.pen](penpoc.pen).

## Run

Install Go 1.27.3 and use a desktop session with the native libraries required by [MyGo](https://github.com/egoist/mygo). From this directory:

```sh
go run ./cmd/penpoc
```

The app opens **Projects**. Choose **Add project**, select an existing folder, and give it a name. Penpoc creates a `.pen` directory inside that folder and discovers designs already stored there.

Choose **New design** to create and open a document. **Import design** copies an existing `.pen` document and its local assets and libraries into the project. Existing filenames receive a numeric suffix instead of being overwritten. **Resume design** returns to the last design opened in that project.

Use **Documents** to reach standalone files and recovered drafts. Missing project folders offer **Locate folder**; removing a project from the list leaves its files on disk.

## Edit a design

Choose a toolbar tool, then drag on the canvas to draw. **Layers** selects and organizes the document; **Assets** contains components, imported libraries, and variables. The inspector edits the selection. Undo and redo apply to document changes, including Agent edits.

Use the hand tool or Space-drag to pan. **Fit**, the canvas zoom controls, and the wheel settings control the viewport. The inspector's editor settings select system, light, or dark appearance and configure nudging and snapping.

Project designs appear above the sidebar tabs. The project switcher returns to another project's home; document tabs focus its open native window. Closing a tab follows the normal document save/close flow. Import, export, and presentation actions remain available in the inspector.

## Try linked components

1. Draw and select a layer, then choose **Create component** in its inspector.
2. Open **Assets** and insert instances from **Components**.
3. Edit the reusable source to update linked instances. Instance edits become overrides; **Detach instance** makes an independent copy.

**Starter kit** adds the bundled component library to a document.

## Use the Agent

Install a supported local harness and sign in through its CLI. Open the **Agent** tab, choose a **Local agent**, enter a request, and send it. Penpoc discovers agents when an editor window opens; use **Refresh agents** after installing a harness or adapter. Detection does not launch agents or install software.

ACP support uses [harness-detect](https://github.com/auron-labs/harness-detect) for discovery and [acp-go-sdk](https://github.com/caelis-labs/acp-go-sdk) for communication. These executables must be on the desktop application's `PATH`:

| Harness | Executable | ACP launch |
| --- | --- | --- |
| Gemini CLI | `gemini` | `gemini --acp` |
| OpenCode | `opencode` | `opencode acp` |
| Kimi Code CLI | `kimi` | `kimi acp` |
| Kiro CLI | `kiro-cli` | `kiro-cli acp` |
| Codex ACP adapter | `codex-acp` | `codex-acp` |
| Claude Code ACP adapter | `claude-agent-acp` | `claude-agent-acp` |

Codex and Claude require their ACP adapters to appear as ACP choices; the base CLIs alone do not provide these entries. Config directories without executables are not offered. A detected executable can still need a newer version, authentication, or additional runtime dependencies. Sign-in and protocol errors appear in the conversation. The desktop application's `PATH` can differ from a terminal's, especially on macOS.

Each ACP request starts a fresh process and session in a temporary directory, receives the current document and conversation, and uses the harness's configured model and account. Penpoc denies ACP tool-permission requests, advertises no client filesystem or terminal access, and selects an advertised `read-only` or `plan` mode when available. **ACP does not sandbox a process or disable its own tools, plugins, or saved permissions. Use trusted harnesses and configure their own tool/sandbox policies.** ACP replies must contain the requested JSON proposal; malformed or incomplete replies are rejected. Optional PNG/JPEG references are sent as image content only when the agent advertises image support.

The existing **Codex · GPT-6.1-sol** option remains available when `codex` is installed. It uses `codex login` and a temporary, read-only Codex CLI session without requiring an ACP adapter.

Penpoc validates the returned document before applying it as one undo step. If the document changed or reloaded while the agent worked, the result is rejected so it cannot overwrite those edits. **Stop** cancels the turn and stops its process; an unresponsive ACP process is terminated after a short cleanup deadline. Provider and validation errors appear in the conversation.

Conversations last for the editor session. Agent requests send document content, conversation history, and attached images through the selected harness to its configured model service, using that account's model access and usage limits. Switching agents sends the current conversation to the newly selected harness on the next request.

## Local storage

Project documents live in `<project>/.pen/`. MyGo manages in-place autosave, unsaved-document recovery, external-change detection, and the standard File menu. Use the editor status bar to distinguish saved, edited, missing, or conflicting files.

The project list, recent files, selected project, and editor preferences live beneath the operating system's configuration directory (`$XDG_CONFIG_HOME/penpoc`, or `~/.config/penpoc` on Linux). The old bbolt prototype document is migrated when present; new designs use `.pen` files.

## Check and build

```sh
go test ./...
go vet ./...
go build -o penpoc ./cmd/penpoc
```

Tests cover document operations, project registration/import/recovery, native editor controls and navigation, local-agent discovery, ACP streaming/permissions/cancellation, document validation, and rendered fixtures. Run `./penpoc` to open the compiled application.

The live Agent test is opt-in and makes a real request using your Codex account:

```sh
PENPOC_TEST_LIVE_AGENT=1 go test ./internal/agent -run '^TestAgentLiveCodex$' -count=1
```

## Source layout

- `cmd/penpoc`: executable entry point for the desktop app and headless commands.
- `internal/pen`: document parsing, validation, components, variables, layout, scripts, and undo/redo.
- `internal/agent`: local harness discovery, Codex/ACP communication, and document proposal validation and application.
- `internal/projects`: project registration, discovery, selection persistence, and design imports.
- `internal/editor`: native windows, editing sessions, rendering, import/export, headless commands, and the tool socket. Bundled runtime assets and design skills live beside their consumers here.
- `fixtures`: shared documents and rendering goldens; tests stay with their owning packages.

## Scope

See [the full parity checklist](TODO.md) for the staged work, source references, and acceptance checks needed to progress beyond this prototype.

This is an independent implementation of the pinned `.pen` 2.22 schema, not a claim of complete pen.dev compatibility. Projects and files are local. There are no cloud accounts, paid tiers, or collaboration service; the reference design's sample account and conversation data are not displayed as real state.

Created in [T3 Code](https://t3.codes).
