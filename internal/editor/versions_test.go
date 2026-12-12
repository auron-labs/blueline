package editor

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"path/filepath"
	"testing"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/ui"
)

func frameNode(id string) *ble.Node {
	return ble.NewNode(id, "frame", map[string]any{"name": id, "x": 0., "y": 0., "width": 100., "height": 80., "fill": "#FFFFFF"})
}

func TestRestoreVersionReplacesContentAsUndoableEdit(t *testing.T) {
	s := newCanvas(ble.NewDocument())
	s.Doc.AddChild(nil, frameNode("first"))
	old, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	_ = s.WS.EditSimple("Add frame", func(d *ble.Document) { d.AddChild(nil, frameNode("second")) })
	edited, _ := s.Doc.Bytes()

	if err := s.restoreVersion(old); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Doc.Bytes(); string(got) != string(old) {
		t.Fatalf("restored content differs from the stored version:\n%s", got)
	}
	if !s.WS.Undo() {
		t.Fatal("restore left nothing to undo")
	}
	if got, _ := s.Doc.Bytes(); string(got) != string(edited) {
		t.Fatal("undo did not bring back the content from before the restore")
	}
}

func TestVersionPopoverRestoresTheChosenVersion(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "design.ble")
	s := newCanvas(ble.NewDocument())
	s.Doc.AddChild(nil, frameNode("first"))
	first, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	recordVersion(path, first, history.BeforeAgent)
	s.Doc.AddChild(nil, frameNode("second"))
	second, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	recordVersion(path, second, history.BeforeRestore)

	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	a := &editorApp{cv: s, doc: &harnessDocument{state: mygo.DocumentState{Name: "design.ble", Path: path}}}
	tt := newTester(a.view, 1440, 900)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click("Browse Versions…")
	if !tt.HasText("2 screens") {
		t.Fatal("the newest version is not selected and previewed")
	}
	older := a.versions.versions[1].Time
	click("Today " + older.Format("15:04") + ", " + string(history.BeforeAgent))
	if !tt.HasText("1 screen") {
		t.Fatal("choosing a version does not preview it")
	}
	click("Restore this version")
	if got, _ := s.Doc.Bytes(); string(got) != string(first) {
		t.Fatalf("document after restoring:\n%s", got)
	}
	if tt.HasText("Restore this version") {
		t.Fatal("restoring leaves the versions open")
	}
}

func TestVersionPopoverClosesWhenItsListGoesStale(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	dir := t.TempDir()
	doc := &harnessDocument{state: mygo.DocumentState{Name: "design.ble", Path: filepath.Join(dir, "design.ble")}}
	a := &editorApp{cv: newCanvas(ble.NewDocument()), doc: doc}
	shown := ui.NewSignal(true)
	tt := newTester(func() { ui.Show(shown.Get, a.view) }, 1440, 900)
	open := func() {
		t.Helper()
		if err := tt.Click("Browse Versions…"); err != nil {
			t.Fatal(err)
		}
		if !tt.HasText("No earlier versions yet") {
			t.Fatal("the versions do not open")
		}
	}

	open()
	shown.Set(false) // the window shows another page
	tt.Frame()
	shown.Set(true)
	tt.Frame()
	if tt.HasText("No earlier versions yet") {
		t.Fatal("the versions are still open on returning to the design")
	}

	open()
	doc.state.Path = filepath.Join(dir, "renamed.ble")
	settle(tt)
	if tt.HasText("No earlier versions yet") {
		t.Fatal("the versions of the old path stay open after a rename")
	}
}

func TestVersionDay(t *testing.T) {
	now := time.Date(2027, time.January, 1, 0, 10, 0, 0, time.Local)
	for _, c := range []struct {
		t    time.Time
		want string
	}{
		{now, "Today"},
		{now.Add(-20 * time.Minute), "Yesterday"},
		{time.Date(2026, time.December, 30, 23, 0, 0, 0, time.Local), "Dec 30, 2026"},
		{time.Date(2027, time.January, 1, 0, 0, 0, 0, time.Local).AddDate(0, 3, 0), "Apr 1"},
	} {
		if got := versionDay(c.t, now); got != c.want {
			t.Errorf("versionDay(%v) = %q, want %q", c.t, got, c.want)
		}
	}
}
