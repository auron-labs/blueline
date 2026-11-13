package toolhost

import (
	"encoding/json"
	"maquette/internal/mqt"
	"maquette/internal/session"
	"strings"
	"testing"
)

func TestCheckDesignWithoutSystemSaysSo(t *testing.T) {
	doc, err := mqt.Parse(strings.NewReader(`{"version":"1","children":[]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := newTestHost(map[string]*session.Session{"/p/plain.mqt": session.New(doc)})
	got, err := h.Call("check_design", json.RawMessage(`{"filePath":"/p/plain.mqt"}`))
	if err != nil {
		t.Fatal(err)
	}
	result := got.(map[string]any)
	if result["message"] == nil || len(result["findings"].([]mqt.BindingFinding)) != 0 {
		t.Errorf("result = %+v", result)
	}
}

func TestCheckDesignBindConnectsLiteralsInOneStep(t *testing.T) {
	doc := parseFixture(t, "romlin.mqt")
	doc.AddChild(nil, &mqt.Node{ID: "plain", Type: "rectangle", Props: map[string]any{"fill": "#F4F0FAFF"}})
	s := session.New(doc)
	h := newTestHost(map[string]*session.Session{"/p/a.mqt": s})
	if len(s.CheckFindings()) != 1 {
		t.Fatalf("setup findings = %+v", s.CheckFindings())
	}
	depth := s.WS.UndoDepth()
	got, err := h.Call("check_design", json.RawMessage(`{"filePath":"/p/a.mqt","bind":true}`))
	if err != nil {
		t.Fatal(err)
	}
	result := got.(map[string]any)
	if result["boundCount"] != 1 || len(result["findings"].([]mqt.BindingFinding)) != 0 || s.WS.UndoDepth()-depth != 1 {
		t.Errorf("result = %+v, undo steps = %d", result, s.WS.UndoDepth()-depth)
	}
	if s.Doc.Find("plain").Props["fill"] != "$romlin:color.ink" {
		t.Errorf("fill = %v", s.Doc.Find("plain").Props["fill"])
	}
}
