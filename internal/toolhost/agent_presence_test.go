package toolhost

import (
	"encoding/json"
	"maquette/internal/mqt"
	"maquette/internal/session"
	"strings"
	"testing"
	"time"
)

func presenceHost(t *testing.T) (*Host, *session.Session) {
	t.Helper()
	doc, err := mqt.Parse(strings.NewReader(`{"version":"1","children":[
		{"type":"frame","id":"card","x":0,"y":0,"width":100,"height":100,"children":[
			{"type":"rectangle","id":"swatch","width":10,"height":10}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := session.New(doc)
	return newTestHost(map[string]*session.Session{"/p/a.mqt": s}), s
}

func liveMarks(s *session.Session) []session.AgentMark {
	marks, _ := s.LiveAgentMarks(time.Now())
	return marks
}

func executeTool(t *testing.T, h *Host, src string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"filePath": "/p/a.mqt", "input": src})
	if _, err := h.Call("execute", payload); err != nil {
		t.Fatal(err)
	}
}

func markFor(marks []session.AgentMark, id string) (session.AgentMark, bool) {
	for _, m := range marks {
		if m.ID == id {
			return m, true
		}
	}
	return session.AgentMark{}, false
}

func TestAgentExecuteMarksReadAndChangedLayers(t *testing.T) {
	h, s := presenceHost(t)
	executeTool(t, h, `doc.get("swatch"); doc.set("card","x",5)`)
	read, ok := markFor(liveMarks(s), "swatch")
	if !ok || read.Write {
		t.Fatalf("swatch should be marked as read: %+v", liveMarks(s))
	}
	if wrote, ok := markFor(liveMarks(s), "card"); !ok || !wrote.Write {
		t.Fatalf("card should be marked as changed: %+v", liveMarks(s))
	}
}

func TestAgentMarksExpireAndSkipDeletedLayers(t *testing.T) {
	h, s := presenceHost(t)
	executeTool(t, h, `doc.set("swatch","width",20)`)
	executeTool(t, h, `doc.remove("swatch")`)
	now := time.Now()
	marks, layers := s.LiveAgentMarks(now)
	for i, m := range marks {
		if m.ID == "swatch" && layers[i] != nil {
			t.Fatal("a deleted layer must not resolve")
		}
	}
	if marks, _ := s.LiveAgentMarks(now.Add(session.AgentMarkLife + time.Second)); len(marks) != 0 {
		t.Fatalf("marks should expire, got %+v", marks)
	}
}

func TestAgentScreenshotMarksOnlyAnExplicitNode(t *testing.T) {
	h, s := presenceHost(t)
	call := func(extra string) {
		if _, err := h.Call("get_screenshot", json.RawMessage(`{"filePath":"/p/a.mqt"`+extra+`}`)); err != nil {
			t.Fatal(err)
		}
	}
	call("")
	if len(liveMarks(s)) != 0 {
		t.Fatal("a whole-document screenshot marks nothing")
	}
	call(`,"nodeId":"card"`)
	if m, ok := markFor(liveMarks(s), "card"); !ok || m.Write {
		t.Fatalf("card should be marked as read: %+v", liveMarks(s))
	}
}
