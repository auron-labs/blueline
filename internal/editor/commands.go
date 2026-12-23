package editor

import (
	"blueline/internal/markup"
	"math"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/ui"
)

// shortcut is a key chord. mods are the Cmd, Shift and Alt modifiers that must
// be held; any of those three not in mods or ignore must be absent. Modifiers
// in ignore may be either way. Other modifiers never matter.
type shortcut struct {
	key    ui.Key
	mods   ui.Modifiers
	ignore ui.Modifiers
}

const anyMods = ui.Shift | ui.Alt

func (sc shortcut) matches(ev ui.InputEvent) bool {
	if ev.Key != sc.key {
		return false
	}
	for _, m := range [...]ui.Modifiers{ui.Cmd, ui.Shift, ui.Alt} {
		if sc.ignore&m == 0 && (ev.Mods&m != 0) != (sc.mods&m != 0) {
			return false
		}
	}
	return true
}

// command is one user action reachable from the menu, the keyboard or both.
// label names it in the menu and Settings; keys are its default shortcuts,
// which Settings can replace, and the first is the menu accelerator.
// Commands with a window action instead of run are menu-only; with both, the
// menu takes the window action and the key runs run. try is run for
// a command that applies only to some selections: it reports whether it did
// anything, and the key goes on to the canvas when it did not. A global
// command's key works while another app is in front.
type command struct {
	id     string
	label  string
	keys   []shortcut
	run    func(cv *canvas)
	try    func(cv *canvas) bool
	window func(w *mygo.Window)
	global bool
}

// do runs the command on cv and reports whether it did anything.
func (c *command) do(cv *canvas) bool {
	if c.try != nil {
		return c.try(cv)
	}
	if c.run != nil {
		c.run(cv)
		return true
	}
	return false
}

func plain(key ui.Key) shortcut       { return shortcut{key: key} }
func cmdKey(key ui.Key) shortcut      { return shortcut{key: key, mods: ui.Cmd} }
func shiftKey(key ui.Key) shortcut    { return shortcut{key: key, mods: ui.Shift} }
func altKey(key ui.Key) shortcut      { return shortcut{key: key, mods: ui.Alt} }
func cmdShiftKey(key ui.Key) shortcut { return shortcut{key: key, mods: ui.Cmd | ui.Shift} }

func cmdAltKey(key ui.Key) shortcut                 { return shortcut{key: key, mods: ui.Cmd | ui.Alt} }
func ignoring(sc shortcut, m ui.Modifiers) shortcut { sc.ignore = m; return sc }

// commands lists every shortcut-bound or menu command. No two commands with
// a run action may claim the same key press.
var commands []command

