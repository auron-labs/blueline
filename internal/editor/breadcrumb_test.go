package editor

import (
	"blueline/internal/ble"
	"path/filepath"
	"testing"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/ui"
)

// newSidebarTester shows the seeded window of three projects, on openfactory's
// mobile/Runs, at the given size.
func newSidebarTester(t *testing.T, width, height float32) *ui.Tester {
	t.Helper()
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	view, cleanup, err := HarnessSidebar(filepath.Join("..", "..", "fixtures"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	tt := newTester(view, width, height)
	settle(tt)
	return tt
}

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	settle(tt)
}

func TestFolderCrumbUncollapsesTheSidebarToItsDesigns(t *testing.T) {
	tt := newSidebarTester(t, 1440, 900)
	click(t, tt, "Folder mobile")
	click(t, tt, "Project openfactory")
	click(t, tt, "Hide sidebar")
	if _, ok := tt.Find("Run detail"); ok {
		t.Fatal("a folded folder still lists its designs")
	}

	click(t, tt, "Show folder mobile in sidebar")

	if !navigatorShown() {
		t.Fatal("the sidebar stayed collapsed")
	}
	if _, ok := tt.Find("Run detail"); !ok {
		t.Fatalf("the folder's designs are not listed: %v", tt.Texts())
	}
}

func TestHeaderRenameOpensOneFieldBelowTheName(t *testing.T) {
	tt := newSidebarTester(t, 1440, 900)
	click(t, tt, "Runs actions")
	click(t, tt, "Rename…")

	field, ok := tt.Find("File name")
	if !ok {
		t.Fatal("no rename field")
	}
	name, _ := tt.Find("Runs actions")
	if field.Y < name.Y || field.Y > name.Y+100 {
		t.Fatalf("the field is at %+v, not below the header's name %+v", field, name)
	}
}

// newDesignTester shows the editor of the design at file in the project at
// root, "" for none.
func newDesignTester(t *testing.T, root, file string) (*editorApp, *ui.Tester) {
	t.Helper()
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	w := &editorWindow{}
	doc := &harnessDocument{state: mygo.DocumentState{Name: filepath.Base(file), Path: file}}
	w.shown = func() documentHandle { return doc }
	s := w.openSpace(root, filepath.Base(root))
	a := &editorApp{doc: doc, space: s, cv: newCanvas(ble.NewDocument())}
	s.editors = []*editorApp{a}
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	return a, tt
}

func TestDeepPathNamesOnlyItsNearestFolders(t *testing.T) {
	root := t.TempDir()
	_, tt := newDesignTester(t, root, filepath.Join(root, ".blueline", "a", "b", "c", "d", "Deep.ble"))
	for _, folder := range []string{"c", "d", "b"} { // "b" is the "…" crumb
		if _, ok := tt.Find("Show folder " + folder + " in sidebar"); !ok {
			t.Errorf("folder %s cannot be shown: %v", folder, tt.Texts())
		}
	}
	if _, ok := tt.Find("Show folder a in sidebar"); ok || !tt.HasText("…") {
		t.Fatalf("the folders above the last two are not one crumb: %v", tt.Texts())
	}
}

func TestDesignOutsideEveryProjectHasOnlyItsNameAndActions(t *testing.T) {
	_, tt := newDesignTester(t, "", "/tmp/Sketch.ble")

	for _, text := range tt.Texts() {
		if text == "/" {
			t.Fatalf("a design with no project has a path: %v", tt.Texts())
		}
	}
	click(t, tt, "Sketch actions")
	if !tt.HasText("Delete…") {
		t.Fatalf("the name did not open the design's actions: %v", tt.Texts())
	}
}

func TestDesignMenuPresentsAndExportsWithTheInspectorHidden(t *testing.T) {
	a, tt := newDesignTester(t, "", "/tmp/Sketch.ble")
	a.cv.Doc.AddChild(nil, ble.NewNode("screen", "frame", map[string]any{"width": 200., "height": 200.}))
	a.cv.InvalidateLayout()
	a.cv.showInspector = false
	settle(tt)

	click(t, tt, "Sketch actions")
	if !tt.HasText("Export…") {
		t.Fatalf("the design's menu cannot export: %v", tt.Menu())
	}
	click(t, tt, "Present")
	if !a.cv.present.active() {
		t.Fatal("presenting from the design's menu did not start")
	}
	tt.Key(0, ui.KeyEscape)
	if a.cv.present.active() {
		t.Fatal("Escape did not leave the presentation")
	}

	a.cv.showInspector = true
	settle(tt)
	click(t, tt, "Present")
	tt.Key(0, ui.KeyEscape)
	if a.cv.present.active() {
		t.Fatal("Escape did not leave a presentation started from the inspector")
	}
}

func TestPanelTabsFitTheMinimumWindowBesideTheSidebar(t *testing.T) {
	tt := newSidebarTester(t, 960, 620)
	edge, ok := tt.Find("Resize left sidebar")
	if !ok {
		t.Fatal("missing left panel")
	}
	comments, ok := tt.Find("Comments")
	if !ok || comments.X+comments.W > edge.X+edge.W {
		t.Fatalf("Comments tab %+v is clipped by the panel ending at %v", comments, edge.X+edge.W)
	}
	project, ok := tt.Find("Project")
	if !ok || project.X+project.W > 960 {
		t.Fatalf("Project tab %+v is outside the window", project)
	}
	click(t, tt, "Comments")
	comments, _ = tt.Find("Comments")
	if comments.X+comments.W > edge.X+edge.W {
		t.Fatalf("chosen Comments tab %+v is clipped by the panel", comments)
	}
}
