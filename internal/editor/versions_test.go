package editor

import (
	"maquette/internal/history"
	"maquette/internal/mqt"
	"path/filepath"
	"testing"
)

func frameNode(id string) *mqt.Node {
	return &mqt.Node{ID: id, Type: "frame", Props: map[string]any{"name": id, "x": 0., "y": 0., "width": 100., "height": 80., "fill": "#FFFFFF"}}
}

func TestRestoreVersionReplacesContentAsUndoableEdit(t *testing.T) {
	s := newCanvas(mqt.NewDocument())
	s.Doc.AddChild(nil, frameNode("first"))
	old, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	s.WS.EditSimple("Add frame", func(d *mqt.Document) { d.AddChild(nil, frameNode("second")) })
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

func TestVersionBrowserListsRecordedVersions(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "design.mqt")
	doc := mqt.NewDocument()
	doc.AddChild(nil, frameNode("first"))
	data, _ := doc.Bytes()
	recordVersion(path, data, history.BeforeAgent)

	a, tt := newChromeTester(t, 1440, 900)
	a.showVersions(path)
	tt.Frame()
	if !tt.HasText("Before agent changes") {
		t.Fatal("version list does not show the recorded version")
	}
	if a.versions.preview == nil {
		t.Fatal("selected version has no preview")
	}
}
