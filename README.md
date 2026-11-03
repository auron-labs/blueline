<img src="assets/icon.svg" width="64" height="64" alt="">

# Penpoc

A native desktop proof of concept of [pen.dev](https://pen.dev)'s canvas and reusable components, built with [auron-labs/mygo-framework](https://github.com/auron-labs/mygo-framework), MyGo, and Onevra. No browser frontend or JavaScript toolchain is required.

## Run

Install Go 1.27.3 and use a desktop session with the native libraries required by [MyGo](https://github.com/egoist/mygo). From this directory:

```sh
go run .
```

The window opens with a card and a button-shaped layer. Drag either layer to move it, or drag its bottom-right corner to resize. Drag empty space to pan. Scroll over the canvas to zoom around the pointer; toolbar controls also zoom and reset the view.

Use **Add rectangle** to create a layer. Select it in the canvas or Layers list, then use the inspector to change its name, text, position, size, visibility, and accent fill. Inspector inputs provide an alternative to pointer editing. Side panels scroll when their content exceeds the window.

## Try linked components

1. Select **Primary button**, then **Create component**.
2. Click its entry under **Components** twice to insert two linked instances.
3. Edit **Component master text** or **Master accent fill** in the inspector. Every instance without an override updates immediately.
4. Enable **Override style** on one instance, then edit its text or fill. The other instances continue to follow the master.

Each instance keeps its own position, size, name, and visibility. Deleting an instance leaves its master available in the component palette.

## Local storage

**Save** writes the document to `penpoc/document.db` beneath the operating system's user configuration directory (`$XDG_CONFIG_HOME`, or `~/.config` on Linux). Closing the window also saves. Restarting reloads the same workspace. A failed save displays an error and prevents closing; invalid stored documents cause a startup error instead of being overwritten. The bbolt store locks the workspace against concurrent app processes.

The framework supplies typed settings, validation, and the transactional bbolt storage adapter. The dependency is pinned to commit `9e436370a399`; its module declares `mygo-framework`, so `go.mod` maps that name to the GitHub repository with a versioned replacement. MyGo v0.7.4 and Onevra v0.2026.17 match the framework's dependencies.

## Check and build

```sh
go test ./...
go vet ./...
go build -o penpoc .
```

Tests cover linked component inheritance, isolated overrides, invalid references, canvas movement/resizing, zoom anchoring, and the UI's Add action. Run `./penpoc` to open the compiled application.

## Scope

See [the full parity checklist](TODO.md) for the staged work, source references, and acceptance checks needed to progress beyond this prototype.

This is an independent interaction prototype, not a pen.dev file-compatible implementation. Layers are rounded rectangles with text and two fill styles. Components are single-layer symbols with a whole-style override. There is one local workspace. It does not implement nested components, arbitrary vectors, undo/redo, snapping, Figma/HTML import, export, collaboration, or AI agents. The `.pen` format is not read or written. These are limits of this proof of concept, not claims of pen.dev feature parity.

Created in [T3 Code](https://t3.codes).
