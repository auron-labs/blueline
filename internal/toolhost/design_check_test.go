package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"encoding/json"
	"strings"
	"testing"
)

func TestCheckDesignWithoutSystemSaysSo(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := newTestHost(map[string]*session.Session{"/p/plain.ble": session.New(doc)})
	got, err := h.Call("check_design", json.RawMessage(`{"filePath":"/p/plain.ble"}`))
	if err != nil {
		t.Fatal(err)
	}
	result := got.(map[string]any)
	if result["message"] == nil || len(result["findings"].([]ble.BindingFinding)) != 0 {
		t.Errorf("result = %+v", result)
	}
}

func TestCheckDesignBindConnectsLiteralsInOneStep(t *testing.T) {
	doc := parseFixture(t, "romlin.ble")
	doc.AddChild(nil, &ble.Node{ID: "plain", Type: "rectangle", Props: map[string]any{"fill": "#F4F0FAFF"}})
	s := session.New(doc)
	h := newTestHost(map[string]*session.Session{"/p/a.ble": s})
	if len(s.CheckFindings()) != 1 {
		t.Fatalf("setup findings = %+v", s.CheckFindings())
	}
	depth := s.WS.UndoDepth()
	got, err := h.Call("check_design", json.RawMessage(`{"filePath":"/p/a.ble","bind":true}`))
	if err != nil {
		t.Fatal(err)
	}
	result := got.(map[string]any)
	if result["boundCount"] != 1 || len(result["findings"].([]ble.BindingFinding)) != 0 || s.WS.UndoDepth()-depth != 1 {
		t.Errorf("result = %+v, undo steps = %d", result, s.WS.UndoDepth()-depth)
	}
	if s.Doc.Find("plain").Props["fill"] != "$romlin:color.ink" {
		t.Errorf("fill = %v", s.Doc.Find("plain").Props["fill"])
	}
}
