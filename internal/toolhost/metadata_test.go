package toolhost

import (
	"maquette/internal/history"
	"maquette/internal/projects"
	"path/filepath"
	"testing"
)

func TestSetMetadataSetsAndRemovesEntriesInOneUndoStep(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".maquette", "home.mqt")
	s := commentSession(t)
	h := newTestHost(nil)
	testEnv(h).record = func(string, []byte, history.Reason) {}
	h.RegisterSession("", path, s)
	token, err := h.beginTurn(&projects.Project{Name: "P", Path: root}, path)
	if err != nil {
		t.Fatal(err)
	}

	runTool(t, h, token, "set_metadata", map[string]any{"filePath": path, "metadata": map[string]any{"route": "/login", "owner": "web"}})
	got := runTool(t, h, token, "set_metadata", map[string]any{"filePath": path, "metadata": map[string]any{"owner": nil, "title": "Sign in"}})
	h.EndTurn(token)

	meta, _ := got["metadata"].(map[string]any)
	if len(meta) != 2 || meta["route"] != "/login" || meta["title"] != "Sign in" {
		t.Fatalf("metadata after the second call: %v", got["metadata"])
	}
	if s.WS.UndoDepth() != 1 {
		t.Fatalf("the turn left %d undo steps", s.WS.UndoDepth())
	}
	if _, err := h.callFrom("", "set_metadata", []byte(`{"filePath":"`+path+`","metadata":{" ":"x"}}`)); err == nil {
		t.Fatal("a blank key was accepted")
	}
	s.WS.Undo()
	if len(s.Doc.Metadata()) != 0 {
		t.Fatalf("undoing the turn left %v", s.Doc.Metadata())
	}
}
