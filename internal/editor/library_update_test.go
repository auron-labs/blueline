package editor

import (
	"maquette/internal/libraries"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// editGlobal changes the global library the project's copy came from and
// saves it through the store, so its revision moves on.
func (b *bindingProject) editGlobal(fn func(*mqt.Document)) {
	b.t.Helper()
	global, doc, err := b.store.Read(b.library.ID)
	if err != nil {
		b.t.Fatal(err)
	}
	fn(doc)
	if err := libraries.Save(global.Path, doc); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bindingProject) status() projects.LibraryStatus {
	b.t.Helper()
	s, err := projects.CheckLibrary(b.library, b.store)
	if err != nil {
		b.t.Fatal(err)
	}
	return s
}

func useStore(t *testing.T, b *bindingProject) *dashboard {
	t.Helper()
	before := appTools
	appTools = b.h
	t.Cleanup(func() { appTools = before })
	d := &dashboard{projects: []projects.Project{b.project}, projectIndex: 0}
	d.libs.store, d.libs.storeReady = b.store, true
	return d
}

func TestApplyLibraryUpdateOnOpenSessionsKeepsBindingsAndRefreshesMockups(t *testing.T) {
	b := newBindingProject(t)
	b.bind("primary", "brand")
	if s := b.status(); !s.UpToDate() {
		t.Fatalf("binding a token alone must not read as modified or outdated: %+v", s)
	}
	b.editGlobal(func(d *mqt.Document) {
		d.FindLocal("button").Set("width", 120)
		if err := d.AddContractToken("accent", "color", "", "#FF8800"); err != nil {
			t.Fatal(err)
		}
		d.Variables["primary"].Value = "#111111"
	})
	if s := b.status(); !s.UpdateAvailable {
		t.Fatalf("status %+v", s)
	}
	lib := b.h.Session(b.library.Path)
	history := lib.WS.UndoDepth()
	if history == 0 {
		t.Fatal("the library session should have an undo history from binding")
	}

	res, err := b.h.ApplyLibraryUpdate(b.project, b.store, b.library.Slug, false)
	if err != nil || len(res.Dropped) != 0 {
		t.Fatalf("apply: %+v %v", res, err)
	}
	doc := lib.Doc
	meta := doc.ComponentLibrary()
	if b.h.Session(b.library.Path) != lib || meta.Source.Revision != res.ToRevision {
		t.Fatalf("the open session did not take the update: %+v", meta.Source)
	}
	if lib.WS.UndoDepth() != 0 || lib.WS.Dirty {
		t.Fatal("the replaced document's history must not survive")
	}
	if got := meta.Bindings["primary"]; got.Default != "#111111" || got.Value == "#111111" {
		t.Fatalf("binding %+v: it must be kept with the default re-read", got)
	}
	if doc.Variables["accent"].Value != "#FF8800" {
		t.Fatal("the new token must fall back to its default")
	}
	if !b.status().UpToDate() {
		t.Fatalf("status after update %+v", b.status())
	}
	// the open mockups still render through the binding to the design system
	if got := b.pixel(b.home, "Dark"); got != darkBrand {
		t.Fatalf("Home after the update = %v, want %v", got, darkBrand)
	}
	// a dirty open copy counts as modified
	if err := lib.WS.Edit("Local edit", func(d *mqt.Document) error { d.FindLocal("button").Set("height", 50); return nil }); err != nil {
		t.Fatal(err)
	}
	b.editGlobal(func(d *mqt.Document) { d.FindLocal("button").Set("width", 130) })
	if _, err := b.h.ApplyLibraryUpdate(b.project, b.store, b.library.Slug, false); err == nil {
		t.Fatal("unsaved edits to the open copy were overwritten without confirmation")
	}
	if _, err := b.h.ApplyLibraryUpdate(b.project, b.store, b.library.Slug, true); err != nil {
		t.Fatal(err)
	}
	if lib.Doc.FindLocal("button").Str("height") == "50" {
		t.Fatal("confirmed overwrite kept the local edit")
	}
}

func TestLibraryUpdateViewOnTheProjectPage(t *testing.T) {
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "light"
	b := newBindingProject(t)
	b.bind("primary", "brand")
	d := useStore(t, b)
	tt := ui.NewTester(d.projectsView, 1280, 900)
	tt.Advance(200 * time.Millisecond)
	if tt.HasText("Update available") || tt.HasText("1 library update") {
		t.Fatalf("an up to date library shows a badge: %v", tt.Texts())
	}

	b.editGlobal(func(g *mqt.Document) {
		g.FindLocal("button").Set("width", 120)
		if err := g.AddContractToken("accent", "color", "", "#FF8800"); err != nil {
			t.Fatal(err)
		}
	})
	d.projectLibs.updates.scanned, d.updateBadges.scanned = time.Time{}, time.Time{}
	tt.Frame()
	if !tt.HasText("Update available") || !tt.HasText("1 library update") {
		t.Fatalf("no update badge on the library row and project card: %v", tt.Texts())
	}
	saveLibraryShot(t, tt, "update-badges.png")
	if err := tt.Click("Update Kit"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	for _, want := range []string{"Components changed", "Button (button)", "Tokens added", "$accent (color)"} {
		if !tt.HasText(want) {
			t.Fatalf("diff lacks %q: %v", want, tt.Texts())
		}
	}
	saveLibraryShot(t, tt, "update-diff.png")
	if err := tt.Click("Apply update to Kit"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !hasTextPrefix(tt, "Updated Kit to revision") {
		t.Fatalf("no outcome: %v", tt.Texts())
	}
	if b.status().UpdateAvailable {
		t.Fatal("still outdated")
	}
	d.projectLibs.updates.scanned, d.updateBadges.scanned = time.Time{}, time.Time{}
	tt.Frame()
	if tt.HasText("Update available") || tt.HasText("1 library update") {
		t.Fatalf("badge after the update: %v", tt.Texts())
	}
	saveLibraryShot(t, tt, "update-applied.png")
}

func hasTextPrefix(tt *ui.Tester, prefix string) bool {
	for _, text := range tt.Texts() {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

func TestLibraryUpdateViewFlagsBreakingAndLocalChanges(t *testing.T) {
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "light"
	b := newBindingProject(t)
	// the library copy is edited in the project (a second component)
	doc := readMockup(t, b.library.Path)
	doc.AddChild(nil, &mqt.Node{ID: "local", Type: "frame", Props: map[string]any{"reusable": true, "name": "Local"}})
	data, _ := doc.Bytes()
	if err := os.WriteFile(b.library.Path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	b.editGlobal(func(g *mqt.Document) {
		g.Children = nil
		g.AddChild(nil, &mqt.Node{ID: "card", Type: "frame", Props: map[string]any{"reusable": true, "name": "Card", "fill": "#FFFFFF", "width": 50, "height": 50}})
	})
	d := useStore(t, b)
	tt := ui.NewTester(d.projectsView, 1280, 900)
	tt.Frame()
	if !tt.HasText("Modified locally") {
		t.Fatalf("local modification not shown: %v", tt.Texts())
	}
	if err := tt.Click("Update Kit"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("These instances will break") || !anyContains(tt, "which no longer exists") {
		t.Fatalf("breaking usages not flagged: %v", tt.Texts())
	}
	if err := tt.Click("Apply update to Kit"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("This copy was modified in the project. Updating replaces those changes.") {
		t.Fatalf("no overwrite confirmation: %v", tt.Texts())
	}
	saveLibraryShot(t, tt, "update-breaking-confirm.png")
	if readMockup(t, b.library.Path).FindLocal("local") == nil {
		t.Fatal("the update overwrote local changes before confirmation")
	}
	if err := tt.Click("Overwrite and update to Kit"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if readMockup(t, b.library.Path).FindLocal("local") != nil || b.status().UpdateAvailable {
		t.Fatal("confirmed update did not apply")
	}
}

func anyContains(tt *ui.Tester, part string) bool {
	for _, text := range tt.Texts() {
		if strings.Contains(text, part) {
			return true
		}
	}
	return false
}
