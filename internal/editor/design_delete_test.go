package editor

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/session"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/auron-labs/mygo"
)

// namedDocument is an open design with a file name.
type namedDocument struct{ pathDocument }

func (d namedDocument) State() mygo.DocumentState {
	return mygo.DocumentState{Name: filepath.Base(d.path), Path: d.path}
}

func TestDesignRowMenuDeletesDesignAfterConfirmation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "Landing.ble")
	if err := os.WriteFile(path, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := session.New(ble.NewDocument())
	doc := namedDocument{pathDocument{path}}
	w := testWindow(&editorWindow{shown: func() documentHandle { return doc }})
	space := w.openSpace("", "")
	space.editors = []*editorApp{{cv: canvasOn(w.sh, s), doc: doc, space: space}}
	tt := newTester(w.view, 1440, 900)

	chooseContextItem(t, tt, "Landing", "Delete…")
	if !tt.HasText("Delete Landing.ble?") {
		t.Fatalf("no confirmation: %v", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cancel must keep the file: %v", err)
	}

	chooseContextItem(t, tt, "Landing", "Delete…")
	if err := tt.Click("Delete file"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file not deleted: %v", err)
	}
	store, err := history.DefaultStore()
	if err != nil {
		t.Fatal(err)
	}
	versions, err := store.List(path)
	if err != nil || len(versions) == 0 || versions[0].Reason != history.BeforeDelete {
		t.Fatalf("final version not kept: %+v, %v", versions, err)
	}
}