func init() { //nolint:gochecknoinits // the closures refer back to commands through the key-handling call graph
	commands = append(toolCommands(), textCommands...)
	commands = append(commands, []command{
		{
			id: "present", label: "Present", keys: []shortcut{ignoring(plain(ui.KeyF5), ui.Cmd|anyMods)},
			run: func(cv *canvas) { cv.startPresent() },
		},

		{
			id: "undo", label: "Undo", keys: []shortcut{ignoring(cmdKey(ui.KeyZ), ui.Alt)},
			run: func(cv *canvas) { cv.WS.Undo() },
		},
		{
			id: "redo", label: "Redo", keys: []shortcut{ignoring(cmdShiftKey(ui.KeyZ), ui.Alt), ignoring(cmdKey(ui.KeyY), anyMods)},
			run: func(cv *canvas) { cv.WS.Redo() },
		},
		{
			id: "compareBefore", label: "Compare with Before",
			run: func(cv *canvas) { cv.startCompare() },
		},
		{
			id: "selectAll", label: "Select All", keys: []shortcut{ignoring(cmdKey(ui.KeyA), ui.Shift)},
			run: func(cv *canvas) { cv.selectAll() },
		},
		{
			id: "find", label: "Find…", keys: []shortcut{cmdKey(ui.KeyF)},
			run: (*canvas).openFind,
			// The menu takes the key over the whole window, so it finds in
			// whatever the editor shows (see editorApp.openFind), or on Home.
			window: func(w *mygo.Window) {
				if app := editorFor(w); app != nil {
					update(w, app.openFind)
				} else if appWindow != nil && appWindow.win == w && !appWindow.settings {
					update(w, appWindow.dash.focusProjectSearch)
				}
			},
		},
		{
			id: "copy", label: "Copy", keys: []shortcut{cmdKey(ui.KeyC)},
			run: func(cv *canvas) { cv.copySelection(false) },
		},
		{
			id: "cut", label: "Cut", keys: []shortcut{ignoring(cmdKey(ui.KeyX), ui.Shift)},
			run: func(cv *canvas) { cv.copySelection(true) },
		},
		{
			id: "paste", label: "Paste", keys: []shortcut{cmdKey(ui.KeyV)},
			run: func(cv *canvas) { cv.pasteAtSelection() },
		},
		{
			id: "pasteReplace", label: "Paste to Replace", keys: []shortcut{ignoring(cmdShiftKey(ui.KeyR), ui.Alt)},
			run: func(cv *canvas) { cv.paste(true) },
		},
		{
			id: "copyAsPNG", label: "Copy as PNG", keys: []shortcut{cmdShiftKey(ui.KeyC)},
			run: func(cv *canvas) { cv.copyAsPNG() },
		},
		{
			id: "copyAsHTML", label: "Copy as HTML", keys: []shortcut{cmdAltKey(ui.KeyC)},
			run: func(cv *canvas) { cv.copyAsHTML() },
		},
		{
			id: "copyAsReact", label: "Copy as React", keys: []shortcut{altKey(ui.KeyR)},
			run: func(cv *canvas) { cv.copyAsReact(markup.ModeReact) },
		},
		{
			id: "copyAsTailwindReact", label: "Copy as Tailwind React", keys: []shortcut{altKey(ui.KeyT)},
			run: func(cv *canvas) { cv.copyAsReact(markup.ModeReactTailwind) },
		},
		{id: "union", label: "Union", run: func(cv *canvas) { cv.CombineSelection("union") }},
		{id: "subtract", label: "Subtract", run: func(cv *canvas) { cv.CombineSelection("subtract") }},
		{id: "intersect", label: "Intersect", run: func(cv *canvas) { cv.CombineSelection("intersect") }},
		{id: "exclude", label: "Exclude", run: func(cv *canvas) { cv.CombineSelection("exclude") }},
		{id: "outlineStroke", label: "Outline Stroke", run: func(cv *canvas) { cv.OutlineSelection() }},

		{
			id: "home", label: "Home", keys: []shortcut{cmdShiftKey(ui.KeyD)},
			window: func(*mygo.Window) { openDashboard() },
		},
		{
			id: "settings", label: "Settings…", keys: []shortcut{cmdKey(ui.KeyComma)},
			window: func(*mygo.Window) { openSettings() },
		},
		{
			// Closes the design shown, not the app window, which Home
			// keeps open; other windows close.
			id: "closeTab", label: "Close Design", keys: []shortcut{cmdKey(ui.KeyW)},
			window: func(w *mygo.Window) {
				if app := editorFor(w); app != nil {
					app.doc.Close()
				} else if w != nil && (appWindow == nil || w != appWindow.win) {
					w.Close()
				}
			},
		},
		{
			id: "leftPanel", label: "Toggle Left Panel", keys: []shortcut{cmdKey(ui.KeyBackslash)},
			run: func(cv *canvas) { cv.showLayers = !cv.showLayers },
		},
		{
			id: "browser", label: "Browser", keys: []shortcut{cmdShiftKey(ui.KeyB)},
			window: func(w *mygo.Window) {
				if app := editorFor(w); app != nil {
					app.toggleBrowser()
					refreshViews()
				}
			},
		},

		{
			id: "duplicate", label: "Duplicate", keys: []shortcut{ignoring(cmdKey(ui.KeyD), ui.Shift)},
			run: func(cv *canvas) { cv.duplicate() },
		},
		{
			id: "wrapFrame", label: "Wrap in Frame", keys: []shortcut{ignoring(cmdAltKey(ui.KeyG), ui.Shift)},
			run: func(cv *canvas) { cv.wrapFrame() },
		},
		{
			id: "group", label: "Group", keys: []shortcut{cmdKey(ui.KeyG)},
			run: func(cv *canvas) { cv.groupSelection() },
		},
		{
			id: "ungroup", label: "Ungroup", keys: []shortcut{cmdShiftKey(ui.KeyG)},
			run: func(cv *canvas) { cv.ungroup() },
		},
		{
			id: "createComponent", label: "Create Component", keys: []shortcut{ignoring(cmdAltKey(ui.KeyK), ui.Shift)},
			run: func(cv *canvas) { cv.createComponent() },
		},
		{
			id: "detachInstance", label: "Detach Instance", keys: []shortcut{ignoring(cmdAltKey(ui.KeyX), ui.Shift)},
			run: func(cv *canvas) { cv.detachInstance() },
		},
		{
			id: "replaceInsideInstance", label: "Replace Inside Instance", keys: []shortcut{{key: ui.KeyR, mods: ui.Shift | ui.Alt}},
			run: func(cv *canvas) {
				cv.replaceInsideInstance(ui.Current().Clipboard().Text())
			},
		},
		{
			id: "bringForward", label: "Bring Forward", keys: []shortcut{ignoring(plain(ui.KeyBracketRight), ui.Cmd|anyMods)},
			run: func(cv *canvas) { cv.reorder(1) },
		},
		{
			id: "sendBackward", label: "Send Backward", keys: []shortcut{ignoring(plain(ui.KeyBracketLeft), ui.Cmd|anyMods)},
			run: func(cv *canvas) { cv.reorder(-1) },
		},

		{
			id: "autoLayout", label: "Add Auto Layout", keys: []shortcut{shiftKey(ui.KeyA)},
			run: func(cv *canvas) { cv.setFlex(true) },
		},
		{
			id: "removeAutoLayout", label: "Remove Auto Layout", keys: []shortcut{ignoring(shortcut{key: ui.KeyA, mods: ui.Shift | ui.Alt}, ui.Cmd)},
			run: func(cv *canvas) { cv.setFlex(false) },
		},
		{
			id: "flipHorizontal", label: "Flip Horizontal", keys: []shortcut{ignoring(shiftKey(ui.KeyH), ui.Alt)},
			run: func(cv *canvas) { cv.flip(true) },
		},
		{
			id: "flipVertical", label: "Flip Vertical", keys: []shortcut{ignoring(shiftKey(ui.KeyV), ui.Alt)},
			run: func(cv *canvas) { cv.flip(false) },
		},
		{
			id: "alignTop", label: "Align Top", keys: []shortcut{ignoring(altKey(ui.KeyW), ui.Shift)},
			run: func(cv *canvas) { cv.alignSelection("top") },
		},
		{
			id: "alignLeft", label: "Align Left", keys: []shortcut{altKey(ui.KeyA)},
			run: func(cv *canvas) { cv.alignSelection("left") },
		},
		{
			id: "alignBottom", label: "Align Bottom", keys: []shortcut{ignoring(altKey(ui.KeyS), ui.Shift)},
			run: func(cv *canvas) { cv.alignSelection("bottom") },
		},
		{
			id: "alignRight", label: "Align Right", keys: []shortcut{ignoring(altKey(ui.KeyD), ui.Shift)},
			run: func(cv *canvas) { cv.alignSelection("right") },
		},
		{
			id: "alignHCenter", label: "Align Horizontal Centres", keys: []shortcut{altKey(ui.KeyH)},
			run: func(cv *canvas) { cv.alignSelection("hcenter") },
		},
		{
			id: "alignVCenter", label: "Align Vertical Centres", keys: []shortcut{altKey(ui.KeyV)},
			run: func(cv *canvas) { cv.alignSelection("vcenter") },
		},

		{
			id: "zoomFitAll", label: "Zoom to Fit", keys: []shortcut{ignoring(shiftKey(ui.Key1), ui.Cmd|ui.Alt)},
			run: func(cv *canvas) { cv.zoomFitAll() },
		},
		{
			id: "zoomFitSelection", label: "Zoom to Selection", keys: []shortcut{ignoring(shiftKey(ui.Key2), ui.Cmd|ui.Alt)},
			run: func(cv *canvas) { cv.zoomFitSel() },
		},
		{
			id: "zoomActual", label: "Zoom to 100%", keys: []shortcut{ignoring(cmdKey(ui.Key0), anyMods)},
			run: func(cv *canvas) { cv.zoomCentre(1 / cv.zoom) },
		},
		{
			id: "zoomIn", label: "Zoom In", keys: []shortcut{ignoring(cmdKey(ui.KeyEqual), anyMods)},
			run: func(cv *canvas) { cv.zoomCentre(math.Exp(0.2)) },
		},
		{
			id: "zoomOut", label: "Zoom Out", keys: []shortcut{ignoring(cmdKey(ui.KeyMinus), anyMods)},
			run: func(cv *canvas) { cv.zoomCentre(1 / math.Exp(0.2)) },
		},

		{
			id: "pixelGrid", label: "Pixel Grid", keys: []shortcut{ignoring(cmdKey(ui.KeyQuote), ui.Alt)},
			run: func(_ *canvas) {
				appPrefs.PixelGrid = !appPrefs.PixelGrid
				appPrefs.save()
			},
		},
		{
			id: "snapToPixel", label: "Snap to Pixel", keys: []shortcut{ignoring(cmdShiftKey(ui.KeyQuote), ui.Alt)},
			run: func(cv *canvas) {
				appPrefs.SnapPixel = !appPrefs.SnapPixel
				appPrefs.save()
				cv.Status = map[bool]string{true: "Snap to pixel on", false: "Snap to pixel off"}[appPrefs.SnapPixel]
			},
		},
	}...)
	if captureSupported {
		commands = append(commands, command{
			id: "captureWindow", label: "Capture Window…", keys: []shortcut{captureKey}, global: captureGlobal,
			run: func(cv *canvas) { cv.captureWindow() },
		})
	}
}

