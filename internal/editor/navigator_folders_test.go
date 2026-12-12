package editor

import (
	"blueline/internal/projects"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// sidebarTester shows w on Home, with its sidebar.
func sidebarTester(w *editorWindow) *ui.Tester {
	w.dash, w.home = &dashboard{}, true
	return newTester(w.view, 1440, 900)
}

func TestSearchListsMatchingDesignsUnderTheirFolders(t *testing.T) {
	w := &editorWindow{}
	scannedSpace(t, w, "Scratch.ble", "mobile/Runs.ble", "mobile/flows/Run detail.ble", "mobile/Home.ble", "web/Board.ble")
	scannedSpace(t, w, "Feed.ble")
	folded := func(string, bool) bool { return false }

	want := []string{"project 0 shop", "folder 1 mobile (3)", "folder 2 flows (1)", "design 3 Run detail", "design 2 Runs", "gap 0 "}
	if got := rowOutline(navigatorRows(w.spaces, folded, "rUN")); !slices.Equal(got, want) {
		t.Fatalf("searching:\n%q\nwant\n%q", got, want)
	}
	if got := navigatorRows(w.spaces, folded, "nothing like it"); len(got) != 0 {
		t.Fatalf("a search without matches shows %q", rowOutline(got))
	}
}

func TestSidebarSearchChoosesByKeyboardAndEscapeRestoresTheTree(t *testing.T) {
	t.Cleanup(func() { appPrefs.NavigatorRows = nil })
	w := &editorWindow{}
	var shown documentHandle
	w.shown = func() documentHandle { return shown }
	s := scannedSpace(t, w, "Cart.ble", "mobile/Run detail.ble", "mobile/Runs.ble")
	for _, name := range []string{"Run detail.ble", "Runs.ble"} {
		doc := &harnessDocument{state: mygo.DocumentState{Name: name, Path: filepath.Join(s.key, ".blueline", "mobile", name)}}
		doc.onSelect = func() { shown = doc }
		s.editors = append(s.editors, &editorApp{doc: doc, space: s})
	}
	tt := newTester(func() {
		applyAppearance()
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(w.navigator)
	}, 400, 600)

	if err := tt.Click("Search designs"); err != nil {
		t.Fatal(err)
	}
	tt.Type("run")
	if !tt.HasText("2 designs") || tt.HasText("Cart") {
		t.Fatalf("searching shows %v", tt.Texts())
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if w.editor() != s.editors[1] {
		t.Fatalf("Down then Enter showed %v", w.editor())
	}
	tt.Key(0, ui.KeyEscape)
	if w.nav.query != "" || !tt.HasText("Cart") || tt.HasText("2 designs") {
		t.Fatalf("after Escape: %q %v", w.nav.query, tt.Texts())
	}
}

func TestFolderRowTakesNewFoldersAndRenames(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { appPrefs.NavigatorRows = nil })
	w := &editorWindow{shown: func() documentHandle { return nil }}
	s := scannedSpace(t, w, "mobile/flows/Pay.ble")
	designs := filepath.Join(s.key, ".blueline")
	tt := sidebarTester(w)

	if _, _, ok := w.currentFolder(); ok {
		t.Fatal("Home has a current folder")
	}
	if err := tt.Click("Folder mobile"); err != nil {
		t.Fatal(err)
	}
	if _, folder, ok := w.currentFolder(); !ok || folder != "mobile" {
		t.Fatalf("the focused row's folder is %q %v", folder, ok)
	}

	// ⇧⌘N makes a folder in the folder of the focused row.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyN)
	tt.Advance(200 * time.Millisecond)
	tt.Type("emails")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(200 * time.Millisecond)
	if info, err := os.Stat(filepath.Join(designs, "mobile", "emails")); err != nil || !info.IsDir() {
		t.Fatalf("new folder: %v", err)
	}
	if !tt.HasText("emails") {
		t.Fatalf("the new folder is not listed: %v", tt.Texts())
	}

	setRowsExpanded(true, folderRowKey(s.key, "mobile/flows"))
	chooseContextItem(t, tt, "Folder mobile", "Rename")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("phone")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(200 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(designs, "phone", "flows", "Pay.ble")); err != nil {
		t.Fatalf("renamed folder: %v", err)
	}
	if !rowExpanded(folderRowKey(s.key, "phone"), false) || !rowExpanded(folderRowKey(s.key, "phone/flows"), false) {
		t.Fatalf("the renamed folders folded: %v", appPrefs.NavigatorRows)
	}
}

func TestDeletingAFolderNamesTheDesignsItBreaks(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { appPrefs.NavigatorRows = nil })
	w := &editorWindow{shown: func() documentHandle { return nil }}
	s := scannedSpace(t, w, "brand/Sheet.ble")
	home := filepath.Join(s.key, ".blueline", "Landing.ble")
	if err := os.WriteFile(home, []byte(`{"version":"1","children":[{"type":"frame","id":"f","fill":{"type":"image","url":"brand/assets/logo.png"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s.scan = scanProject(s.key)
	tt := sidebarTester(w)
	folder := filepath.Join(s.key, ".blueline", "brand")

	chooseContextItem(t, tt, "Folder brand", "Delete folder")
	if !slices.Equal(w.nav.deletingFolder.dependents, []string{"Landing.ble"}) || !tt.HasText("will lose them: Landing.") {
		t.Fatalf("the confirmation does not name Landing: %v", tt.Texts())
	}
	if _, err := os.Stat(folder); err != nil {
		t.Fatalf("deleted before confirming: %v", err)
	}
	if err := tt.Click("Delete folder"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Fatalf("the folder is still there: %v", err)
	}
}

func TestDesignsArrivingInAFoldedFolderUnfoldIt(t *testing.T) {
	t.Cleanup(func() { appPrefs.NavigatorRows = nil })
	s := scannedSpace(t, &editorWindow{}, "Home.ble", "mobile/flows/Pay.ble", "web/Board.ble")
	p := projects.Project{Path: s.key}
	open := func(folder string) bool { return rowExpanded(folderRowKey(s.key, folder), false) }

	// A renamed folder keeps to itself.
	if _, _, err := projects.RenameFolder(p, "web", "site"); err != nil {
		t.Fatal(err)
	}
	s.publish(scanProject(s.key))
	if open("site") {
		t.Fatal("renaming a folder unfolded it")
	}

	designs := filepath.Join(s.key, ".blueline")
	if err := os.Rename(filepath.Join(designs, "Home.ble"), filepath.Join(designs, "mobile", "flows", "Home.ble")); err != nil {
		t.Fatal(err)
	}
	s.publish(scanProject(s.key))
	if !open("mobile") || !open("mobile/flows") || open("site") {
		t.Fatalf("moving a design into a folder opened %v", appPrefs.NavigatorRows)
	}
}

func TestNewDesignsStopFollowingARowOnceSomethingElseIsUsed(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { appPrefs.NavigatorRows = nil })
	w := &editorWindow{shown: func() documentHandle { return nil }}
	s := scannedSpace(t, w, "mobile/Pay.ble")
	tt := sidebarTester(w)

	// ⌘K puts the keyboard in the search field, showing a hidden sidebar.
	setNavigatorShown(false)
	t.Cleanup(func() { setNavigatorShown(true) })
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Advance(200 * time.Millisecond)
	tt.Type("pay")
	if w.nav.query != "pay" {
		t.Fatalf("⌘K then typing searched %q", w.nav.query)
	}
	tt.Key(0, ui.KeyEscape)

	// Folding makes the row anew, which drops its focus without saying so.
	for name, leave := range map[string]func(){
		"pressing elsewhere": func() { tt.ClickAt(ui.Point{X: 900, Y: 500}) },
		"the search field": func() {
			if err := tt.Click("Search designs"); err != nil {
				t.Fatal(err)
			}
		},
		"another view": func() { w.settings = true; settle(tt) },
	} {
		if err := tt.Click("Folder mobile"); err != nil {
			t.Fatal(err)
		}
		if got, folder, ok := w.currentFolder(); !ok || got != s || folder != "mobile" {
			t.Fatalf("clicking a folder chose %q %v", folder, ok)
		}
		leave()
		if _, folder, ok := w.currentFolder(); ok {
			t.Fatalf("after %s new designs still go in %q", name, folder)
		}
		w.settings = false
		settle(tt)
	}
}
