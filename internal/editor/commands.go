package editor

import (
	"blueline/internal/markup"
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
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

func (sc shortcut) accelerator() string {
	var parts []string
	if sc.mods&ui.Cmd != 0 {
		parts = append(parts, "CmdOrCtrl")
	}
	if sc.mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	if sc.mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	switch {
	case sc.key >= ui.KeyA && sc.key <= ui.KeyZ:
		parts = append(parts, string(rune('A'+sc.key-ui.KeyA)))
	case sc.key == ui.KeyComma:
		parts = append(parts, ",")
	default:
		panic("shortcut has no menu accelerator spelling")
	}
	return strings.Join(parts, "+")
}

// command is one user action reachable from the menu, the keyboard or both.
// A command with a label appears in the menu; its first key is the menu
// accelerator. Commands with a window action instead of run are menu-only.
type command struct {
	id     string
	label  string
	keys   []shortcut
	run    func(cv *canvas, c *ui.Context)
	window func(w *mygo.Window)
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

func init() {
	commands = []command{
		{
			id: "present", keys: []shortcut{ignoring(plain(ui.KeyF5), ui.Cmd|anyMods)},
			run: func(cv *canvas, _ *ui.Context) { cv.startPresent() },
		},

		{
			id: "undo", keys: []shortcut{ignoring(cmdKey(ui.KeyZ), ui.Alt)},
			run: func(cv *canvas, _ *ui.Context) { cv.WS.Undo() },
		},
		{
			id: "redo", keys: []shortcut{ignoring(cmdShiftKey(ui.KeyZ), ui.Alt), ignoring(cmdKey(ui.KeyY), anyMods)},
			run: func(cv *canvas, _ *ui.Context) { cv.WS.Redo() },
		},
		{
			id: "compareBefore", label: "Compare with Before",
			run: func(cv *canvas, _ *ui.Context) { cv.startCompare() },
		},
		{
			id: "selectAll", keys: []shortcut{ignoring(cmdKey(ui.KeyA), ui.Shift)},
			run: func(cv *canvas, _ *ui.Context) { cv.selectAll() },
		},
		{
			id: "copy", keys: []shortcut{cmdKey(ui.KeyC)},
			run: func(cv *canvas, _ *ui.Context) { cv.copySelection(false) },
		},
		{
			id: "cut", keys: []shortcut{ignoring(cmdKey(ui.KeyX), ui.Shift)},
			run: func(cv *canvas, _ *ui.Context) { cv.copySelection(true) },
		},
		{
			id: "paste", keys: []shortcut{cmdKey(ui.KeyV)},
			run: func(cv *canvas, c *ui.Context) { cv.pasteAtSelection(c) },
		},
		{
			id: "pasteReplace", keys: []shortcut{ignoring(cmdShiftKey(ui.KeyR), ui.Alt)},
			run: func(cv *canvas, c *ui.Context) { cv.paste(c, true) },
		},
		{
			id: "copyAsPNG", label: "Copy as PNG", keys: []shortcut{cmdShiftKey(ui.KeyC)},
			run: func(cv *canvas, _ *ui.Context) { cv.copyAsPNG() },
		},
		{
			id: "copyAsHTML", label: "Copy as HTML", keys: []shortcut{cmdAltKey(ui.KeyC)},
			run: func(cv *canvas, _ *ui.Context) { cv.copyAsHTML() },
		},
		{
			id: "copyAsReact", label: "Copy as React", keys: []shortcut{altKey(ui.KeyR)},
			run: func(cv *canvas, _ *ui.Context) { cv.copyAsReact(markup.ModeReact) },
		},
		{
			id: "copyAsTailwindReact", label: "Copy as Tailwind React", keys: []shortcut{altKey(ui.KeyT)},
			run: func(cv *canvas, _ *ui.Context) { cv.copyAsReact(markup.ModeReactTailwind) },
		},
		{id: "union", label: "Union", run: func(cv *canvas, _ *ui.Context) { cv.CombineSelection("union") }},
		{id: "subtract", label: "Subtract", run: func(cv *canvas, _ *ui.Context) { cv.CombineSelection("subtract") }},
		{id: "intersect", label: "Intersect", run: func(cv *canvas, _ *ui.Context) { cv.CombineSelection("intersect") }},
		{id: "exclude", label: "Exclude", run: func(cv *canvas, _ *ui.Context) { cv.CombineSelection("exclude") }},
		{id: "outlineStroke", label: "Outline Stroke", run: func(cv *canvas, _ *ui.Context) { cv.OutlineSelection() }},

		{
			id: "dashboard", label: "Dashboard", keys: []shortcut{cmdShiftKey(ui.KeyD)},
			window: func(*mygo.Window) { openDashboard() },
		},
		{
			id: "settings", label: "Settings…", keys: []shortcut{cmdKey(ui.KeyComma)},
			window: func(*mygo.Window) { openSettings() },
		},
		{
			// Closes the design shown, not the window of the project's
			// designs; other windows close.
			id: "closeTab", label: "Close Tab", keys: []shortcut{cmdKey(ui.KeyW)},
			window: func(w *mygo.Window) {
				if app := editorFor(w); app != nil {
					app.doc.Close()
				} else if w != nil {
					w.Close()
				}
			},
		},
		{
			id: "browser", label: "Browser", keys: []shortcut{cmdShiftKey(ui.KeyB)},
			window: func(w *mygo.Window) {
				if app := editorFor(w); app != nil {
					app.toggleBrowser()
					w.Invalidate()
				}
			},
		},

		{
			id: "duplicate", keys: []shortcut{ignoring(cmdKey(ui.KeyD), ui.Shift)},
			run: func(cv *canvas, _ *ui.Context) { cv.duplicate() },
		},
		{
			id: "wrapFrame", keys: []shortcut{ignoring(cmdAltKey(ui.KeyG), ui.Shift)},
			run: func(cv *canvas, _ *ui.Context) { cv.wrapFrame() },
		},
		{
			id: "group", keys: []shortcut{cmdKey(ui.KeyG)},
			run: func(cv *canvas, _ *ui.Context) { cv.groupSelection() },
		},
		{
			id: "ungroup", keys: []shortcut{cmdShiftKey(ui.KeyG)},
			run: func(cv *canvas, _ *ui.Context) { cv.ungroup() },
		},
		{
			id: "createComponent", keys: []shortcut{ignoring(cmdAltKey(ui.KeyK), ui.Shift)},
			run: func(cv *canvas, _ *ui.Context) { cv.createComponent() },
		},
		{
			id: "detachInstance", keys: []shortcut{ignoring(cmdAltKey(ui.KeyX), ui.Shift)},
			run: func(cv *canvas, _ *ui.Context) { cv.detachInstance() },
		},
		{
			id: "replaceInsideInstance", keys: []shortcut{{key: ui.KeyR, mods: ui.Shift | ui.Alt}},
			run: func(cv *canvas, c *ui.Context) { cv.replaceInsideInstance(c.ReadClipboard()) },
		},
		{
			id: "bringForward", keys: []shortcut{ignoring(plain(ui.KeyBracketRight), ui.Cmd|anyMods)},
			run: func(cv *canvas, _ *ui.Context) { cv.reorder(1) },
		},
		{
			id: "sendBackward", keys: []shortcut{ignoring(plain(ui.KeyBracketLeft), ui.Cmd|anyMods)},
			run: func(cv *canvas, _ *ui.Context) { cv.reorder(-1) },
		},

		{
			id: "autoLayout", keys: []shortcut{shiftKey(ui.KeyA)},
			run: func(cv *canvas, _ *ui.Context) { cv.setFlex(true) },
		},
		{
			id: "removeAutoLayout", keys: []shortcut{ignoring(shortcut{key: ui.KeyA, mods: ui.Shift | ui.Alt}, ui.Cmd)},
			run: func(cv *canvas, _ *ui.Context) { cv.setFlex(false) },
		},
		{
			id: "flipHorizontal", keys: []shortcut{ignoring(shiftKey(ui.KeyH), ui.Alt)},
			run: func(cv *canvas, _ *ui.Context) { cv.flip(true) },
		},
		{
			id: "flipVertical", keys: []shortcut{ignoring(shiftKey(ui.KeyV), ui.Alt)},
			run: func(cv *canvas, _ *ui.Context) { cv.flip(false) },
		},
		{
			id: "alignTop", keys: []shortcut{ignoring(altKey(ui.KeyW), ui.Shift)},
			run: func(cv *canvas, _ *ui.Context) { cv.alignSelection("top") },
		},
		{
			id: "alignLeft", keys: []shortcut{altKey(ui.KeyA)},
			run: func(cv *canvas, _ *ui.Context) { cv.alignSelection("left") },
		},
		{
			id: "alignBottom", keys: []shortcut{ignoring(altKey(ui.KeyS), ui.Shift)},
			run: func(cv *canvas, _ *ui.Context) { cv.alignSelection("bottom") },
		},
		{
			id: "alignRight", keys: []shortcut{ignoring(altKey(ui.KeyD), ui.Shift)},
			run: func(cv *canvas, _ *ui.Context) { cv.alignSelection("right") },
		},
		{
			id: "alignHCenter", keys: []shortcut{altKey(ui.KeyH)},
			run: func(cv *canvas, _ *ui.Context) { cv.alignSelection("hcenter") },
		},
		{
			id: "alignVCenter", keys: []shortcut{altKey(ui.KeyV)},
			run: func(cv *canvas, _ *ui.Context) { cv.alignSelection("vcenter") },
		},

		{
			id: "zoomFitAll", keys: []shortcut{ignoring(shiftKey(ui.Key1), ui.Cmd|ui.Alt)},
			run: func(cv *canvas, _ *ui.Context) { cv.zoomFitAll() },
		},
		{
			id: "zoomFitSelection", keys: []shortcut{ignoring(shiftKey(ui.Key2), ui.Cmd|ui.Alt)},
			run: func(cv *canvas, _ *ui.Context) { cv.zoomFitSel() },
		},
		{
			id: "zoomActual", keys: []shortcut{ignoring(cmdKey(ui.Key0), anyMods)},
			run: func(cv *canvas, _ *ui.Context) { cv.zoomCentre(1 / cv.zoom) },
		},
		{
			id: "zoomIn", keys: []shortcut{ignoring(cmdKey(ui.KeyEqual), anyMods)},
			run: func(cv *canvas, _ *ui.Context) { cv.zoomCentre(math.Exp(0.2)) },
		},
		{
			id: "zoomOut", keys: []shortcut{ignoring(cmdKey(ui.KeyMinus), anyMods)},
			run: func(cv *canvas, _ *ui.Context) { cv.zoomCentre(1 / math.Exp(0.2)) },
		},

		{
			id: "pixelGrid", keys: []shortcut{ignoring(cmdKey(ui.KeyQuote), ui.Alt)},
			run: func(cv *canvas, _ *ui.Context) {
				appPrefs.PixelGrid = !appPrefs.PixelGrid
				appPrefs.save()
			},
		},
		{
			id: "snapToPixel", keys: []shortcut{ignoring(cmdShiftKey(ui.KeyQuote), ui.Alt)},
			run: func(cv *canvas, _ *ui.Context) {
				appPrefs.SnapPixel = !appPrefs.SnapPixel
				appPrefs.save()
				cv.Status = map[bool]string{true: "Snap to pixel on", false: "Snap to pixel off"}[appPrefs.SnapPixel]
			},
		},
	}
	for n, key := range [...]ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9} {
		commands = append(commands, command{
			id: fmt.Sprintf("project%d", n+1), keys: []shortcut{cmdKey(key)},
			run: func(*canvas, *ui.Context) { switchToProjectNumber(n + 1) },
		})
	}
	if captureSupported {
		commands = append(commands, command{
			id: "captureWindow", label: "Capture Window…", keys: []shortcut{cmdShiftKey(ui.KeyI)},
			run: func(cv *canvas, _ *ui.Context) { cv.captureWindow() },
		})
	}
}

func keyCommand(ev ui.InputEvent) *command {
	for i := range commands {
		c := &commands[i]
		if c.run == nil {
			continue
		}
		for _, sc := range c.keys {
			if sc.matches(ev) {
				return c
			}
		}
	}
	return nil
}

func menuItem(id string) *mygo.MenuItem {
	for i := range commands {
		c := &commands[i]
		if c.id != id {
			continue
		}
		item := &mygo.MenuItem{Label: c.label}
		if len(c.keys) > 0 {
			item.Accelerator = c.keys[0].accelerator()
		}
		if c.window != nil {
			item.Click = func(_ *mygo.MenuItem, w *mygo.Window) { c.window(w) }
		} else {
			item.Click = func(_ *mygo.MenuItem, w *mygo.Window) {
				commandFromMenu(w, func(cv *canvas) { c.run(cv, nil) })
			}
		}
		return item
	}
	panic("no command " + id)
}