// toolCommands choose each tool by its key.
func toolCommands() []command {
	tools := make([]command, len(toolOrder))
	for i, t := range toolOrder {
		tools[i] = command{
			id: "tool." + strings.ToLower(t.label), label: t.label + " Tool", keys: []shortcut{plain(t.key)},
			run: func(cv *canvas) {
				if cv.pen.active() {
					cv.commitPen()
				}
				cv.chooseTool(t.kind)
			},
		}
	}
	return tools
}

// keyCommand is the command a key press in the canvas runs. Global commands
// take their key before it reaches the window.
func keyCommand(ev ui.InputEvent) *command {
	for i := range commands {
		c := &commands[i]
		if c.run == nil && c.try == nil || c.global {
			continue
		}
		for _, sc := range c.shortcuts() {
			if sc.matches(ev) {
				return c
			}
		}
	}
	return nil
}

func menuItem(id string) *mygo.MenuItem {
	c := commandByID(id)
	if c == nil {
		panic("no command " + id)
	}
	item := &mygo.MenuItem{Label: c.label}
	if keys := c.shortcuts(); len(keys) > 0 {
		item.Accelerator = keys[0].accelerator()
	}
	if c.window != nil {
		item.Click = func(_ *mygo.MenuItem, w *mygo.Window) { c.window(w) }
	} else {
		item.Click = func(_ *mygo.MenuItem, w *mygo.Window) {
			commandFromMenu(w, func(cv *canvas) { c.do(cv) })
		}
	}
	return item
}
