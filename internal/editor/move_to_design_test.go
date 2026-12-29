package editor

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/auron-labs/mygo"
)

func moveTestDesign(t *testing.T, text string) *ble.Document {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(text), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// moveTestProject is a project with two open designs, Home and Settings.
func moveTestProject(t *testing.T, home string) (from, to *editorApp) {
	t.Helper()
	s := &workspace{key: "/code/app", name: "app"}
	open := func(path, text string) *editorApp {
		a := &editorApp{doc: &stubDocument{state: mygo.DocumentState{Name: path, Path: path}}, cv: newCanvas(moveTestDesign(t, text)), space: s}
		a.cv.InvalidateLayout()
		a.cv.path = a.doc.Path
		s.editors = append(s.editors, a)
		return a
	}
	from = open("/code/app/.blueline/Home.ble", home)
	to = open("/code/app/.blueline/Settings.ble", `{"version":"1","children":[{"id":"existing","type":"frame","x":0,"y":40,"width":300,"height":200}]}`)
	from.nav.designs = []projects.Design{{Path: from.doc.Path()}, {Path: to.doc.Path()}}
	return from, to
}

func TestMoveSelectionToAnotherDesign(t *testing.T) {
	from, to := moveTestProject(t, `{"version":"1",
		"variables":{"color.brand":{"type":"color","value":"#5646E5"}},
		"children":[
			{"id":"page","type":"frame","x":0,"y":0,"width":400,"height":300,"layout":"vertical","children":[
				{"id":"card","type":"frame","name":"Card","width":"fill_container","height":80,"fill":"$color.brand"}
			]},
			{"id":"keep","type":"frame","x":500,"y":0,"width":10,"height":10}
		]}`)
	from.cv.Sel = []string{"page/card"}
	if got := from.moveTargets(); len(got) != 1 || got[0] != to.doc.Path() {
		t.Fatalf("targets = %v", got)
	}
	if err := from.moveSelection(to.doc.Path()); err != nil {
		t.Fatal(err)
	}
	if from.cv.Doc.Find("card") != nil || from.cv.Doc.Find("keep") == nil {
		t.Fatal("the source design did not lose just the moved layer")
	}
	roots := to.cv.Doc.Children
	if len(roots) != 2 {
		t.Fatalf("target has %d top-level layers", len(roots))
	}
	moved := roots[1]
	if moved.Str("name") != "Card" || moved.Value("fill") != "$color.brand" || to.cv.Doc.Variables["color.brand"] == nil {
		t.Fatalf("moved layer %+v lost its name, fill or token", moved)
	}
	// It lands right of the existing frame, level with its top, at the size it was laid out at.
	if x, _ := moved.Num("x"); x != 380 {
		t.Errorf("x = %v", x)
	}
	if y, _ := moved.Num("y"); y != 40 {
		t.Errorf("y = %v", y)
	}
	if w, _ := moved.Num("width"); w != 400 {
		t.Errorf("width = %v", moved.Value("width"))
	}
	if len(to.cv.Sel) != 1 {
		t.Errorf("moved layer not selected in the target: %v", to.cv.Sel)
	}
	// Each design undoes its half of the move.
	from.cv.WS.Undo()
	if from.cv.Doc.Find("card") == nil {
		t.Fatal("undo did not bring the layer back")
	}
}

func TestMoveSelectionRefusesComponents(t *testing.T) {
	from, to := moveTestProject(t, `{"version":"1","children":[
		{"id":"button","type":"frame","reusable":true,"x":0,"y":0,"width":80,"height":30}
	]}`)
	from.cv.Sel = []string{"button"}
	if err := from.moveSelection(to.doc.Path()); err == nil || !strings.Contains(err.Error(), "component") {
		t.Fatalf("err = %v", err)
	}
	if from.cv.Doc.Find("button") == nil || len(to.cv.Doc.Children) != 1 {
		t.Fatal("a refused move changed a design")
	}
}

func TestMoveDialogMovesToTheChosenDesign(t *testing.T) {
	from, to := moveTestProject(t, `{"version":"1","children":[
		{"id":"card","type":"frame","name":"Card","x":0,"y":0,"width":80,"height":30}
	]}`)
	from.cv.Sel = []string{"card"}
	from.openMoveDialog()
	tt := newTester(func() { from.moveDialogView() }, 800, 600)
	for _, want := range []string{"Move to design", "The selected layer moves into the design you choose, which opens with it selected.", "Settings.ble"} {
		if !tt.HasText(want) {
			t.Fatalf("dialog missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Move"); err != nil {
		t.Fatal(err)
	}
	if from.moveTo.open || from.cv.Doc.Find("card") != nil || len(to.cv.Doc.Children) != 2 {
		t.Fatalf("move did not happen: open=%v err=%q", from.moveTo.open, from.moveTo.err)
	}
}

// Moving a layer into the file it takes something from, or one that file
// takes something from, would leave two files that never load again.
func TestMoveRefusesImportCycles(t *testing.T) {
	dir := t.TempDir()
	base, system := filepath.Join(dir, "Base.lib.ble"), filepath.Join(dir, "Kit.lib.ble")
	home, other := filepath.Join(dir, "Home.ble"), filepath.Join(dir, "Other.ble")
	for path, text := range map[string]string{
		other:  `{"version":"1","children":[]}`,
		base:   `{"version":"1","children":[]}`,
		system: `{"version":"1","imports":{"base":"Base.lib.ble"},"children":[{"id":"btn","type":"frame","reusable":true,"width":10,"height":10}]}`,
		home:   `{"version":"1","imports":{"kit":"Kit.lib.ble"},"children":[{"id":"i","type":"ref","ref":"kit:btn"}]}`,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	open := func(path string) *canvas {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		doc, err := ble.Parse(f, dir)
		if err != nil {
			t.Fatal(err)
		}
		cv := newCanvas(doc)
		cv.path = func() string { return path }
		cv.InvalidateLayout()
		return cv
	}
	from := open(home)
	from.Sel = []string{"i"}
	payload, err := from.clipboardPayload()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{system, base, other} {
		to := open(path)
		before, imports := len(to.Doc.Children), len(to.Doc.Imports)
		err := to.receiveMoved(payload, []ble.Rect{{W: 10, H: 10}}, "Move")
		if path == other {
			if err != nil {
				t.Errorf("move into %s: %v", filepath.Base(path), err)
			}
			continue
		}
		if err == nil || len(to.Doc.Children) != before || len(to.Doc.Imports) != imports {
			t.Errorf("move into %s: err %v, children %d, imports %v", filepath.Base(path), err, len(to.Doc.Children), to.Doc.Imports)
		}
	}
}
