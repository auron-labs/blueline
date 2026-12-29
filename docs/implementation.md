# Implementation tracking

Implementation tracking records which screens and components of a project you have built in code, and tells you when the design or the code has changed since. It is on for every project unless you turn it off.

## Turn it on or off

1. On Home, right-click the project and choose **Project settings…**.
2. **Track implementation** is on by default; switch it off to stop tracking the project. Under **Interface code**, list the folders and files that hold the project's interface code, one per line and relative to the project folder, for example `internal/editor`. Choose **Save**.

Turning it off hides everything but keeps the links you made, so turning it on later picks up where you left off.

## Mark a design as implemented

Only screens (the top-level layers of a design) and components can be marked, and a design system's tokens (see below).

1. Open the design and select a screen or component. The top of the inspector shows its status, such as **Not implemented**.
2. Choose the status, then **Mark implemented**, then choose the code files that implement it.

The same menu keeps a link current. Choose **Mark implemented** again after you update the code or the design, and Blueline notes that they match again. **Change code files…** picks a different set of files, and **Remove link** forgets the link.

## Statuses

| Status | Meaning |
| --- | --- |
| Implemented | The design and the code files are as they were when you marked it. |
| Design changed since it was implemented | The design differs from when you marked it, so the code needs to catch up. |
| Code changed since it was last checked | The design is unchanged, but a code file changed or is gone. The files are named. Check that the code still matches the design, then mark it again. |
| Not implemented | The layer has no link. |
| Design no longer exists | The layer or its design was deleted. |

When the project is a git repository, the status says what changed. A changed code file shows the lines added and removed since the version you marked, for example `agent.go +120 −14`, and a changed design shows how many layers changed. Blueline finds the marked version in the file's last 200 commits. Content that was never committed, or a project without git, shows the status alone.

A design counts as changed when something that affects how the layer looks changes: its contents, properties, token bindings or component overrides. Renaming layers or moving the screen on the canvas does not. Changing a token's value, or editing a component an instance uses, does not change the layers that use it.

## Link a design system's tokens

A token's value changing does not change the screens that use it, so a design system's tokens are tracked on their own. An agent links them with `mark_implemented`, passing the design system file and the node id `$/tokens`, and the code files that hold the theme. The link appears as **Tokens** under the design system in the Implementation tab. It covers every token's value in every mode, so it reads as design changed when any of them changes, and the tab lists which tokens changed, by mode, with the old and new values.

A theme file that is a stylesheet is compared with the system by value. Blueline reads its custom properties as the CSS import does: `--primary` is the token `primary`, and a declaration under `:root` or `@theme` is the system's default mode, under a dark or light selector or `prefers-color-scheme` query the mode named Dark or Light. The link then reports each token whose value in the stylesheet differs from the system's and each token the stylesheet does not declare, and it reads as code changed only when a value differs, so other edits to the stylesheet do not flag it. A stylesheet that declares none of the system's tokens, token JSON, and theme files in any other language are compared as files, like code.

## See the whole project

When the project tracks implementation, the inspector has an Implementation tab (the two-branch icon, after Project). It lists each design with something to act on: links that are not in sync, with what changed, screens and components that have no link, and code in your interface folders that no link names. Links in sync are one count. Select a row to open its design and select the layer. For a changed design, the names of the changed layers under the row select those layers. Top-level text and notes are annotations and are left out.

Code that no design covers is listed under its own heading, with the files of the **Interface code** folders that no link names. A file in a git repository counts unless git ignores it. **Don't track** on a code file, or on a screen or component with no link, sets it aside so it is no longer listed; it is kept in `ignore` in `implementation.json`, where an entry can also be a file name or a pattern such as `*_test.go` (matched against the path and the file name, with no `**`), and a folder covers everything under it. Code with no design never fails `--check`.

**Reconcile…** fills the Agent panel's message with a request to go through what is out of sync, and chooses the implement skill for it. It does not send, so you can edit or narrow the request first. The agent re-marks links whose code still matches, updates code to match a changed design, and files a to do for a difference it should not settle itself. For code with no design it links the file to the screen it renders, sets it aside, or adds a to do to design it.

The same report is `blueline-cli status`, which can fail a script with `--check`. See [Command line](cli.md#check-implementation-status).

## Agents

When tracking is on, agents get four more tools. They appear only in projects that track implementation (the default), in the Agent panel and in other MCP clients started in the project folder. A client picks up a change the next time it starts.

| Tool | What it does |
| --- | --- |
| `mark_implemented {filePath, nodeId, codePaths?}` or `{filePath, items: [{nodeId, codePaths?}]}` | Links a screen or component to the code that implements it, or marks an existing link again. `codePaths` is needed the first time. `items` links several nodes of one design in one call, all or none. |
| `get_implementation_status {filePath?}` | Reports every design of the project, or one: its links with their status and, for a link that is not in sync, what changed since it was marked (the commit to diff against and the lines changed per file, or the layers and properties that changed), its screens and components that have no link, the interface code no link names (`undesigned`, for the whole project), and totals. |
| `unlink_implementation {filePath, nodeId}` | Removes a link. |
| `ignore_implementation {codePath \| filePath + nodeId, ignored}` | Sets aside a code file, folder or pattern, or a screen or component with no link, so it is no longer listed; `ignored: false` lists it again. |

An agent started in a linked git worktree works on the main worktree's designs and links, but its own worktree's code: a link it makes stores the hash of that code. Until the branch merges, the app compares the link with the main worktree's code and shows **Code changed**. An MCP client started with `--project` reads the code in that folder instead.

An agent marks a design after implementing it. When a link reports that the code changed, it compares the code with the design and either marks it again or reports the difference. When the design changed, it updates the code. The steps are in the bundled skill, which an agent reads with `read_skill {path:"implement.md"}`.

## Where it is stored

Links are kept in `.blueline/implementation.json` in the project folder. It is plain, readable JSON, written so changes show up clearly in a diff. Commit it with the project so everyone sees the same links. Nothing is written into the design files. The file also holds the optional `uiPaths` and `ignore` lists described above.
