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
	"github.com/auron-labs/mygo/ui"
)

// namedDocument is a tab whose design has a file name.
type namedDocument struct{ pathDocument }

func (d namedDocument) State() mygo.DocumentState {
	return mygo.DocumentState{Name: filepath.Base(d.path), Path: d.path}
}

func TestTabContextMenuDeletesDesignAfterConfirmation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "Home.ble")
	if err := os.WriteFile(path, []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := session.New(ble.NewDocument())
	a := &editorApp{cv: canvasOn(s), doc: namedDocument{pathDocument{path}}}
	tt := ui.NewTester(a.view, 1440, 900)

	chooseContextItem(t, tt, "Home.ble", "Delete…")
	if !tt.HasText("Delete Home.ble?") {
		t.Fatalf("no confirmation: %v", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("cancel must keep the file: %v", err)
	}

	chooseContextItem(t, tt, "Home.ble", "Delete…")
	if err := tt.Click("Delete file"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file not deleted: %v", err)
	}
	store, err := historyStore()
	if err != nil {
		t.Fatal(err)
	}
	versions, err := store.List(path)
	if err != nil || len(versions) == 0 || versions[0].Reason != history.BeforeDelete {
		t.Fatalf("final version not kept: %+v, %v", versions, err)
	}
}
