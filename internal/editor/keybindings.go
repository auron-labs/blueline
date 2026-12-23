package editor

// keybindings.go: the keys people choose for commands in Settings, saved in
// prefs.json as menu accelerators by command id.

import (
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/ui"
)

// keyNames spells the keys a shortcut can use as menu accelerators do.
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

func plain(key ui.Key) shortcut       { return shortcut{key: key} }
func cmdKey(key ui.Key) shortcut      { return shortcut{key: key, mods: ui.Cmd} }
func shiftKey(key ui.Key) shortcut    { return shortcut{key: key, mods: ui.Shift} }
func altKey(key ui.Key) shortcut      { return shortcut{key: key, mods: ui.Alt} }
func cmdShiftKey(key ui.Key) shortcut { return shortcut{key: key, mods: ui.Cmd | ui.Shift} }

func cmdAltKey(key ui.Key) shortcut                 { return shortcut{key: key, mods: ui.Cmd | ui.Alt} }
func ignoring(sc shortcut, m ui.Modifiers) shortcut { sc.ignore = m; return sc }

var keyNames = func() map[ui.Key]string {
	names := map[ui.Key]string{
		ui.KeyMinus: "-", ui.KeyEqual: "=", ui.KeyComma: ",", ui.KeyPeriod: ".", ui.KeySlash: "/",
		ui.KeySemicolon: ";", ui.KeyQuote: "'", ui.KeyBracketLeft: "[", ui.KeyBracketRight: "]",
		ui.KeyBackslash: "\\", ui.KeyBackquote: "`",
	}
	for k := ui.KeyA; k <= ui.KeyZ; k++ {
		names[k] = string(rune('A' + k - ui.KeyA))
	}
	for k := ui.Key0; k <= ui.Key9; k++ {
		names[k] = string(rune('0' + k - ui.Key0))
	}
	for k := ui.KeyF1; k <= ui.KeyF12; k++ {
		names[k] = "F" + strconv.Itoa(int(k-ui.KeyF1)+1)
	}
	return names
}()

var acceleratorMods = [...]struct {
	mod  ui.Modifiers
	name string
}{{ui.Cmd, "CmdOrCtrl"}, {ui.Shift, "Shift"}, {ui.Alt, "Alt"}}

func (sc shortcut) accelerator() string {
	var b strings.Builder
	for _, m := range acceleratorMods {
		if sc.mods&m.mod != 0 {
			b.WriteString(m.name + "+")
		}
	}
	return b.String() + keyNames[sc.key]
}

func parseShortcut(acc string) (shortcut, error) {
	parts := strings.Split(acc, "+")
	name := parts[len(parts)-1]
	var sc shortcut
	for _, p := range parts[:len(parts)-1] {
		i := 0
		for i < len(acceleratorMods) && acceleratorMods[i].name != p {
			i++
		}
		if i == len(acceleratorMods) {
			return sc, fmt.Errorf("unknown modifier %q in shortcut %q", p, acc)
		}
		sc.mods |= acceleratorMods[i].mod
	}
	for k, n := range keyNames {
		if n == name {
			sc.key = k
			return sc, nil
		}
	}
	return sc, fmt.Errorf("unknown key %q in shortcut %q", name, acc)
}

type namedModifier struct {
	mod  ui.Modifiers
	name string
}

// menuModifiers name the modifiers as menus show them, in the order they
// show them.
var menuModifiers = func() []namedModifier {
	if runtime.GOOS == "darwin" {
		return []namedModifier{{ui.Alt, "⌥"}, {ui.Shift, "⇧"}, {ui.Cmd, "⌘"}}
	}
	return []namedModifier{{ui.Cmd, "Ctrl"}, {ui.Alt, "Alt"}, {ui.Shift, "Shift"}}
}()

func modifierName(mod ui.Modifiers) string {
	for _, m := range menuModifiers {
		if m.mod == mod {
			return m.name
		}
	}
	return ""
}

// shortcutModifiers lists the modifiers a chosen shortcut can use.
func shortcutModifiers() string {
	return fmt.Sprintf("%s, %s and %s", modifierName(ui.Cmd), modifierName(ui.Alt), modifierName(ui.Shift))
}

