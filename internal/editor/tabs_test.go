package editor

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestMonogram(t *testing.T) {
	for name, want := range map[string]string{
		"blueline":      "BL",
		"romlin-web":    "RW",
		"docs-site":     "DS",
		"marketing kit": "MK",
		"My_App.v2":     "MA",
		"x":             "X",
		"émile":         "ÉM",
		"":              "",
	} {
		if got := monogram(name); got != want {
			t.Errorf("monogram(%q) = %q, want %q", name, got, want)
		}
	}
}

// railWindow is a window of projects, each with the named designs, showing the
// first design of the first project.
func railWindow(projects map[string][]string, order ...string) *editorWindow {
	w := &editorWindow{}
	var shown documentHandle
	w.shown = func() documentHandle { return shown }
	for _, name := range order {
		s := w.openSpace("/code/"+name, name)
		for _, design := range projects[name] {
			doc := &harnessDocument{state: mygo.DocumentState{Name: design, Path: "/code/" + name + "/" + design}}
			doc.onSelect = func() { s.last, shown = doc, doc }
			s.tabs = append(s.tabs, &editorApp{doc: doc, space: s})
			doc.Select()
		}
	}
	w.spaces[0].tabs[0].doc.Select()
	return w
}

func TestRailKeepsProjectsInOpeningOrder(t *testing.T) {
	w := railWindow(map[string][]string{"a": {"1.ble"}, "b": {"2.ble"}, "c": {"3.ble"}}, "a", "b", "c")
	if again := w.openSpace("/code/b", "b"); again != w.spaces[1] || len(w.spaces) != 3 {
		t.Fatalf("an open project was added to the rail again: %d projects", len(w.spaces))
	}
	if got := w.spaces[0].name + w.spaces[1].name + w.spaces[2].name; got != "abc" {
		t.Fatalf("rail order = %q", got)
	}
}

func TestSwitchProjectShowsItsLastDesign(t *testing.T) {
	w := railWindow(map[string][]string{"a": {"a1.ble", "a2.ble"}, "b": {"b1.ble", "b2.ble"}}, "a", "b")
	w.spaces[0].tabs[0].doc.Select()
	w.spaces[1].tabs[0].doc.Select()
	w.spaces[0].tabs[1].doc.Select()
	if w.active() != w.spaces[0] {
		t.Fatal("selecting a design did not make its project active")
	}

	w.switchToIndex(1)
	if got := w.selected(); got != w.spaces[1].tabs[0] {
		t.Fatalf("switching to project 2 showed %v, want its last design", got.doc.State().Name)
	}
	w.switchToIndex(0)
	if got := w.selected(); got != w.spaces[0].tabs[1] {
		t.Fatalf("switching back showed %v, want a2.ble", got.doc.State().Name)
	}
	w.switchToIndex(5)
	w.switchToIndex(-1)
	if w.selected() != w.spaces[0].tabs[1] {
		t.Fatal("a number with no project changed the selection")
	}
}

func TestProjectLeavesRailWithItsLastDesign(t *testing.T) {
	w := railWindow(map[string][]string{"a": {"a1.ble", "a2.ble"}, "b": {"b1.ble"}}, "a", "b")
	a, b := w.spaces[0], w.spaces[1]
	a.agent.running = true

	if next := a.remove(a.tabs[0]); next != a.tabs[0] || next.doc.State().Name != "a2.ble" {
		t.Fatalf("closing a1 hands over to %v", next)
	}
	if len(w.spaces) != 2 {
		t.Fatal("a project left the rail while it had designs")
	}
	if next := a.remove(a.tabs[0]); next != nil {
		t.Fatalf("closing the last design handed over to %v", next)
	}
	if len(w.spaces) != 1 || w.spaces[0] != b {
		t.Fatalf("rail after closing project a: %d projects", len(w.spaces))
	}
	if !a.agent.closed {
		t.Fatal("the agent of a closed project is still running")
	}
	if !b.window.hasRail() {
		t.Fatal("the window lost its rail")
	}
}

func TestDesignOutsideProjectHasNoRail(t *testing.T) {
	w := &editorWindow{}
	w.openSpace("", "")
	if w.hasRail() {
		t.Fatal("a design outside every project got a rail")
	}
	if w.openSpace("", "") == w.spaces[0] {
		t.Fatal("two designs outside every project share a workspace")
	}
}
