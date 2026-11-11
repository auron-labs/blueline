package tools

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
