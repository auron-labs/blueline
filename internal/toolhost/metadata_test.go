package toolhost

import (
	"blueline/internal/history"
	"blueline/internal/projects"
	"path/filepath"
	"testing"
)

func TestSetMetadataSetsAndRemovesEntriesInOneUndoStep(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".blueline", "home.ble")
	s := commentSession(t)
	h := newTestHost(nil)
	testEnv(h).record = func(string, []byte, history.Reason) {}
	h.RegisterSession("", path, s)
	token, err := h.beginTurnAs("", &projects.Project{Name: "P", Path: root}, path)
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

func TestSetMetadataOnALayerRecordsTheAgent(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".blueline", "home.ble")
	s := commentSession(t)
	h := newTestHost(nil)
	testEnv(h).record = func(string, []byte, history.Reason) {}
	h.RegisterSession("", path, s)
	token, err := h.beginTurnAs("", &projects.Project{Name: "P", Path: root}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer h.EndTurn(token)

	got := runTool(t, h, token, "set_metadata", map[string]any{"filePath": path, "nodeId": "hero", "metadata": map[string]any{"Status": "ready-for-review"}})
	meta, _ := got["metadata"].(map[string]any)
	status, _ := meta["status"].(map[string]any)
	if status["value"] != "ready-for-review" || status["by"] != "agent" {
		t.Fatalf("layer metadata after the call: %v", got["metadata"])
	}
	if len(s.Doc.Metadata()) != 0 {
		t.Fatalf("the design's own metadata changed: %v", s.Doc.Metadata())
	}
	if _, err := h.callFrom(token, "set_metadata", []byte(`{"filePath":"`+path+`","nodeId":"nowhere","metadata":{"k":"v"}}`)); err == nil {
		t.Fatal("a layer that does not exist was accepted")
	}
	runTool(t, h, token, "set_metadata", map[string]any{"filePath": path, "nodeId": "hero", "metadata": map[string]any{"status": nil}})
	if len(s.Doc.LayerMetadata("hero")) != 0 {
		t.Fatalf("the entry was not removed: %v", s.Doc.LayerMetadata("hero"))
	}
}
