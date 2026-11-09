package editor

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"penpoc/internal/pen"
)

func presenceHost(t *testing.T) (*toolHost, *session) {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[
		{"type":"frame","id":"card","x":0,"y":0,"width":100,"height":100,"children":[
			{"type":"rectangle","id":"swatch","width":10,"height":10}]}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := newSession(doc)
	s.refresh()
	return &toolHost{sessions: map[string]*session{"/p/a.pen": s}}, s
}

func executeTool(t *testing.T, h *toolHost, src string) {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"filePath": "/p/a.pen", "input": src})
	if _, err := h.call("execute", payload); err != nil {
		t.Fatal(err)
	}
}

func markFor(marks []agentMark, id string) (agentMark, bool) {
	for _, m := range marks {
		if m.id == id {
			return m, true
		}
	}
	return agentMark{}, false
}

func TestAgentExecuteMarksReadAndChangedLayers(t *testing.T) {
	h, s := presenceHost(t)
	executeTool(t, h, `doc.get("swatch"); doc.set("card","x",5)`)
	read, ok := markFor(s.agentMarks, "swatch")
	if !ok || read.write {
		t.Fatalf("swatch should be marked as read: %+v", s.agentMarks)
	}
	if wrote, ok := markFor(s.agentMarks, "card"); !ok || !wrote.write {
		t.Fatalf("card should be marked as changed: %+v", s.agentMarks)
	}
}

func TestAgentMarksExpireAndSkipDeletedLayers(t *testing.T) {
	h, s := presenceHost(t)
	executeTool(t, h, `doc.set("swatch","width",20)`)
	executeTool(t, h, `doc.remove("swatch")`)
	now := time.Now()
	marks, layers := s.liveAgentMarks(now)
	for i, m := range marks {
		if m.id == "swatch" && layers[i] != nil {
			t.Fatal("a deleted layer must not resolve")
		}
	}
	if marks, _ := s.liveAgentMarks(now.Add(agentMarkLife + time.Second)); len(marks) != 0 {
		t.Fatalf("marks should expire, got %+v", marks)
	}
}

func TestAgentMarksStayBounded(t *testing.T) {
	_, s := presenceHost(t)
	for i := 0; i < 500; i++ {
		s.markAgent(true, fmt.Sprintf("n%d", i))
	}
	if len(s.agentMarks) != maxAgentMarks {
		t.Fatalf("marks = %d, want %d", len(s.agentMarks), maxAgentMarks)
	}
	if s.agentMarks[len(s.agentMarks)-1].id != "n499" {
		t.Fatal("the latest marks should be kept")
	}
}

func TestAgentScreenshotMarksOnlyAnExplicitNode(t *testing.T) {
	h, s := presenceHost(t)
	call := func(extra string) {
		if _, err := h.call("get_screenshot", json.RawMessage(`{"filePath":"/p/a.pen"`+extra+`}`)); err != nil {
			t.Fatal(err)
		}
	}
	call("")
	if len(s.agentMarks) != 0 {
		t.Fatal("a whole-document screenshot marks nothing")
	}
	call(`,"nodeId":"card"`)
	if m, ok := markFor(s.agentMarks, "card"); !ok || m.write {
		t.Fatalf("card should be marked as read: %+v", s.agentMarks)
	}
}
