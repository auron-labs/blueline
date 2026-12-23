# Plan: one tool host per user (the Blueline daemon)

Status: approved, not started. Tick a phase off here when it merges.

- [ ] Phase 1: ownership and protocol
- [ ] Phase 2: the daemon and the relay
- [ ] Phase 3: the app uses the caller's project
- [ ] Phase 4: `exec` and `interactive` use the owner

## Problem

`blueline-cli mcp` decides once, at startup, where its tool calls run (`chooseBackend`, `internal/mcpserver/mcpserver.go:83`). If the app's socket answers, it relays to the app. Otherwise it builds its own headless tool host in-process (`headlessBackend`, `mcpserver.go:127`). Several agents without the app therefore means several independent editors, each with its own in-memory copy of every design it opened.

What goes wrong, by situation:

| Situation | What happens today |
| --- | --- |
| Two agents on the same project, no app. This includes agents in different linked worktrees of one repository: `projects.RootOfDir` resolves every linked worktree to the main worktree's folder, so they share one `.blueline`. | When B saves a design, A's file watcher reloads it and A's unsaved edits are discarded (`reloadIfChanged`, `internal/toolhost/headless_watch.go:154`). A is told once and has to redo the work. `saveToFile` (`headless.go:141`) does not compare the file with what it last read, so if B's write lands before A's watcher notice does, A overwrites B with no error. Two processes recording versions of one design can lose history index entries, because `history.Store.Record` reads, changes and rewrites the index without a lock. |
| An agent starts with the app closed, then the app opens. | The agent's process stays headless for its whole life, beside the app's own sessions of the same files. Two writers. |
| An agent starts with the app open, then the app quits. | Every later call fails with "Blueline is not running" until the agent's MCP server is restarted. |
| The app starts while anything else serves the shared socket. | `toolbus.ServeSocket` deletes whatever socket file exists and binds its own (`internal/toolbus/socket.go:50`). |
| Two external agents on different projects, app open. | Project-level tools (`list_designs`, `create_design`, `create_design_system`, …) act on whichever project is focused in the app, not the caller's (`Host.project`, `internal/toolhost/project_tools.go:21`; `shell.ActiveProject`, `internal/editor/lifecycle.go`). The request carries no project. |
| Any two external agents on one host. | Every external MCP process sends the same client id, `"blueline-mcp"` (`mcpserver.go:49`). `define_helpers` keys its state by client id, so agents overwrite each other's helpers. True in the app today. |

## Outcome

At any moment one process per user is the **owner** of the tool host: the app when it is running, otherwise a **daemon** (`blueline-cli daemon run`) that starts on demand and exits when idle. Every `blueline-cli mcp` process becomes a thin **relay** that finds the owner on each call. One in-memory copy of each design, one writer of design files, one writer of version history.

## Does the app need the daemon?