// caps names the shortcut's keys as menus show them, the modifiers first.
func (sc shortcut) caps() []string {
	var caps []string
	for _, m := range menuModifiers {
		if sc.mods&m.mod != 0 {
			caps = append(caps, m.name)
		}
	}
	return append(caps, keyNames[sc.key])
}

// String is the shortcut as menus show it: "⌥⇧⌘K" on macOS and
// "Ctrl+Alt+Shift+K" elsewhere.
func (sc shortcut) String() string {
	separator := "+"
	if runtime.GOOS == "darwin" {
		separator = ""
	}
	return strings.Join(sc.caps(), separator)
}

// fixedShortcut is a key Blueline uses outside the command list, which no
// command may take.
type fixedShortcut struct {
	sc   shortcut
	name string
}

// The keys the app window and the File menu bind themselves.
var (
	newDesignKey   = cmdKey(ui.KeyN)
	newFolderKey   = cmdShiftKey(ui.KeyN)
	searchKey      = cmdKey(ui.KeyK)
	closeWindowKey = cmdShiftKey(ui.KeyW)
)

var fixedShortcuts = func() []fixedShortcut {
	fixed := make([]fixedShortcut, 0, 12+len(projectKeys))
	fixed = append(fixed,
		fixedShortcut{newDesignKey, "New design"},
		fixedShortcut{newFolderKey, "New folder"},
		fixedShortcut{searchKey, "Search projects and files"},
		fixedShortcut{cmdKey(ui.KeyO), "Open"},
		fixedShortcut{cmdKey(ui.KeyS), "Save"},
		fixedShortcut{cmdShiftKey(ui.KeyS), "Save as"},
		fixedShortcut{closeWindowKey, "Close Window"},
		fixedShortcut{cmdKey(ui.KeyQ), "Quit"},
		fixedShortcut{cmdKey(ui.KeyM), "Minimize"},
		fixedShortcut{cmdKey(ui.KeyH), "Hide Blueline"},
		fixedShortcut{ignoring(plain(ui.KeyZ), ui.Alt), "Zoom (hold Z)"},
		fixedShortcut{ignoring(plain(ui.KeyX), ui.Shift|ui.Alt), "Split path (while editing a path)"},
	)
	for _, k := range projectKeys {
		fixed = append(fixed, fixedShortcut{cmdKey(k), "Switch project"})
	}
	return fixed
}()

// shortcuts are the command's keys: the one chosen in Settings, else its
// defaults.
func (p *prefs) shortcuts(c *command) []shortcut {
	if acc, ok := p.Shortcuts[c.id]; ok {
		sc, _ := parseShortcut(acc) // prefs.json is validated as it loads
		return []shortcut{sc}
	}
	return c.keys
}

// defaultShortcutText is the command's keys before Settings changed them.
func defaultShortcutText(c *command) string {
	parts := make([]string, 0, len(c.keys))
	for _, sc := range c.keys {
		parts = append(parts, sc.String())
	}
	return strings.Join(parts, ", ")
}

// shortcutText is the command's keys as Settings and the shortcut help show
// them, or "" when it has none.
func (p *prefs) shortcutText(c *command) string {
	keys := p.shortcuts(c)
	parts := make([]string, 0, len(keys))
	for _, sc := range keys {
		parts = append(parts, sc.String())
	}
	return strings.Join(parts, ", ")
}

// onCommandKeys runs fn for each of the command's keys, pressed anywhere in
// the view being built, and follows the keys as Settings changes them.
func onCommandKeys(prefs *prefs, id string, fn func()) {
	c := commandByID(id)
	ui.DynamicOn(live(func() string { return prefs.shortcutText(c) }), func(string) {
		for _, sc := range prefs.shortcuts(c) {
			ui.Shortcut(sc.mods, sc.key, act(fn))
		}
	})
}

// commandItem is a popover menu item that runs the command, with its first
// key shown.
func commandItem(m *ui.Menu, label, id string, cv *canvas) *ui.MenuItem {
	c := commandByID(id)
	return commandShortcut(cv.sh.prefs, m.Item(label), id).OnClick(act(func() { c.do(cv) }))
}

// commandShortcut shows the command's first key by a popover menu item.
func commandShortcut(prefs *prefs, item *ui.MenuItem, id string) *ui.MenuItem {
	if keys := prefs.shortcuts(commandByID(id)); len(keys) > 0 {
		item.Shortcut(keys[0].mods, keys[0].key)
	}
	return item
}

