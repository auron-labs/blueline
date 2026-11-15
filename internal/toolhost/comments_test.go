package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/projects"
	"blueline/internal/session"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommentToolsAreOneUndoStepPerAgentTurn(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".blueline", "home.ble")
	s := commentSession(t)
	h := newTestHost(nil)
	testEnv(h).record = func(string, []byte, history.Reason) {}
	h.RegisterSession("", path, s)
	project := projects.Project{Name: "P", Path: root}
	token, err := h.beginTurn(&project, path)
	if err != nil {
		t.Fatal(err)
	}

	runTool(t, h, token, "add_comment", map[string]any{"filePath": path, "nodeId": "hero", "text": "Make this taller"})
	runTool(t, h, token, "add_comment", map[string]any{"filePath": path, "text": "Overall spacing feels tight"})
	if _, err := h.callFrom(token, "add_comment", json.RawMessage(`{"filePath":"`+path+`","nodeId":"nope","text":"x"}`)); err == nil {
		t.Fatal("a comment on a missing layer was accepted")
	}
	runTool(t, h, token, "resolve_comment", map[string]any{"filePath": path, "commentId": "c1"})
	h.EndTurn(token)

	if s.WS.UndoDepth() != 1 {
		t.Fatalf("the turn left %d undo steps", s.WS.UndoDepth())
	}
	listed := runTool(t, h, "", "list_comments", map[string]any{"filePath": path})["comments"].([]any)
	first := listed[0].(map[string]any)
	if len(listed) != 2 || first["author"] != "agent" || first["resolved"] != true || first["layerName"] != "Hero" {
		t.Fatalf("comments %v", listed)
	}
	s.WS.Undo()
	if len(s.Doc.Comments()) != 0 {
		t.Fatal("undoing the turn left comments behind")
	}
}

func TestExportForAgentsWritesFramesAndManifest(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".blueline", "home.ble")
	s := commentSession(t)
	if _, err := s.WS.AddComment(ble.CommentByPerson, "Shrink the hero", "hero", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WS.AddComment(ble.CommentByPerson, "Already done", "hero", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.WS.SetCommentResolved("c2", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WS.AddComment(ble.CommentByAgent, "Point in settings", "", &ble.CommentPoint{X: 320, Y: 20}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WS.AddComment(ble.CommentByPerson, "Gone layer", "ghost-layer", nil); err != nil {
		t.Fatal(err)
	}

	h := newTestHost(nil)
	h.RegisterSession("", path, s)
	out := runTool(t, h, "", "export_for_agents", map[string]any{"filePath": path})
	dir := out["outDir"].(string)
	if dir != filepath.Join(root, ".blueline", "home-export") {
		t.Fatalf("default outDir %s", dir)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m agentManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Frames) != 2 {
		t.Fatalf("frames %+v", m.Frames)
	}
	home := m.Frames[0]
	if home.ID != "home" || len(home.Notes) != 1 || home.Notes[0].Text != "Keep the hero short" || len(home.Layers) != 3 {
		t.Fatalf("home frame %+v", home)
	}
	if len(home.Comments) != 1 || home.Comments[0]["text"] != "Shrink the hero" {
		t.Fatalf("home comments %v (resolved ones are left out)", home.Comments)
	}
	if len(m.Frames[1].Comments) != 1 || m.Frames[1].Comments[0]["text"] != "Point in settings" {
		t.Fatalf("settings comments %v", m.Frames[1].Comments)
	}
	if len(m.Comments) != 1 || m.Comments[0]["detached"] != true {
		t.Fatalf("unplaced comments %v", m.Comments)
	}
	for _, f := range m.Frames {
		info, err := os.Stat(filepath.Join(dir, f.Image))
		if err != nil || info.Size() == 0 {
			t.Fatalf("image %s: %v", f.Image, err)
		}
	}
}

func TestExportForAgentsStaysInsideTheTurnsProject(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".blueline", "home.ble")
	h := newTestHost(nil)
	testEnv(h).record = func(string, []byte, history.Reason) {}
	h.RegisterSession("", path, commentSession(t))
	project := projects.Project{Name: "P", Path: root}
	token, err := h.beginTurn(&project, path)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "elsewhere")
	for _, dir := range []string{outside, filepath.Join(root, "..", "elsewhere"), root + "-copy/out", "relative/out"} {
		payload, _ := json.Marshal(map[string]any{"filePath": path, "outDir": dir})
		if _, err := h.callFrom(token, "export_for_agents", payload); err == nil {
			t.Errorf("exported to %s", dir)
		}
	}
	if _, err := os.Stat(outside); err == nil {
		t.Fatal("a refused export still wrote files")
	}
	inside := filepath.Join(root, "exports", "home")
	runTool(t, h, token, "export_for_agents", map[string]any{"filePath": path, "outDir": inside})
	if _, err := os.Stat(filepath.Join(inside, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	runTool(t, h, "", "export_for_agents", map[string]any{"filePath": path, "outDir": outside})
	if _, err := os.Stat(filepath.Join(outside, "manifest.json")); err != nil {
		t.Fatalf("an external client may choose any folder: %v", err)
	}
}

const commentsDoc = `{"version":"1","children":[
	{"type":"frame","id":"home","name":"Home","x":0,"y":0,"width":200,"height":120,"fill":"#FFFFFF","children":[
		{"type":"rectangle","id":"hero","name":"Hero","x":10,"y":10,"width":80,"height":40,"fill":"#336699"},
		{"type":"note","id":"n1","x":100,"y":10,"width":80,"height":40,"content":"Keep the hero short"}]},
	{"type":"frame","id":"settings","name":"Settings","x":300,"y":0,"width":200,"height":120,"fill":"#EEEEEE"}]}`

func commentSession(t *testing.T) *session.Session {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(commentsDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return session.New(doc)
}

func runTool(t *testing.T, h *Host, token, name string, args map[string]any) map[string]any {
	t.Helper()
	payload, _ := json.Marshal(args)
	out, err := h.callFrom(token, name, payload)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	raw, _ := json.Marshal(out)
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}
