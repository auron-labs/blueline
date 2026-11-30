# Plan: implementation tracking that shows what drifted, project-wide

Status: implemented, not yet merged. Tick a phase off here when it merges.

- [x] Phase 1: what changed since the stamp
- [x] Phase 2: project report, `blueline status`, Implementation tab
- [x] Phase 3: reconcile with the agent
- [x] Phase 4: UI code with no design
- [x] Phase 5: token links

## Problem

Implementation tracking (`internal/implementation`, `docs/implementation.md`) answers three questions badly:

- **What is implemented?** Status is shown per design, in the inspector's Design tab with nothing selected (`implementationList`, `internal/editor/implementation.go:142`). There is no project-wide view and no CLI command. `get_implementation_status` without `filePath` lists every link but no unlinked screens.
- **What changed in the code but not the design?** A link hashes whole code files (`hashFile`, `implementation.go:295`), and one file backs many links. In this repo on 2026-11-30, 27 of 47 links read `unverified`: `agent_activity.go` backs 10 links and `agent.go` backs 8 and changed in 11 commits in 12 days. The status names the file and nothing else, so each flag costs a manual comparison and the list is ignored. UI code that was never linked is not seen at all.
- **What changed in the design but not the code?** `design_ahead` says a screen changed, not which layers. A token's value changing is deliberately outside the design hash (`DesignHash`, `implementation.go:237`) and tokens cannot be linked, so a changed token is never reported.

## Outcome

- A stale link says what changed: the lines added and removed in each code file since the stamp, and the layers and properties that changed in the design.
- One report covers the whole project: every design, its links by status, and its screens and components with no link. The inspector, `blueline status` and `get_implementation_status` all show it.
- One action hands the stale links to the agent, which stamps again what still matches and deals with the rest.
- UI code no link names is listed, and so are tokens whose values differ between the design system and the code.
- Code files and screens that are not meant to be tracked can be set aside, so the lists can reach empty.

## Design

### Finding the stamped version

A link stores a hash of each code file and of the design node, not their contents. The contents come from git: the base of a code file is the newest commit whose version of the file has the stamped hash.

- `git log --format=%H -n 200 -- <path>`, then one `git cat-file --batch` over `<commit>:<path>`, hashing each until one matches. Results are cached for the process by path and hash.
- This needs no change to `implementation.json` and works for links that already exist. In this repo all 81 stamped code-file hashes match a committed version, including the 39 that have changed since.
- No dirty-tree rule is needed: the base is found by content, whenever it was committed. A stamp whose content was never committed (stamped, edited again, then committed) has no base and shows today's status text.
- A project that is not a git repository, or has no `git` on the path, has no base either.

The design's base is found the same way: each committed version of the design file is parsed and the node's `DesignHash` compared with the stamp. In this repo all 47 design stamps match a committed version, so `mark_implemented` does not need to save the design first.

This is the first place Blueline runs `git`. `projects.GitRoot` only reads `.git`.

### What a stale link reports

`Link.Check` stays as it is: hashes only, cheap enough for the inspector's poll. A new `Link.Detail(root, doc, check)` adds, for a link that is not in sync:

| Status | Detail |
| --- | --- |
| `unverified` | Per changed code file: `base` (the commit), `added` and `removed` line counts from `git diff --numstat <base> -- <path>`. |
| `design_ahead` | A list of changes between the base node and the current one: layer id and name, and `added`, `removed`, or a property with its value before and after. Capped at 50 with a total. |

The design changes come from comparing the two `projection` trees (`implementation.go:245`) by layer id, so they follow the same rules as the hash: names and the root's position do not count.

Blueline does not show code diffs. An agent runs `git diff <base> -- <path>` itself, and a person uses their own git tools.

### Project report

`implementation.Report(root, open)` builds what all three surfaces show. `open` returns a design's document, so the app and the tool host pass their open sessions and the CLI reads files.

- Per design in the project: its links with `Check` and `Detail`, and its unlinked screens and components.
- Top-level `text` and `note` layers are left out of `unlinked`. They are annotations (`internal/toolhost/skills/implement.md`, step 5) and are most of that list today.
- Totals by status.

`get_implementation_status` returns the report: with `filePath`, one design; without, every design, now including `unlinked`.

### Inspector

A fifth inspector tab, **Implementation** (`inspectorTabs`, `internal/editor/app.go:208`), shown only when the project tracks implementation.

- Designs as groups, each with a count of what needs attention. Rows for links that are not in sync and for unlinked screens; links in sync are collapsed to a count.
- A stale row shows its detail: `agent.go +120 −14` or `4 layers changed`. Selecting a row opens the design and selects the layer. For `design_ahead`, a changed layer's name selects that layer.
- The Design tab keeps the actions for a selected screen or component. Its list for an empty selection goes, replaced by the tab.
- `Detail` runs `git`, so the tab computes it off the UI thread and applies it with `win.Update`, as `markImplemented` does for its file dialog.

### CLI

