package editor

import (
	"blueline/internal/todos"
	"testing"

	"github.com/auron-labs/mygo/ui"
)

func TestToDosTabShowsAndEditsTheProjectsList(t *testing.T) {
	a, cleanup, err := newHarnessEditor("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	root := a.nav.current.Path
	a.inspectorTab = "To Dos"
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	if !tt.HasText("0 open · 0 done") {
		t.Fatalf("empty list: %v", tt.Texts())
	}

	// A task an agent adds appears without reopening the tab.
	task, err := todos.Add(root, "Replace hero image", "Home · Hero")
	if err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Replace hero image") || !tt.HasText("Home · Hero") || !tt.HasText("1 open · 0 done") {
		t.Fatalf("task added by an agent: %v", tt.Texts())
	}

	if err := tt.Click("Mark done: Replace hero image"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if file, _ := todos.Load(root); !file.Tasks[0].Done || !tt.HasText("0 open · 1 done") {
		t.Fatalf("after ticking %s: %+v %v", task.ID, file, tt.Texts())
	}

	if err := tt.Click("Remove: Replace hero image"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if file, _ := todos.Load(root); len(file.Tasks) != 0 || tt.HasText("Replace hero image") {
		t.Fatalf("after removing: %+v %v", file, tt.Texts())
	}
}

func TestToDosTabAddsATaskForTheOpenDesign(t *testing.T) {
	a, cleanup, err := newHarnessEditor("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	a.inspectorTab = "To Dos"
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	if err := tt.Click("Add to do"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("Check contrast")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	file, err := todos.Load(a.nav.current.Path)
	if err != nil || len(file.Tasks) != 1 {
		t.Fatalf("saved list = %+v, %v", file, err)
	}
	if got := file.Tasks[0]; got.Title != "Check contrast" || got.Location != "romlin" {
		t.Fatalf("task = %+v", got)
	}
}

func TestDesignTabCountsFindingsInItsBadge(t *testing.T) {
	a, cleanup, err := newHarnessEditor("../../fixtures")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	seedCheckFindings(a.cv.Doc)
	a.cv.InvalidateLayout()
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	// The Properties tab is showing, and the badge counts both findings.
	if !tt.HasText("Select a layer") && !tt.HasText("Layout") {
		t.Fatalf("properties: %v", tt.Texts())
	}
	if !containsText(tt.Texts(), "2") {
		t.Fatalf("no badge in %v", tt.Texts())
	}
	if err := tt.Click("Design"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Errors") || !tt.HasText("Warnings") {
		t.Fatalf("design tab: %v", tt.Texts())
	}
}

func containsText(texts []string, want string) bool {
	for _, s := range texts {
		if s == want {
			return true
		}
	}
	return false
}