func commandByID(id string) *command {
	for i := range commands {
		if commands[i].id == id {
			return &commands[i]
		}
	}
	return nil
}

// setShortcut gives the command sc, or its defaults when sc is nil, unless a
// key is already taken. It updates the menus and any system-wide shortcut.
func (sh *shell) setShortcut(c *command, sc *shortcut) error {
	keys := c.keys
	if sc != nil {
		keys = []shortcut{*sc}
	}
	for _, k := range keys {
		if err := sh.prefs.shortcutTaken(c, k); err != nil {
			return err
		}
	}
	prefs := sh.prefs
	old, had := prefs.Shortcuts[c.id]
	save := func(acc string, custom bool) {
		if custom {
			if prefs.Shortcuts == nil {
				prefs.Shortcuts = map[string]string{}
			}
			prefs.Shortcuts[c.id] = acc
		} else {
			delete(prefs.Shortcuts, c.id)
		}
	}
	sh.unregisterGlobal(c)
	if sc != nil && (len(c.keys) != 1 || c.keys[0] != *sc) {
		save(sc.accelerator(), true)
	} else {
		save("", false)
	}
	if err := sh.registerGlobal(c); err != nil {
		save(old, had)
		if again := sh.registerGlobal(c); again != nil {
			slog.Warn("restore system-wide shortcut", "command", c.id, "error", again)
		}
		return fmt.Errorf("another app is using %s", keys[0])
	}
	prefs.save()
	sh.setAppMenu()
	return nil
}

// resetShortcuts gives every command its default keys at once, so that
// commands which swapped keys do not each find the other's in the way.
func (sh *shell) resetShortcuts() {
	for i := range commands {
		sh.unregisterGlobal(&commands[i])
	}
	sh.prefs.Shortcuts = nil
	sh.registerGlobalShortcuts()
	sh.prefs.save()
	sh.setAppMenu()
}

// shortcutTaken reports which command or fixed key a press of sc already
// goes to. The modifiers a default ignores make it lenient, not a claim on
// those chords, so only sc's own chord is checked.
func (p *prefs) shortcutTaken(c *command, sc shortcut) error {
	press := ui.InputEvent{Key: sc.key, Mods: sc.mods}
	for i := range commands {
		other := &commands[i]
		if other == c {
			continue
		}
		for _, k := range p.shortcuts(other) {
			if k.matches(press) {
				return fmt.Errorf("%s is already used by %s", sc, strings.TrimSuffix(other.label, "…"))
			}
		}
	}
	for _, f := range fixedShortcuts {
		if f.sc.matches(press) {
			return fmt.Errorf("%s is already used by %s", sc, f.name)
		}
	}
	return nil
}

// registerGlobal binds a global command's key system-wide, so it works
// while another app is in front. It does the command in the design the app
// window shows.
func (sh *shell) registerGlobal(c *command) error {
	keys := sh.prefs.shortcuts(c)
	if !c.global || len(keys) == 0 {
		return nil
	}
	err := mygo.GlobalShortcut.Register(keys[0].accelerator(), func() {
		if sh.window != nil {
			sh.commandFromMenu(sh.window.win, func(cv *canvas) { c.run(cv) })
		}
	})
	if err != nil {
		return fmt.Errorf("register %s: %w", keys[0].accelerator(), err)
	}
	return nil
}

func (sh *shell) unregisterGlobal(c *command) {
	if keys := sh.prefs.shortcuts(c); c.global && len(keys) > 0 {
		mygo.GlobalShortcut.Unregister(keys[0].accelerator())
	}
}

// registerGlobalShortcuts binds every global command at launch. A key
// another app holds leaves that command to its menu item.
func (sh *shell) registerGlobalShortcuts() {
	for i := range commands {
		if err := sh.registerGlobal(&commands[i]); err != nil {
			slog.Warn("system-wide shortcut unavailable", "command", commands[i].id, "error", err)
		}
	}
}

// validShortcuts checks the shortcuts read from prefs.json.
func validShortcuts(m map[string]string) error {
	var errs []error
	for id, acc := range m {
		if _, err := parseShortcut(acc); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", id, err))
		}
	}
	return errors.Join(errs...)
}