`blueline status [--project dir] [--json] [--check]` prints the report from the files on disk. `--check` exits 1 when any link is not in sync. Unlinked screens and undesigned code do not fail it.

### Reconcile

A **Reconcile…** button on the Implementation tab fills the agent composer with a reconcile request and selects the bundled implement skill. It does not send, so the request can be edited or narrowed first.

`implement.md` gains a Reconcile section. For each stale link the agent reads the detail, then:

| Finding | Action |
| --- | --- |
| `unverified`, and the diff does not change what the layer renders | `mark_implemented` again. |
| `unverified`, and the code now renders something different | Follow the project's instructions on which side leads. Without any, `add_task` describing the difference at that design, and leave the link stale. |
| `design_ahead` | Update the code to the listed changes, verify, `mark_implemented`. |
| `design_missing` | Report it. |

It ends with what it stamped, changed and filed. No new tool is needed for this phase.

### UI code with no design

`implementation.json` gains two optional fields:

```json
"uiPaths": ["internal/editor"],
"ignore": {
  "code": ["*_test.go", "internal/editor/pathops.go"],
  "nodes": [{ "design": "Home.ble", "node": "old-hero" }]
}
```

- `uiPaths` are folders or files holding interface code, set in Project settings under **Track implementation** (`internal/editor/dashboard.go:465`).
- The report gains `undesigned`: files under `uiPaths` from `git ls-files` (a directory walk outside git) that no link names and `ignore.code` does not match.
- An `ignore.code` entry is matched with `path.Match` against the file's path and its base name, and a folder covers what is under it. There is no `**`.
- `ignore.nodes` takes a screen or component out of `unlinked`.
- One new tool sets both: `ignore_implementation {codePath | filePath + nodeId, ignored}`. The Implementation tab has **Don't track** on undesigned and unlinked rows.
- Reconcile covers the list: link the file to the screen it renders, ignore it as not interface, or `add_task` to design it.

New interface added to a file that is already linked shows as `unverified` on that link. New interface in an ignored file is not seen.

The file stays at version 1. An older Blueline drops the new fields when it saves the file.

### Token links

A design system can link its tokens to the code's theme files with the reserved node id `$/tokens`: `mark_implemented {filePath: <system file>, nodeId: "$/tokens", codePaths}`. A layer id can be `$tokens` but never contains `/`.

- Its design hash covers the system's variables and themes: every token's value in every mode.
- It has the usual statuses. `design_ahead` detail lists the tokens that changed, by mode, with the value before and after.
- It appears in the report under its system file, and in the Implementation tab as a **Tokens** row with the same actions.

For a theme file Blueline can already read, the code side is compared by value instead of by file hash:

- `.css` files through the parser behind `import_css_variables`: `--name` is the token `name`, `:root` and `@theme` are the default mode, and a dark or light selector or `prefers-color-scheme` query is that mode. A stylesheet that declares none of the system's tokens uses its file hash.
- DTCG `.json` is not compared by value: a plain DTCG document has no modes to match, so it uses its file hash.
- The link reports `tokenDrift`: each token whose code value differs from the system's, per mode, and tokens the code lacks.
- Such a link is `unverified` only when values differ, so unrelated edits to the theme file do not flag it.

Any other theme file (Go, Swift, Kotlin) uses its file hash. Blueline's own theme is Go, so this repo gets the hash tier only.

## Phases

Each phase ships with its docs (`docs/implementation.md`, `docs/cli.md`), its tool definitions and `implement.md`. Phases 2 to 5 change Blueline's own interface: update the designs in `.blueline/` first, then mark them implemented.

| Phase | Changes | Tests |
| --- | --- | --- |
| 1 | `implementation`: base lookup, `Detail`, design changes. `get_implementation_status` entries carry the detail. Inspector status text shows it. | In a temporary git repository: base found after commit and edit; none when the stamp was never committed; design changes for an added layer, a removed layer and a changed property. |
| 2 | `implementation.Report`; the tool returns it; `blueline status`; Implementation tab; Design tab list removed. | Report counts and `unlinked` without annotations; `--check` exit code. |
| 3 | Reconcile section in `implement.md`; the button. | None beyond the existing skill tests. |
| 4 | `uiPaths` and `ignore` in the file and Project settings; `undesigned` in the report; `ignore_implementation`; **Don't track**; Reconcile covers it. | Matching: linked, ignored by path, by base name, under an ignored folder. |
| 5 | `$/tokens` link, its hash and detail; value comparison for CSS. | Token hash changes with a value in any mode; drift for a differing and a missing CSS variable. |

## Open decisions

- **Command name.** `blueline status` sits beside `blueline daemon status`. `blueline implementation` is the alternative.
- **Gate.** `--check` in a pre-commit hook would push agents to stamp again without looking. Running it under `hk check` or in CI, as a report, is the safer use. Not wired up by this plan.

## Not in this plan

- Linking to a region of a file instead of the whole file, and comparing a rendered screen with its design. Both are in `.scratch/ROADMAP.md`.
- Counts or badges on Home.
