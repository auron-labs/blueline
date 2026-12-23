package editor

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

// withPrefs is an app whose preferences are kept in a prefs.json of the test's own.
func withPrefs(t *testing.T) (sh *shell, file string) {
	t.Helper()
	file = filepath.Join(t.TempDir(), "prefs.json")
	return newShellWith(loadPrefs(file)), file
}

func TestShortcutAcceleratorsRoundTrip(t *testing.T) {
	for key := range keyNames {
		for _, mods := range []ui.Modifiers{0, ui.Cmd, ui.Cmd | ui.Shift | ui.Alt, ui.Alt | ui.Shift} {
			sc := shortcut{key: key, mods: mods}
			got, err := parseShortcut(sc.accelerator())
			if err != nil || got != sc {
				t.Fatalf("%q parsed as %+v, %v; want %+v", sc.accelerator(), got, err, sc)
			}
		}
	}
	for _, bad := range []string{"", "Ctrl+K", "CmdOrCtrl+Escape", "Shift+"} {
		if _, err := parseShortcut(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestChosenShortcutReplacesTheDefaults(t *testing.T) {
	sh, file := withPrefs(t)
	dup := commandByID("duplicate")
	j := cmdShiftKey(ui.KeyJ)
	if err := sh.setShortcut(dup, &j); err != nil {
		t.Fatal(err)
	}
	if c := sh.prefs.keyCommand(ui.InputEvent{Key: ui.KeyJ, Mods: ui.Cmd | ui.Shift}); c != dup {
		t.Errorf("⌘⇧J runs %v, want duplicate", c)
	}
	if c := sh.prefs.keyCommand(ui.InputEvent{Key: ui.KeyD, Mods: ui.Cmd}); c != nil {
		t.Errorf("⌘D still runs %s", c.id)
	}
	if !strings.Contains(sh.prefs.shortcutReference(), j.String()+" duplicate") {
		t.Error("shortcut help does not show the new key")
	}

	if saved := loadPrefs(file).Shortcuts; saved["duplicate"] != "CmdOrCtrl+Shift+J" {
		t.Errorf("saved shortcuts = %v", saved)
	}

	if err := sh.setShortcut(dup, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := sh.prefs.Shortcuts["duplicate"]; ok || sh.prefs.keyCommand(ui.InputEvent{Key: ui.KeyD, Mods: ui.Cmd}) != dup {
		t.Error("reset did not give duplicate back ⌘D")
	}
}

func TestShortcutTakenElsewhereIsRefused(t *testing.T) {
	sh, _ := withPrefs(t)
	group := commandByID("group")
	for _, tc := range []struct {
		sc   shortcut
		want string
	}{
		{cmdKey(ui.KeyD), "used by Duplicate"},
		{plain(ui.KeyV), "used by Select Tool"},
		{cmdKey(ui.KeyB), "used by Bold"},
		{cmdKey(ui.Key3), "used by Switch project"},
		{plain(ui.KeyZ), "used by Zoom (hold Z)"},
	} {
		err := sh.setShortcut(group, &tc.sc)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", tc.sc, err, tc.want)
		}
	}
	if len(sh.prefs.Shortcuts) != 0 {
		t.Errorf("refused shortcuts were saved: %v", sh.prefs.Shortcuts)
	}

	// Resetting to a default another command has taken since is refused too.
	dup := commandByID("duplicate")
	j := cmdKey(ui.KeyJ)
	if err := sh.setShortcut(dup, &j); err != nil {
		t.Fatal(err)
	}
	d := cmdKey(ui.KeyD)
	if err := sh.setShortcut(group, &d); err != nil {
		t.Fatal(err)
	}
	if err := sh.setShortcut(dup, nil); err == nil || !strings.Contains(err.Error(), "used by Group") {
		t.Errorf("reset err = %v", err)
	}
}

func TestSettingsRecordsAShortcut(t *testing.T) {
	sh, _ := withPrefs(t)
	w := testWindow(&editorWindow{sh: sh, dash: &dashboard{}, home: true, settings: true})
	w.prefs.tab = "Keyboard"
	tt := newTester(w.settingsView, 1440, 6000)
	if err := tt.Click("Change shortcut for Duplicate"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyG)
	if !tt.HasText(cmdKey(ui.KeyG).String() + " is already used by Group. Press other keys, or Esc to cancel.") {
		t.Fatalf("no conflict shown; texts %q", tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyJ)
	if got := sh.prefs.Shortcuts["duplicate"]; got != "CmdOrCtrl+Alt+J" {
		t.Fatalf("duplicate saved as %q", got)
	}
	// With only Duplicate listed, its keys are the ones drawn.
	w.prefs.search = "Duplicate"
	settle(tt)
	for _, key := range cmdAltKey(ui.KeyJ).caps() {
		if !tt.HasText(key) {
			t.Errorf("the new shortcut's %s key is not shown; texts %q", key, tt.Texts())
		}
	}
	if err := tt.Click("Reset shortcut for Duplicate"); err != nil {
		t.Fatal(err)
	}
	if _, ok := sh.prefs.Shortcuts["duplicate"]; ok {
		t.Error("reset kept the chosen shortcut")
	}
}

func TestResetAllShortcutsFreesSwappedKeys(t *testing.T) {
	sh, _ := withPrefs(t)
	dup, group := commandByID("duplicate"), commandByID("group")
	d, g := cmdKey(ui.KeyD), cmdKey(ui.KeyG)
	// Swapping two commands' keys goes through a free key, then each takes the other's.
	free := cmdKey(ui.KeyJ)
	for _, step := range []struct {
		c  *command
		sc shortcut
	}{{dup, free}, {group, d}, {dup, g}} {
		if err := sh.setShortcut(step.c, &step.sc); err != nil {
			t.Fatal(err)
		}
	}
	// Neither command can take its default while the other holds it, one at a time.
	if sh.setShortcut(dup, nil) == nil || sh.setShortcut(group, nil) == nil {
		t.Fatal("a swapped command was reset on its own")
	}
	sh.resetShortcuts()
	if len(sh.prefs.Shortcuts) != 0 || sh.prefs.keyCommand(ui.InputEvent{Key: ui.KeyD, Mods: ui.Cmd}) != dup || sh.prefs.keyCommand(ui.InputEvent{Key: ui.KeyG, Mods: ui.Cmd}) != group {
		t.Errorf("reset all left %v", sh.prefs.Shortcuts)
	}
}

func TestEveryCommandHasAShortcutGroup(t *testing.T) {
	for i := range commands {
		if g := shortcutGroupOf(&commands[i]); g == "Other" {
			t.Errorf("%s is in no group of the Keyboard page", commands[i].id)
		}
	}
}
