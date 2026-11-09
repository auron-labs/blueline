package editor

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/history"
	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

const commentsDoc = `{"version":"2.22","children":[
	{"type":"frame","id":"home","name":"Home","x":0,"y":0,"width":200,"height":120,"fill":"#FFFFFF","children":[
		{"type":"rectangle","id":"hero","name":"Hero","x":10,"y":10,"width":80,"height":40,"fill":"#336699"},
		{"type":"note","id":"n1","x":100,"y":10,"width":80,"height":40,"content":"Keep the hero short"}]},
	{"type":"frame","id":"settings","name":"Settings","x":300,"y":0,"width":200,"height":120,"fill":"#EEEEEE"}]}`

func commentSession(t *testing.T) *session {
	t.Helper()
	prior := pen.TextMeasure
	pen.TextMeasure = pen.EstimateMeasurer{}
	t.Cleanup(func() { pen.TextMeasure = prior })
	doc, err := pen.Parse(strings.NewReader(commentsDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	return s
}

func toolCall(t *testing.T, h *toolHost, token, name string, args map[string]any) map[string]any {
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

func TestCommentToolsAreOneUndoStepPerAgentTurn(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".pen", "home.pen")
	s := commentSession(t)
	h := &toolHost{}
	h.recordVersion = func(string, []byte, history.Reason) {}
	h.registerSession("", path, s)
	project := projects.Project{Name: "P", Path: root}
	token, err := h.beginTurn(&project, path)
	if err != nil {
		t.Fatal(err)
	}

	toolCall(t, h, token, "add_comment", map[string]any{"filePath": path, "nodeId": "hero", "text": "Make this taller"})
	toolCall(t, h, token, "add_comment", map[string]any{"filePath": path, "text": "Overall spacing feels tight"})
	if _, err := h.callFrom(token, "add_comment", json.RawMessage(`{"filePath":"`+path+`","nodeId":"nope","text":"x"}`)); err == nil {
		t.Fatal("a comment on a missing layer was accepted")
	}
	toolCall(t, h, token, "resolve_comment", map[string]any{"filePath": path, "commentId": "c1"})
	h.endTurn(token)

	if s.ws.UndoDepth() != 1 {
		t.Fatalf("the turn left %d undo steps", s.ws.UndoDepth())
	}
	listed := toolCall(t, h, "", "list_comments", map[string]any{"filePath": path})["comments"].([]any)
	first := listed[0].(map[string]any)
	if len(listed) != 2 || first["author"] != "agent" || first["resolved"] != true || first["layerName"] != "Hero" {
		t.Fatalf("comments %v", listed)
	}
	s.ws.Undo()
	if len(s.doc.Comments()) != 0 {
		t.Fatal("undoing the turn left comments behind")
	}
}

func TestCommentOnRemovedLayerIsListedAsDetached(t *testing.T) {
	s := commentSession(t)
	h := &toolHost{sessions: map[string]*session{"/p/a.pen": s}}
	toolCall(t, h, "", "add_comment", map[string]any{"filePath": "/p/a.pen", "nodeId": "hero", "text": "Fix"})
	if err := s.ws.Delete(s.doc.Find("hero")); err != nil {
		t.Fatal(err)
	}
	s.refresh()
	got := toolCall(t, h, "", "list_comments", map[string]any{"filePath": "/p/a.pen"})["comments"].([]any)[0].(map[string]any)
	if got["detached"] != true || got["nodeId"] != "hero" {
		t.Fatalf("comment %v", got)
	}
	if pins := s.commentPins(); len(pins) != 0 {
		t.Fatalf("a detached comment has no pin: %v", pins)
	}
}

func TestCommentsNeverAppearInRenders(t *testing.T) {
	s := commentSession(t)
	before, err := s.screenshotPNG("", 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, anchor := range []string{"hero", ""} {
		point := (*pen.CommentPoint)(nil)
		if anchor == "" {
			point = &pen.CommentPoint{X: 20, Y: 20}
		}
		if _, err := s.ws.AddComment(pen.CommentByPerson, "note", anchor, point); err != nil {
			t.Fatal(err)
		}
	}
	s.refresh()
	after, err := s.screenshotPNG("", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before.Data, after.Data) {
		t.Fatal("comments changed the rendered image")
	}
}

func TestCommentToolPinsLayersAndPoints(t *testing.T) {
	s := commentSession(t)
	s.tool = toolComment
	s.pressComments(s.toScreen(P{20, 20})) // over Hero's frame
	if d := s.comments.draft; d == nil || d.nodeID != "home" {
		t.Fatalf("draft %+v; a first click takes the screen", s.comments.draft)
	}
	s.comments.draft.text = "Looks heavy"
	s.saveCommentDraft()
	s.tool = toolComment
	s.pressComments(s.toScreen(P{700, 700})) // empty canvas
	if d := s.comments.draft; d == nil || d.point == nil {
		t.Fatalf("draft %+v", d)
	}
	s.comments.draft.text = "Loose thought"
	s.saveCommentDraft()

	list := s.doc.Comments()
	if len(list) != 2 || list[0].NodeID != "home" || list[1].Point == nil || list[0].Author != pen.CommentByPerson {
		t.Fatalf("comments %+v", list)
	}
	pins := s.commentPins()
	if len(pins) != 2 {
		t.Fatalf("pins %v", pins)
	}
	s.comments.focus = ""
	s.tool = toolSelect
	if !s.pressComments(P{float64(pins[0].x), float64(pins[0].y)}) || s.comments.focus != list[0].ID {
		t.Fatal("pressing a pin did not choose its comment")
	}
}

func TestCommentsPanelFiltersResolvesAndDeletes(t *testing.T) {
	before := appPrefs
	t.Cleanup(func() { appPrefs = before })
	appPrefs.Appearance = "dark"
	s := commentSession(t)
	for _, text := range []string{"First note", "Second note"} {
		if _, err := s.ws.AddComment(pen.CommentByPerson, text, "hero", nil); err != nil {
			t.Fatal(err)
		}
	}
	a := &editorApp{sess: s}
	tt := ui.NewTester(a.view, 1440, 900)
	if err := tt.Click("Comments"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("First note") || !tt.HasText("Second note") {
		t.Fatalf("open comments missing: %v", tt.Texts())
	}
	if err := tt.Click("Resolve comment 1"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("First note") || !tt.HasText("Second note") {
		t.Fatalf("an open filter should hide the resolved comment: %v", tt.Texts())
	}
	if err := tt.Click("Resolved comments"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("First note") || tt.HasText("Second note") {
		t.Fatalf("resolved filter: %v", tt.Texts())
	}
	if err := tt.Click("Delete comment 1"); err != nil {
		t.Fatal(err)
	}
	if len(s.doc.Comments()) != 1 {
		t.Fatalf("comments after delete: %+v", s.doc.Comments())
	}
}

func TestExportForAgentsWritesFramesAndManifest(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".pen", "home.pen")
	s := commentSession(t)
	if _, err := s.ws.AddComment(pen.CommentByPerson, "Shrink the hero", "hero", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ws.AddComment(pen.CommentByPerson, "Already done", "hero", nil); err != nil {
		t.Fatal(err)
	}
	s.ws.SetCommentResolved("c2", true)
	if _, err := s.ws.AddComment(pen.CommentByAgent, "Point in settings", "", &pen.CommentPoint{X: 320, Y: 20}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ws.AddComment(pen.CommentByPerson, "Gone layer", "ghost-layer", nil); err != nil {
		t.Fatal(err)
	}

	h := &toolHost{}
	h.registerSession("", path, s)
	out := toolCall(t, h, "", "export_for_agents", map[string]any{"filePath": path})
	dir := out["outDir"].(string)
	if dir != filepath.Join(root, ".pen", "home-export") {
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
	path := filepath.Join(root, ".pen", "home.pen")
	h := &toolHost{}
	h.recordVersion = func(string, []byte, history.Reason) {}
	h.registerSession("", path, commentSession(t))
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
	toolCall(t, h, token, "export_for_agents", map[string]any{"filePath": path, "outDir": inside})
	if _, err := os.Stat(filepath.Join(inside, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	toolCall(t, h, "", "export_for_agents", map[string]any{"filePath": path, "outDir": outside})
	if _, err := os.Stat(filepath.Join(outside, "manifest.json")); err != nil {
		t.Fatalf("an external client may choose any folder: %v", err)
	}
}

func TestCLIExportForAgents(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "home.pen")
	if err := os.WriteFile(file, []byte(commentsDoc), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "for-agents")
	if handled, code := RunCLI([]string{"export", file, "--for-agents", "--out-dir", out}); !handled || code != 0 {
		t.Fatalf("export exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(out, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	if _, code := RunCLI([]string{"export", file, "--for-agents", "-f", "svg"}); code == 0 {
		t.Fatal("--for-agents accepted a format")
	}
}
