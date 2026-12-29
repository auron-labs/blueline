package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

const commentsDoc = `{"version":"1","children":[
	{"type":"frame","id":"home","name":"Home","x":0,"y":0,"width":200,"height":120,"fill":"#FFFFFF","children":[
		{"type":"rectangle","id":"hero","name":"Hero","x":10,"y":10,"width":80,"height":40,"fill":"#336699"},
		{"type":"note","id":"n1","x":100,"y":10,"width":80,"height":40,"content":"Keep the hero short"}]},
	{"type":"frame","id":"settings","name":"Settings","x":300,"y":0,"width":200,"height":120,"fill":"#EEEEEE"}]}`

func commentSession(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(commentsDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newCanvas(doc)
	return s
}

func runTool(t *testing.T, h *toolhost.Host, name string, args map[string]any) map[string]any {
	t.Helper()
	payload, _ := json.Marshal(args)
	out, err := h.Call(name, payload)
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

func TestCommentOnRemovedLayerIsListedAsDetached(t *testing.T) {
	s := commentSession(t)
	h := newTestHost(map[string]*session.Session{"/p/a.ble": s.Session})
	runTool(t, h, "add_comment", map[string]any{"filePath": "/p/a.ble", "nodeId": "hero", "text": "Fix"})
	if err := s.WS.Delete(s.Doc.Find("hero")); err != nil {
		t.Fatal(err)
	}
	s.InvalidateLayout()
	got := runTool(t, h, "list_comments", map[string]any{"filePath": "/p/a.ble"})["comments"].([]any)[0].(map[string]any)
	if got["detached"] != true || got["nodeId"] != "hero" {
		t.Fatalf("comment %v", got)
	}
	if pins := s.commentPins(); len(pins) != 0 {
		t.Fatalf("a detached comment has no pin: %v", pins)
	}
}

func TestCommentsNeverAppearInRenders(t *testing.T) {
	s := commentSession(t)
	before, _, err := s.ScreenshotPNG(func(step func()) { step() }, "", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, anchor := range []string{"hero", ""} {
		point := (*ble.CommentPoint)(nil)
		if anchor == "" {
			point = &ble.CommentPoint{X: 20, Y: 20}
		}
		if _, err := s.WS.AddComment(ble.ByPerson, "note", anchor, point); err != nil {
			t.Fatal(err)
		}
	}
	s.InvalidateLayout()
	after, _, err := s.ScreenshotPNG(func(step func()) { step() }, "", nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("comments changed the rendered image")
	}
}

func TestCommentToolPinsLayersAndPoints(t *testing.T) {
	s := commentSession(t)
	s.Tool = session.ToolComment
	s.pressComments(s.toScreen(ble.Point{X: 20, Y: 20})) // over Hero's frame
	if d := s.comments.draft; d == nil || d.nodeID != "home" {
		t.Fatalf("draft %+v; a first click takes the screen", s.comments.draft)
	}
	s.comments.draft.text = "Looks heavy"
	s.saveCommentDraft()
	s.Tool = session.ToolComment
	s.pressComments(s.toScreen(ble.Point{X: 700, Y: 700})) // empty canvas
	if d := s.comments.draft; d == nil || d.point == nil {
		t.Fatalf("draft %+v", d)
	}
	s.comments.draft.text = "Loose thought"
	s.saveCommentDraft()

	list := s.Doc.Comments()
	if len(list) != 2 || list[0].NodeID != "home" || list[1].Point == nil || list[0].Author != ble.ByPerson {
		t.Fatalf("comments %+v", list)
	}
	pins := s.commentPins()
	if len(pins) != 2 {
		t.Fatalf("pins %v", pins)
	}
	s.comments.focus = ""
	s.Tool = session.ToolSelect
	if !s.pressComments(ble.Point{X: float64(pins[0].x), Y: float64(pins[0].y)}) || s.comments.focus != list[0].ID {
		t.Fatal("pressing a pin did not choose its comment")
	}
}

func TestCommentsPanelFiltersResolvesAndDeletes(t *testing.T) {
	s := commentSession(t)
	s.sh.prefs.Appearance = "dark"
	for _, text := range []string{"First note", "Second note"} {
		if _, err := s.WS.AddComment(ble.ByPerson, text, "hero", nil); err != nil {
			t.Fatal(err)
		}
	}
	a := &editorApp{cv: s}
	tt := testerIn(s.sh.prefs, a.view, 1440, 900)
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
	if len(s.Doc.Comments()) != 1 {
		t.Fatalf("comments after delete: %+v", s.Doc.Comments())
	}
}
