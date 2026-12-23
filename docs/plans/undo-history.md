# Plan: tracked edits, node-level undo, and undo history kept on disk

Status: all four phases implemented, not yet merged. Tick a phase off here when it merges.

- [ ] Phase 1: edits go through tracked operations
- [ ] Phase 2: node-level undo steps
- [ ] Phase 3: saving from the committed text
- [ ] Phase 4: undo history on disk, kept across restarts

## Problem

- Every undo step is a full copy of the serialized design (`txn`, `internal/ble/ops.go:46`), up to 500 steps. Consecutive steps share a copy, so the history holds about one copy per step: up to about 650 MB for the 1.3 MB, 40-screen benchmark design (`internal/testsupport/benchdoc`).
- Undo and redo re-parse the whole copy and replace every node (`Workspace.restore`, `ops.go:120`; `Document.ReplaceWith`, `internal/ble/ble.go:295`), then report that everything changed. Layout, the canvas's paint caches and the design check rebuild for the whole design. On the benchmark design, parsing alone costs 43 ms.
- An edit finds what it changed by serializing the design again. Only the three `EditLayers` callers (`ops.go:142`) serialize just the layers they name, and anything outside those layers is missing from their undo step and from `EditedLayers`. The other 77 edit call sites serialize the whole design on every edit.
- Each autosave deep-clones the design once and serializes it in full about five times:
  - `sealedSnapshot` clones it (`internal/editor/lifecycle.go:24`), and `Write` serializes the clone;
  - `Equal` serializes both the saved and the live design (`lifecycle.go:50`);
  - the saved version serializes it again (`recordDocumentVersion`, `internal/editor/versions.go:58`);
  - image pruning serializes every open design in the folder (`pruneImages`, `lifecycle.go:334`).
- mygo calls `Equal` on its write goroutine when the design changed while it was being written (`docBase.write`, `document_file.go:110` in mygo). Blueline's `Equal` serializes the live document there, reading node property maps while the main thread may be writing them. An autosave that finishes during a drag can crash the app with a concurrent map access.
- The history lives only in memory, so it is lost when a design closes or the app quits.

## Outcome

- Every edit serializes, validates geometry for, and reports only what it changed, without callers naming layers.
- Undo steps hold what the edit changed, node by node. Undo and redo cost about what the step changed, plus laying out the layers it touched.
- Saving writes the text the workspace already holds, without cloning the design or serializing it again.
- Each saved state keeps its undo history on disk, so the history survives closing a design, quitting and a crash. It is not offered when the file no longer matches it.
- A later prune feature can drop old steps or saved states without rewriting the rest.

## Design

### Tracked operations

The layer tree changes only through operations that record what they touch:

| Operation | Today | Records |
|---|---|---|
| `Node.Set` | exists (`ble.go:70`) | the node |
| `Document.Insert`, `Document.AddChild` | exist | the parent's child list |
| `Node.Remove` | exists | the parent's child list and the removed node |
| `Document.Move` | new | both parents' child lists |
| `Node.SetProps` | new, for the rewrites that replace a node's properties wholesale (`variables.go:97`, `qualified_refs.go:54`, `design_system.go:310`) | the node |

