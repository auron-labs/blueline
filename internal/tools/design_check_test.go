package tools

import (
	"encoding/json"
	"penpoc/internal/pen"
	"penpoc/internal/session"
	"strings"
	"testing"
)

func TestCheckDesignWithoutSystemSaysSo(t *testing.T) {
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := newTestHost(map[string]*session.Session{"/p/plain.pen": session.New(doc)})
	got, err := h.Call("check_design", json.RawMessage(`{"filePath":"/p/plain.pen"}`))
	if err != nil {
		t.Fatal(err)
	}
	result := got.(map[string]any)
	if result["message"] == nil || len(result["findings"].([]pen.BindingFinding)) != 0 {
		t.Errorf("result = %+v", result)
	}
}
