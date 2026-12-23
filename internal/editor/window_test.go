package editor

import (
	"blueline/internal/ble"
	"context"
	"testing"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func TestMonogramIsTheFirstTwoLetters(t *testing.T) {
	for name, want := range map[string]string{
		"blueline":            "BL",
		"romlin-emu-monorepo": "RO",
		"docs-site":           "DO",
		"My_App.v2":           "MY",
		"2fa kit":             "2F",
		"x":                   "X",
		"émile":               "ÉM",
		"":                    "",
	} {
		if got := monogram(name); got != want {
			t.Errorf("monogram(%q) = %q, want %q", name, got, want)
		}
	}
}

// The projects of Home.ble and their colours there.
func TestProjectColorComesFromTheName(t *testing.T) {
	for name, want := range map[string]int{
		"blueline": 6, "folio": 7, "removix": 8, "seepap": 4,
		"romlin-emu-monorepo": 7, "budgetfly": 4, "rommarr": 6, "BlueLine": 6,
	} {
		if got := projectColorIndex(name); got != want {
			t.Errorf("projectColorIndex(%q) = %d, want %d", name, got, want)
		}
	}
}

// sidebarWindow is a window of projects, each with the named designs, showing the
// first design of the first project.
func sidebarWindow(projects map[string][]string, order ...string) *editorWindow {
	w := testWindow(&editorWindow{})
	var shown documentHandle
	w.shown = func() documentHandle { return shown }
	for _, name := range order {
		s := w.openSpace("/code/"+name, name)
		for _, design := range projects[name] {
			doc := &harnessDocument{state: mygo.DocumentState{Name: design, Path: "/code/" + name + "/" + design}}
			doc.onSelect = func() { s.last, shown = doc, doc }
			s.editors = append(s.editors, &editorApp{doc: doc, space: s, cv: w.sh.newCanvas(ble.NewDocument())})
			doc.Select()
		}
	}
	w.spaces[0].editors[0].doc.Select()
	return w
}

func TestProjectsKeepTheirOpeningOrder(t *testing.T) {
	w := sidebarWindow(map[string][]string{"a": {"1.ble"}, "b": {"2.ble"}, "c": {"3.ble"}}, "a", "b", "c")
	if again := w.openSpace("/code/b", "b"); again != w.spaces[1] || len(w.spaces) != 3 {
		t.Fatalf("an open project was added to the sidebar again: %d projects", len(w.spaces))
	}
	if got := w.spaces[0].name + w.spaces[1].name + w.spaces[2].name; got != "abc" {
		t.Fatalf("sidebar order = %q", got)
	}
}

func TestSwitchProjectShowsItsLastDesign(t *testing.T) {
	w := sidebarWindow(map[string][]string{"a": {"a1.ble", "a2.ble"}, "b": {"b1.ble", "b2.ble"}}, "a", "b")
	w.spaces[0].editors[0].doc.Select()
	w.spaces[1].editors[0].doc.Select()
	w.spaces[0].editors[1].doc.Select()
	if w.active() != w.spaces[0] {
		t.Fatal("selecting a design did not make its project active")
	}

	w.switchToIndex(1)
	if got := w.selected(); got != w.spaces[1].editors[0] {
		t.Fatalf("switching to project 2 showed %v, want its last design", got.doc.State().Name)
	}
	w.switchToIndex(0)
	if got := w.selected(); got != w.spaces[0].editors[1] {
		t.Fatalf("switching back showed %v, want a2.ble", got.doc.State().Name)
	}
	w.switchToIndex(5)
	w.switchToIndex(-1)
	if w.selected() != w.spaces[0].editors[1] {
		t.Fatal("a number with no project changed the selection")
	}
}

func TestProjectStaysInTheSidebarWithoutDesignsUntilClosed(t *testing.T) {
	w := sidebarWindow(map[string][]string{"a": {"a1.ble", "a2.ble"}, "b": {"b1.ble"}}, "a", "b")
	a, b := w.spaces[0], w.spaces[1]
	a.agent.running = true
	a.last = a.editors[0].doc

	if next := a.remove(a.editors[0]); next != a.editors[0] || next.doc.State().Name != "a2.ble" {
		t.Fatalf("closing a1 hands over to %v", next)
	}
	if a.last != a.editors[0].doc {
		t.Fatal("the project's last design is still the closed one")
	}
	if next := a.remove(a.editors[0]); next != nil {
		t.Fatalf("closing the last design handed over to %v", next)
	}
	if len(w.spaces) != 2 || a.last != nil || a.agent.closed {
		t.Fatalf("a project without designs left the sidebar or stopped its agent: %d projects, last %v", len(w.spaces), a.last)
	}

	w.closeProject(a)
	if len(w.spaces) != 1 || w.spaces[0] != b || !a.agent.closed {
		t.Fatalf("closing project a: %d projects, agent closed %v", len(w.spaces), a.agent.closed)
	}
}

func TestClosingAProjectWithDesignsWaitsForThemToClose(t *testing.T) {
	w := sidebarWindow(map[string][]string{"a": {"a1.ble"}, "b": {"b1.ble"}}, "a", "b")
	a := w.spaces[0]
	w.closeProject(a) // the stand-in designs do not close by themselves
	if len(w.spaces) != 2 || !a.closing {
		t.Fatal("a project left the sidebar before its designs closed")
	}
	a.remove(a.editors[0])
	if len(w.spaces) != 1 {
		t.Fatal("a closing project stayed in the sidebar once its designs closed")
	}
}

func TestDesignOutsideProjectHasARowOfItsOwn(t *testing.T) {
	w := testWindow(&editorWindow{})
	for _, name := range []string{"Sketch.ble", "Untitled"} {
		s := w.openSpace("", "")
		s.editors = append(s.editors, &editorApp{doc: &harnessDocument{state: mygo.DocumentState{Name: name}}, space: s})
	}
	if len(w.spaces) != 2 || w.spaces[0] == w.spaces[1] {
		t.Fatal("two designs outside every project share a workspace")
	}
	if got := w.spaces[0].title() + "," + w.spaces[1].title(); got != "Sketch,Untitled" {
		t.Fatalf("rows named %q, want the designs' names", got)
	}
	w.spaces[0].remove(w.spaces[0].editors[0])
	if len(w.spaces) != 1 || w.spaces[0].title() != "Untitled" {
		t.Fatal("a design outside every project kept its row after it closed")
	}
}

func TestHomeHidesTheDesignUntilAProjectIsChosen(t *testing.T) {
	w := sidebarWindow(map[string][]string{"a": {"a1.ble"}, "b": {"b1.ble"}}, "a", "b")
	w.home = true
	if w.editor() != nil {
		t.Fatal("Home shows an editor")
	}
	// The design of project a stays selected behind Home, so choosing a
	// selects nothing new.
	w.switchToIndex(0)
	if w.home || w.editor() != w.spaces[0].editors[0] {
		t.Fatal("choosing the project shown behind Home did not leave Home")
	}
	w.home = true
	w.switchToIndex(1)
	if w.home || w.editor() != w.spaces[1].editors[0] {
		t.Fatal("choosing another project did not show its design")
	}
}

func TestWindowWithoutDesignsShowsHome(t *testing.T) {
	w := testWindow(&editorWindow{shown: func() documentHandle { return nil }})
	if w.home || w.editor() != nil {
		t.Fatal("a window without designs shows an editor")
	}
}

// closingDocument leaves its workspace when it closes, as a mygo document
// does through makeWindow.
type closingDocument struct {
	harnessDocument
	close func()
}

func (d *closingDocument) Close() { d.close() }

func TestClosingAProjectFromItsRowMenu(t *testing.T) {
	w := testWindow(&editorWindow{})
	var shown documentHandle
	w.shown = func() documentHandle { return shown }
	for _, name := range []string{"a", "b", "c"} {
		s := w.openSpace("/code/"+name, name)
		app := &editorApp{space: s}
		doc := &closingDocument{state: mygo.DocumentState{Name: name + ".ble"}}
		doc.close = func() { s.remove(app) }
		app.doc, s.last = doc, doc
		s.editors = append(s.editors, app)
	}
	shown = w.spaces[0].last
	tt := newTester(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(w.navigator)
	}, 400, 600)

	chooseContextItem(t, tt, "Project a", "Close project")
	if _, listed := tt.Find("Project a"); listed || len(w.spaces) != 2 {
		t.Fatalf("project a is still in the sidebar: %d projects, %v", len(w.spaces), tt.Texts())
	}
	chooseContextItem(t, tt, "Project b", "Close other projects")
	if len(w.spaces) != 1 || w.spaces[0].name != "b" {
		t.Fatalf("closing the other projects left %d", len(w.spaces))
	}
}