- `Node.Props` and `Node.Children` become unexported, so the compiler enforces this outside `ble`. Readers use the existing getters and a `Children()` accessor. Code that builds a detached tree (importers, DOM import, the agent's node specs) uses a constructor. A detached node records nothing.
- Inside `ble`, a gocritic `ruleguard` rule in `.golangci.yml` rejects writes to `props` and `children` outside the operations, parsing and cloning. This adds the `go-ruleguard/dsl` module as a tool dependency.
- Document-level state (version, themes, imports, variables, `blueline` metadata) stays as it is. It is small next to the layers. Every edit serializes it and compares it with the committed text, as `editedLayers` does today (`ops.go:88`).

Property values that are maps or slices are treated as immutable once set: code that changes one clones it first (`CloneValue`), as fills and effects already do. No lint rule can check that reliably. For example, `setDescendant` (`internal/editor/editor.go:453`) changes the existing `descendants` map in place, then calls `Set`. Undo therefore never takes a node's earlier state from its live values. It takes it from the committed text (see below), and the operations only say which node changed.

A node changed in place with no `Set` at all would still be missed by incremental serialization. In tests, every committed edit is therefore also serialized in full and compared with the incremental text. The editor, session and tool-host suites exercise the edit paths, so this check covers them.

### Edits use the recorded changes

`Workspace.edit` takes the touched nodes from the operations instead of from its caller:
- it serializes again only the layers holding touched nodes;
- it checks geometry only in those layers, and IDs and refs across the whole design, as today (`validate`, `ble.go:1078`);
- `EditedLayers` reports those layers. Changes to components or document-level state report everything, by the same rules as `editedLayers`.

`EditLayers` goes away, and its callers use `Edit`.

The committed text is kept as one chunk per layer, plus the document-level text. An edit then allocates only the layers it rewrote, and writing the file concatenates the chunks.

### Node-level undo steps

A step records the design as it was before the edit, only where the edit touched it:

| Part | Recorded for | Contents |
|---|---|---|
| `nodes` | each touched node that existed before the step | its own line from the committed text: ID, type and properties, without children |
| `lists` | each parent whose child list changed (the document, for top-level layers) | the child IDs in their order before the step |
| `removed` | each node detached by the step and not attached when the step ends | its subtree's text, serialized when the edit that removed it commits |
| `head` | a change to document-level state | the document-level text before the step |

The writer puts each node on its own line, starting with its ID (`writeNodeLine`, `ble.go`). Values never contain a raw line break. A node's line is therefore found by searching its layer's committed text for a line that starts with `{"id":<id>,`.

A node that did not exist before the step gets no `nodes` entry, and its parent's `lists` entry does not name it, so undo removes it.

Undoing a step applies it through the tracked operations, as one edit:

1. Parse each `removed` subtree.
2. Set each recorded parent's children to its `lists` entry, finding each node by ID in the current design or the parsed subtrees. A node no longer listed anywhere is removed.
3. Replace the properties of each `nodes` entry with those parsed from its line.
4. Restore `head` when present, reloading libraries if the imports changed.
5. Validate as any edit does. A failure rolls back as a rejected edit does today, and is reported through `OnHistoryError`, as when the current libraries reject an undo today.

Undo is itself a tracked edit, so what it records is the redo step, and what redo records is the undo step. Untouched nodes keep their identity, so layout and paint caches for untouched layers survive, as after any edit.

**Coalescing and gestures.** Within a step, the first record of a node, child list or `head` wins, and later edits add only what they touch for the first time. That holds for absence too: if a gesture adds a node and then edits it, the node has no `nodes` entry, and undo removes it.

**`UndoBefore`.** `UndoBefore` (`ops.go:276`) returns a `*ble.Document`: a clone of the design with the newer steps undone. The before/after comparison (`internal/editor/before_after.go:74`) parses that text today anyway.

**Replacing the whole design.** Restoring a version (`versions.go:155`) stays one undoable edit: `ReplaceWith` records the old layers as removed, and the document's child list and `head` as changed.

**Reloading after an outside change.** When the editor reloads a design because its file changed on disk (`OnReload`, `internal/editor/lifecycle.go:484`), both stacks are cleared. Today they survive the reload, and undo restores a whole earlier copy, silently reverting the outside change. Node steps cannot apply to replaced content at all. File > Revert reloads the same way, so it clears the history too.

### Saving from the committed text

After Phase 1 the workspace's committed text is always current, and it is immutable once committed:
- `Snapshot` seals a component library as today and refreshes the committed document-level text. Instead of a deep clone, it returns a frozen document that carries only that text.
- `Write` writes those bytes.
- `Equal` compares committed texts. It reads the live design's committed text through an atomic pointer and never serializes a live document.
- `recordDocumentVersion` and `pruneImages` use the committed text.

### Undo history on disk

**Location.** Each design's undo history lives in an `undo/` folder inside that design's version-history folder (`history.Store.dir`, `internal/history/history.go:80`). That folder is in the app data folder, so the history stays out of `.blueline/` and out of commits. It moves with a rename, as versions do (`moveVersions`, `versions.go:137`). Save As to a copy gives the copy the history of the state it was saved from. Deleting a design keeps its undo history, as it keeps its versions.

**Steps.** Each step is one gzipped file named by a random ID. It is written when a save first includes it. If the step grows by coalescing after that, it is written again. Growing is safe for earlier saved states: a step only gains nodes it had not yet touched, and in any earlier saved state those nodes were still as they were before the step.

**Indexes.** Each saved state has an index file, named by the SHA-256 of the bytes written. It lists the IDs and labels of the undo steps that lead back from that state. Indexes and step files are written with `appdata.WriteFileAtomic` (`internal/appdata/appdata.go:63`), and nothing is truncated or rewritten in place.

**Binding a save to its stack.** mygo takes the snapshot on the main thread and writes it later on a goroutine (`capture`, `document.go:318`; `write`, `document_file.go:59`). `Snapshot` therefore also captures the undo stack as it is at that moment, including a gesture in progress. `Write` then writes that stack's step files and the index for the bytes it wrote. If a save captures state A and edit B happens before the write finishes, A's index still names A's stack. Recovery copies are written through the same `Write`, so they get indexes too.

**Opening.** `Read` hashes the bytes it opens, which may be mygo's recovery copy. If an index has that hash, its steps become the undo stack, and each step file is read when undo reaches it. Otherwise the design opens with no undo history. This covers each case:
- After a crash, the last saved or recovered state has its own index.
- After a `git checkout`, or a CLI edit while the app was closed, no index matches.
- An older saved state whose index is still kept gets its history back.

**Retention.** The 20 most recent indexes for a design are kept. When the design opens and closes, step files that no kept index and no open session refers to are deleted. Each stack is still limited to 500 steps. The later prune feature changes these limits.

**Images.** Image pruning (`session.PruneImages`, `internal/session/image_prune.go:20`) counts images that kept steps refer to as in use. Each index lists the stored image names its steps refer to, so pruning reads indexes rather than every step. Today only an open session's memory keeps a pruned image for undo (`Session.KeepPruned`), which does not survive a restart.

**Write failures.** A failed step or index write is logged and reported to `errreport`, and that saved state reopens without undo history. Editing and saving never fail because of it.

**Which designs.** Only designs open in the app (`openCanvas`, `lifecycle.go`) keep undo history on disk. Tool-host and CLI sessions (`session.New`) keep it in memory.

## Decisions

**Node-level steps, with each node's earlier state taken from the committed text.** A `Set` that recorded the old value would miss changes made in place to a nested value before `Set` runs, and no lint rule finds those reliably. Taking the earlier state from the committed text keeps undo correct whatever an edit did to live values.

**Unexported fields, plus a lint rule inside `ble`.** For code outside the package, the compiler is the strongest check. The rule covers the package's own files.

**Document-level state is compared as text, not tracked.** It is small. Its many direct writes (variables, themes, imports, metadata, comments) would need setters for no measurable gain.

**One index per saved state, not an append-only log.** A log that is truncated on undo loses steps a saved state still needs. For example: save after edit A, undo A, then quit before the next save. The file still has A, but the log no longer does. With indexes keyed by content, each saved or recovered state finds its own stack, and old steps are dropped by deleting files no index needs.

**No JSON Patch or Merge Patch.** Diffing two JSON values decodes both on every edit. Merge Patch also replaces arrays whole and cannot set a value to `null`. The tracked operations already know what changed.

**No in-memory model keyed by ID, and no file format change.** `.ble` stays format version 1.

**JSON stays on the standard library.** Designs are written by Blueline's own deterministic writer, so the `encoding/json/v2` changes to map order and nil encoding do not affect saved files.

**Redo is not kept across restarts.** Keeping it would mean storing each step's after state as well.

## Phases

### Phase 1: edits go through tracked operations

- `internal/ble`:
  - unexport `Node.Props` and `Node.Children`;
  - add `Children()`, `Move`, `SetProps` and a constructor for detached trees;
  - the operations record touched nodes and changed child lists;
  - `Workspace.edit` uses those records, and `EditLayers` is removed;
  - keep the committed text as per-layer chunks.
- Update callers in `editor`, `session`, `toolhost`, `webapp`, `markup` and the tests.
- Fix in-place changes to property values found along the way, starting with `setDescendant`.
- Add the ruleguard rule to `.golangci.yml`.
- In tests, compare incremental and full serialization after every committed edit.
- Add `BenchmarkEdit` to `internal/ble/bench_test.go`: a property edit through `Edit`, on both benchmark designs.

Done when a property edit through `Edit` on the multi-screen benchmark serializes only its screen, and the full test suite passes with the comparison on.

### Phase 2: node-level undo steps

- Replace `txn` with the step record, and implement undo, redo, coalescing and gestures as described. Steps stay in memory.
- `UndoBefore` returns a `*ble.Document`; update `before_after.go` to match.
- Clear both stacks in `OnReload`.
- Add `BenchmarkUndo`: a one-node edit, then undo and redo, on both benchmark designs.
- Tests in `internal/ble/workspace_history_test.go`, round-tripping undo and redo for:
  - a property edit, including one made by changing a nested value in place;
  - adding, removing, reordering and reparenting nodes, both top-level and nested;
  - a gesture that adds a node and then edits it;
  - typing that coalesces across two layers;
  - variable, theme, import and comment changes;
  - a component edit;
  - restoring a version;
  - an undo the current libraries reject, which leaves the design unchanged;
  - a new edit after undo, which drops redo;
  - `UndoBefore` matching the design before each step.

Done when undoing a one-node edit on the multi-screen benchmark costs well under the 43 ms that parsing alone takes today, `EditedLayers` names only that node's screen, and the step holds only that node's line.

### Phase 3: saving from the committed text

- `Snapshot`, `Write` and `Equal` use the committed text, and `Equal` no longer serializes a live document.
- `recordDocumentVersion` and `pruneImages` use it too.
- Measure an autosave of the multi-screen benchmark before and after.

### Phase 4: undo history on disk, kept across restarts

- New package `internal/undostore`: step files, indexes, retention and image references.
- Editor wiring:
  - `Snapshot` captures the undo stack, and `Write` writes its steps and index;
  - `Read` finds the index for the bytes it opened;
  - the history moves with `moveVersions` and is kept when the design is deleted, like its versions;
  - image pruning counts kept steps.
- `docs/editing.md`: say that undo history is kept after closing a design or quitting, and is cleared when the file changes outside Blueline.
- Tests:
  - edit, close, reopen, and undo every step with its label;
  - save after edit A, undo A, quit before the next save, reopen, and undo A;
  - a save that captures A, followed by edit B before the write finishes: reopening A gives A's stack;
  - change the file while the design is closed, then reopen: no undo history;
  - a recovered copy keeps its history;
  - delete the last layer that uses an image, close, reopen and undo: the image is back;
  - a failed step write leaves editing and saving working.

## Acceptance scenarios

1. Change one node of a 40-screen design and undo. Only that screen is laid out and painted again, the step holds only that node's line, and the history's memory does not grow with the design's size.
2. Make 20 edits, quit and reopen. Undo walks back all 20, each with its label.
3. Make edits, quit, check out another version of the file with git, and reopen. Undo is unavailable.
4. Force-quit mid-session and reopen. Undo works back from the last saved or recovered state.
5. Rename a design. Its undo history follows it.
6. Edit a design with `blueline-cli` while the app is closed, then reopen it in the app. Undo is unavailable.
7. Drag a layer continuously for over 30 seconds, so an autosave lands mid-drag. The app keeps running, and the drag is one undo step.

## Not in this plan

- The prune feature. Until it exists, 20 saved states are kept.
- Undo history on disk for tool-host and CLI sessions, and two app processes editing the same design. Revisit both with the daemon plan (`docs/plans/daemon-coordination.md`), where one process owns each design.
- Incremental ID and ref validation: `validate` still walks every node on each edit.
- `Relayout` copying its whole-design indexes on each edit (`internal/ble/layout.go:197`).
- Splitting a design into one file per screen.