The app should not become a client of the daemon. Its designs are mygo documents owned by the UI thread, with undo, autosave and windows; its tool host (the editor's `shell`) is already the shared host for everything that reaches its socket. Moving that state into another process would be a rewrite with no benefit.

The app does need three things from this work:

1. **The ownership protocol.** It takes the same lock as the daemon, asks a running daemon to save and exit before it serves the socket, and never deletes a socket it does not own.
2. **Relays that follow the owner.** Agents keep working across the app opening and quitting.
3. **The caller's project.** External clients should act on the project they were started in, not the focused one. This is the app's version of the "different projects" problem and is fixed by the same request field the daemon needs.

## Design

### Ownership: one lock, one socket

- The socket stays at `~/.blueline/socket/blueline.sock` (`toolbus.AppSocketPath`). In-app agents and external relays already look there.
- A lock file beside it, `~/.blueline/socket/blueline.lock`, is held with an OS file lock (`flock` / `LockFileEx`) for the owner's whole life. The kernel drops it when the process dies, so there is no stale-pid handling.
- Only the lock holder may unlink or listen on the socket. The order is: take the lock, remove a stale socket file, listen.
- Use `github.com/gofrs/flock` for the lock. It is the widely used cross-platform implementation; Windows is a target, so hand-rolling both variants is not worth it.
- `toolbus.ServeSocket` keeps serving private sockets (the one `blueline-cli agent` makes in a fresh temp folder) and loses its unconditional `os.Remove`. The shared path is served only through a new claim function in `toolbus`.

### The daemon

A command group in the CLI:

| Command | Does |
| --- | --- |
| `blueline-cli daemon run` | Runs the daemon in the foreground. Exits 0 at once when the lock is held. This is what gets spawned. |
| `blueline-cli daemon start` | Makes sure an owner is running, spawning the daemon if not. |
| `blueline-cli daemon stop` | Asks a running daemon to save and exit. Does nothing when the app is the owner or nothing runs. |
| `blueline-cli daemon status` | Prints who owns the tool host (app, daemon or nobody), its pid and build. |

Inside the daemon:

- **One headless host per project root.** A map from canonical root to `toolhost.NewHeadlessHost(project, toolhost.RefuseToAsk)`, created on first use. This is the host `headlessBackend` builds today, so project scoping, `pick` with an empty `filePath`, `get_app_state` and the dozen `c.project(c.turn)` call sites all keep their current meaning. Agents on the same root share a host and its sessions; agents on different roots cannot see each other's designs.
- **Calls run one at a time per project, in parallel across projects.** Each host already serialises its own calls (`headlessEnv.Serve`). Several hosts running at once in one process is new: until now each had a process to itself. A probe running four headless hosts in parallel through `create_design`, `execute`, `get_screenshot`, `check_design`, `get_style`, `list_designs`, `list_libraries` and `save` was clean under `go test -race`, but it had no image fills and no registered fonts. The phase 2 test must cover both. If it is not clean, serialise calls daemon-wide with one lock instead; agents on different projects then wait for each other's calls.
- **The project root is validated where it enters:** an absolute path of an existing folder. A tool request without a root is refused with the existing "Blueline is not running. Open Blueline with this project, then retry." message. The only client that sends none is an in-app agent's relay that outlived the app.
- **The file watcher stays.** Git checkouts, `blueline-cli import` and hand edits still change files under an open design.
- **It exits after 30 minutes without a request,** a fixed constant, not a setting.
- **Errors** go through `errreport` as elsewhere. The daemon must leave by returning from `cli.Run`, not `os.Exit`, so `cmd/blueline-cli/main.go`'s deferred flush runs. Its stderr is `~/.blueline/daemon.log`, with the previous run kept as `daemon.log.1`.

### Starting the daemon

The spawner re-executes `os.Executable()` with `daemon run`:

- In its own session (`Setsid` on Unix; detached, new process group, no window on Windows), so it survives the MCP client killing the relay's process group. Split per platform as `internal/agent/process_*.go` does.
- With no inherited stdio. The relay's stdout is the MCP channel; a daemon holding it open would stall the client's shutdown.
- Without `BLUELINE_AGENT_TURN`, `BLUELINE_PROJECT_ROOT` and `BLUELINE_TOOL_SOCKET` in its environment, and with `~/.blueline` as its working directory so it never pins a project folder or a worktree.
- Reaped with `Wait` in a goroutine.

Several relays may spawn at once. Each daemon tries the lock without waiting; one wins and the rest exit 0. Every spawner then polls the socket until it accepts connections, for up to 5 seconds, and reports the log file's path if it never does.

### Wire protocol

All additions are optional fields or new frame types, so an older peer keeps working.

- `tool_request` gains `project_root`.
- `tool_response` gains `retry: true`, meaning "not run; find the owner again". An owner that is leaving answers every request it has not started with it.
- New `control_request` / `control_response` frames with two operations:
  - `status` returns the owner's kind (`app` or `daemon`), pid and build.
  - `release` asks the owner to save, give up ownership and exit. A daemon complies. The app refuses.
- A peer from before this change ignores unknown frame types without replying, so control requests use a 1 second read deadline.

### The relay (`blueline-cli mcp`)

Root discovery, `--project` and the folder question for a directory outside git all stay in the relay. Per call:

1. `BLUELINE_TOOL_SOCKET` set: call that socket, as today. No spawning.
2. Dial the shared socket. If it connects, send the request with `project_root` and this relay's client id.
3. If the dial fails and `BLUELINE_AGENT_TURN` is set: fail with the existing not-running error. An in-app agent's relay never spawns a daemon and never sends a project root; its turn token means nothing outside the app.
4. If the dial fails otherwise: spawn the daemon, wait for the socket, send.
5. On `retry`, go back to step 2, within the same 5 second budget.

Only a failed dial or a `retry` response leads to another attempt. A request that was sent and got no reply is not sent again, because an edit may have run.

Other relay changes:

- **Client id:** a random id per relay process (for example `mcp-3f9a1c2e`) instead of the constant. Turn tokens are unchanged.
- **Tool list:** still fixed at MCP `initialize`. `browser` is offered when `status` reports the app at that moment, as today's `headless` flag does. A relay started without the app does not gain `browser` when the app opens; one started with the app gets the existing "needs the app" error from the daemon.
- **Unknown project folder:** when the relay has no root, it asks `status` first. If the app owns the host it sends the call without a root, as today. Otherwise it asks the user for the folder before anything is spawned.
- `initialize`, `tools/list` and `resources/read` still never start anything.

### Leaving: stop, idle and takeover

One path for all three. The daemon:

1. Marks itself leaving; requests not yet started get `retry`.
2. Checks that the socket path still holds the socket it created (decision 3). If not, it tells the listener not to unlink on close (`SetUnlinkOnClose(false)`; closing a Go unix listener otherwise deletes whatever is at the path) and skips step 4.
3. Closes the listener and waits for running calls.
4. Reloads designs whose files changed since the last call, as every call does first (`syncWithDisk`), then saves every design that still has unsaved edits (decision 1). A design whose file changed outside keeps the file's content; its unsaved edits are dropped and logged, the same outcome a call would have reported.
5. Answers the `release` request, if there was one, with any save errors.
6. Releases the lock and returns.

Step 4 must try every design. `Host.SaveChanged` stops at the first failure and does not sync with disk, so it cannot be used as it is. A save that fails is logged and reported, and the daemon still exits; the app must be able to take over.

When the app starts it tries the lock. If the lock is held it sends `release`, then retries the lock every 50 ms, sending `release` again if a new daemon got in between. This runs where `ServeSocket` is called today, before any design is opened, so restored tabs load what the daemon just saved. It waits there for at most 3 seconds. A daemon still finishing a long call after that must not hold up the window, so the app carries on retrying in the background until it owns the lock; until then calls keep reaching the daemon. It stops only when `status` says another app instance is the owner, and then runs without the tool socket.

When the app quits, the lock goes with it. The next relay call finds no owner and starts the daemon.

### What changes for agents

- Agents on one project share one session per design. Each sees the other's unsaved edits, and a `save` by either writes both. Nothing is discarded when one of them saves.
- `define_helpers` state and the `editId` of a failed `execute` snippet live in the owner's memory. They are lost when the owner changes or the daemon idles out. Helpers are no longer shared or overwritten between agents.
- Designs with unsaved edits are saved when the daemon leaves.

## Decisions

These are settled. Each records what the alternative would cost, so it can be reopened on evidence.

**1. The daemon saves unsaved edits when it leaves.**
- Before this, an MCP process that exited discarded them. A daemon outlives its clients, so discarding would lose an agent's work silently whenever the app opens or the daemon idles out.
- Saving writes a design nobody called `save` on. Each edit is validated as it is applied, so the file is always a valid design, and a version is recorded.
- It matches the rest of Blueline: the app autosaves in place, and `blueline-cli agent` saves on interruption.

**2. A daemon built from a different binary is replaced (phase 2).**
- Trigger: `blueline-cli` is rebuilt or updated while a daemon from the old binary is running.
- Without this: calls keep running old code until the daemon idles out, the app starts or someone runs `daemon stop`. During Blueline development that is every rebuild: a fresh build appears to do nothing. A dev build and the installed build also end up sharing one daemon.
- How: `status` reports the daemon's executable (resolved path, size, modification time) and `buildinfo.String()`. A relay compares them with its own once, on its first call that reaches a daemon; on a mismatch it sends `release` and spawns its own. About 40 lines.
- Accepted cost: two builds in active use replace each other's daemon whenever a new relay of the other build starts. Each replacement is a save, a reload and lost helpers. It happens per new agent session, not per call.

**3. The daemon exits without saving when its socket was taken without asking (phase 2).**
- Trigger: an app built before phase 1 starts while a daemon runs. It deletes the daemon's socket and binds its own. The daemon is unreachable but alive. This cannot happen with a bundle that ships app and CLI together; it can in development, where apps run from older checkouts.
- Without this: up to 30 minutes later the daemon idles out and saves its stale copies over whatever the app wrote since. Silent data loss.
- How: the daemon remembers the socket file it created (`os.SameFile`). When it leaves, before closing its listener, if the path now holds a different file it logs, leaves that file alone and exits without saving. About 15 lines.

**4. In the app, external clients act on the caller's project (phase 3).**
- Before this they act on the focused project. A call carrying a `project_root` that is a registered project acts on that project; a root that is not registered, or no root, falls back to the focused project.
- This changes app behaviour for any external client started inside a registered project while another project is focused. The old behaviour was documented ("These clients are not confined to a project"), so the docs change with it.
- Registering unknown roots automatically is a separate product question and is left alone.

**5. The history index gets no lock.**
- With one owner, the app and the daemon never record versions at the same time. The writers left outside are `blueline-cli agent`, and `exec` and `interactive` until phase 4.
- Accepted risk: one of those records a version of a design in the same instant as the owner does, and an index entry is lost, possibly with its snapshot.

**6. `blueline-cli agent` keeps its own host.**
- It runs its turn (`StartTurn`, `EndTurn`, `SaveChanged`, export from the live session) on a private host and socket, so after phase 4 it is the one command that still edits designs outside the owner.
- Accepted risk: it saves a design that another agent has unsaved edits on in the owner. The owner reloads the file and that agent's unsaved edits are discarded, reported once, as for any outside change. `agent` writes one named output design, usually a new one.
- Moving it needs turn control frames (begin and end a turn in the owner) and a split of `StartTurn` into prompt building, which stays in the command, and turn registration, which moves. It is the largest single piece and is not designed here. Add it as a phase 5 if `agent` runs beside MCP agents on the same designs in practice.

## Phases

Each phase is one pull request and leaves the tree shippable. Phase 2 must not ship before phase 1: a daemon beside an app that still deletes the socket is worse than today (decision 3 covers the leftover case, not the normal one).

### Phase 1: ownership and protocol

Changes:

- `internal/toolbus`: the request's `project_root`, the `retry` response, the control frames, and a handler function in place of the `*toolhost.Host` parameter so a server can route by root. A claim type that takes the lock, clears a stale socket and serves; a takeover function that sends `release` and waits for the lock. Client functions for `status` and `release`.
- `internal/editor/lifecycle.go:115`: take over and serve through the claim. Answer `status` as `app`, refuse `release`.
- `internal/cli/cli_agent.go`: adapt to the handler parameter. Behaviour unchanged.
- `go.mod`: `github.com/gofrs/flock`.

Behaviour change: a second app instance no longer takes the socket from the first.

Verify:

- `toolbus` tests against a stand-in owner: takeover gets the lock after `release`; a stale socket with a free lock is cleared; a held lock is never unlinked; `release` to an app is refused; a control request to a peer that never answers returns after the deadline.
- Existing `mcpserver` and `cli` tests pass with their fixtures adapted: `serveHeadless` in `mcpserver_test.go` takes the handler parameter, and the "running app" case of `TestBackendChoice` serves the shared path through the claim.

### Phase 2: the daemon and the relay

Changes:

- `internal/daemon` (new): the daemon's run loop (claim, per-root hosts, idle timer, the leaving path, decision 3), the client side used by every caller (find the owner, spawn, wait, `retry`, decision 2), and the per-platform spawn. Add `**/internal/daemon/**` to the headless rule in `.golangci.yml`.
- `internal/mcpserver/mcpserver.go`: delete the in-process backend; relay per call as described; per-process client id; the tool list from `status`.
- `internal/cli/cli_daemon.go` (new) and `cli.go`: the `daemon` commands.
- `docs/cli.md`: the command table, and the "Use with other MCP clients" section. The paragraph that says the command picks its backend at startup and must be restarted goes; it now needs a restart only to gain or lose `browser`. State that unsaved edits are saved when the background process exits.
- `docs/development.md`: a source layout row for `internal/daemon`, the `toolbus` and `mcpserver` rows, and the layering sentence.

Tests:

- `internal/daemon`, run under `-race`:
  - Two roots called in parallel, on designs with an image fill and text in a registered font, including `get_screenshot`: `list_designs` and `get_app_state` show only the caller's project.
  - Two clients on one design: both `execute`, one `save`; the file holds both edits and neither call reports a change on disk.
  - `release` and the idle timer each save a design with unsaved edits, free the lock and close the socket; a request arriving while leaving gets `retry`.
  - Leaving with two unsaved designs, one of which cannot be written: the other is still saved.
  - Leaving with an unsaved design whose file was replaced since the last call: the file keeps the outside content.
  - Leaving after another process replaced the socket file: nothing is saved and the replacement socket is still there.
  - A second run while the lock is held returns without touching the socket.
  - A request without a root is refused.
  - Two clients define a helper with the same name and each keeps its own.
- `internal/mcpserver`: `TestToolCallsRunInProcessWithoutApp` and `TestBackendChoice` are rewritten around the relay. The spawn is a package variable that tests point at an in-process daemon. New cases: the owner changes from daemon to app between two calls and the second call reaches the app; a relay with `BLUELINE_AGENT_TURN` set does not spawn; `retry` is followed once.
- One real-process test in `internal/cli`, where `TestMain` already re-executes the test binary as a fake agent: start eight clients at once against an empty home and assert one daemon process holds the lock and all eight calls succeed.
- Tests need a short home path for the socket (`shortDir` in `mcpserver_test.go`) and an isolated `HOME`.

### Phase 3: the app uses the caller's project

Changes: `toolhost.Host.Serve` and `newCall` carry the request's root; `Host.project` prefers it for calls outside an Agent panel turn when it names a registered project (decision 4). `docs/agent.md` and `docs/cli.md`: replace "not confined to a project".

Verify: a `toolhost` test with two registered projects and an env whose active project is the first; a call carrying the second project's root lists and creates designs in the second.

### Phase 4: `exec` and `interactive` use the owner

Changes: in `internal/cli/cli_interactive.go`, a design directly inside a project's `.blueline` folder is edited through the owner (the app if it is running, else the daemon), using the client from phase 2. A design outside a project keeps the in-process host.

Behaviour changes:

- `exec` runs `execute` then `save` through the owner. With the app open, the edit appears in the editor and can be undone there.
- `interactive`: unsaved changes are no longer discarded when the shell exits; they stay in the owner and are saved when it leaves. Update the help text and `docs/cli.md`.
- A failed snippet's error arrives as text, so `exec` can no longer strip the `editId` retry hint by type (`runExec`). Strip it in the owner for clients that ask, or accept the extra line.

Verify: rewrite `TestExecRunsASnippetAndSaves` and `TestInteractiveCallsToolsHeadlessly`; add `exec` on a design an MCP client has unsaved edits in, asserting both sets of edits are in the saved file.

## Acceptance scenarios

| # | Scenario | Expected |
| --- | --- | --- |
| 1 | Agents in two repositories, app closed. | One daemon. Each agent lists, opens and creates designs only in its own project. Calls on one project do not wait for the other. |
| 2 | Agents in two linked worktrees of one repository, app closed. | Both resolve to the main worktree's project and share its sessions. A `save` by one keeps the other's unsaved edits. |
| 3 | Two agents editing the same design. | One session. No "changed on disk" errors between them. |
| 4 | The app opens while agents hold unsaved edits in the daemon. | The daemon saves and exits. The next calls reach the app and the edits show in the editor. No agent restarts. |
| 5 | The app quits mid-session. | The next call starts the daemon and succeeds. |
| 6 | Eight agent sessions start at once. | One daemon. |
| 7 | The daemon is killed. | The next call starts a new one, which clears the stale socket. Unsaved edits are lost, as with any crash. |
| 8 | Agents in two projects, app open (after phase 3). | Each acts on its own project regardless of focus. |

## Not in this plan

- **`blueline-cli agent` through the owner** (decision 6).
- **A check-before-write in `saveToFile`.** With one owner, the remaining outside writers are git, hand edits and `blueline-cli agent`. Every call, and the leaving path, reloads changed files before it saves. The window left is the delay of a file-change notice.
- **The per-user files two projects share** (`projects.json`, the component library store) keep their unlocked read-modify-write. The daemon makes those writes come from one process but does not serialise them across projects.
- **A setting for the idle time, a status indicator in the app, and autosave in the daemon.**