func TestReplyInAnotherProjectIsFlaggedUntilItIsShown(t *testing.T) {
	w := sidebarWindow(map[string][]string{"a": {"a1.ble"}, "b": {"b1.ble"}}, "a", "b")
	fakeNotifications(w.sh, false)
	a, b := w.spaces[0], w.spaces[1]
	if w.active() != a {
		t.Fatal("project a is not shown")
	}
	finish := func(s *workspace) {
		s.agent.running = true
		s.editors[0].finishAgent(context.Background(), s.agent.conversation(), "", "Done", nil)
	}

	finish(a)
	if a.unseenReply {
		t.Fatal("a reply in the project being watched was flagged")
	}
	finish(b)
	if !b.unseenReply || a.unseenReply {
		t.Fatalf("flags after a reply in project b: a=%v b=%v", a.unseenReply, b.unseenReply)
	}
	w.switchTo(b)
	if b.unseenReply {
		t.Fatal("showing the project kept its flag")
	}

	w.sh.desktop.inBackground = func() bool { return true }
	finish(b)
	if !b.unseenReply {
		t.Fatal("a reply while the app was in the background was not flagged")
	}
	w.sh.window = w
	w.sh.clearSeenReply()
	if b.unseenReply {
		t.Fatal("the flag outlived the app becoming active")
	}
}
