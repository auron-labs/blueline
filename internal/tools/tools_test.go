package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"penpoc/internal/pen"
	"penpoc/internal/session"
	"strings"
	"testing"
)

func TestToolTableAndDefinitionsAgree(t *testing.T) {
	definitions, err := toolDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tl := range tools {
		if seen[tl.name] {
			t.Errorf("tool %s is listed twice", tl.name)
		}
		seen[tl.name] = true
		if definitions[tl.name] == nil {
			t.Errorf("tool %s has no definition in mcp_tools.json", tl.name)
		}
	}
	for name := range definitions {
		if !seen[name] {
			t.Errorf("mcp_tools.json defines %s, which is not a tool", name)
		}
	}
}

func TestExecuteFindReturnsThePlainNode(t *testing.T) {
	s := plainSession(t)
	out, err := runSnippet(s, "const id = doc.create('rectangle', {width: 20, name: 'Box'}); const n = doc.find(id); n.width = 99; return {n: n, again: doc.find(id), missing: doc.find('nope')}", "find")
	if err != nil {
		t.Fatal(err)
	}
	result := out.(map[string]any)["result"].(map[string]any)
	node := result["n"].(map[string]any)
	if node["type"] != "rectangle" || node["name"] != "Box" || node["id"] == nil {
		t.Fatalf("find returned %v", node)
	}
	if again := result["again"].(map[string]any); again["width"] != float64(20) {
		t.Fatalf("editing the returned object changed the document: %v", again)
	}
	if result["missing"] != nil {
		t.Fatalf("find of an unknown id returned %v", result["missing"])
	}
}

func plainSession(t *testing.T) *session.Session {
	t.Helper()
	d := pen.NewDocument()
	d.SetDir(t.TempDir())
	return session.New(d)
}

func readCapture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "session", "testdata", "dom_capture.json"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestToolHost covers get_app_state, execute over the
// tool-request protocol, get_style, read_skill.
func TestToolHost(t *testing.T) {
	d := pen.NewDocument()
	d.SetDir(t.TempDir())
	s := session.New(d)
	h := newTestHost(map[string]*session.Session{"/tmp/a.pen": s})

	st, err := h.Call("get_app_state", nil)
	if err != nil || st.(map[string]any)["app"] != "penpoc" {
		t.Fatalf("app state: %v %v", st, err)
	}
	res, err := h.Call("execute", json.RawMessage(
		`{"filePath":"/tmp/a.pen","input":"doc.create('rectangle',{x:1,y:2,width:5,height:6,fill:'#FF0000'})"}`))
	if err != nil {
		t.Fatal(err)
	}
	if d.NodeCount() != 1 {
		t.Fatalf("execute added %d nodes", d.NodeCount())
	}
	r := res.(map[string]any)
	if r["ok"] != true {
		t.Fatalf("execute result: %v", r)
	}
	// Bad input reports an error and leaves the doc alone.
	before := d.NodeCount()
	if _, err := h.Call("execute", json.RawMessage(
		`{"filePath":"/tmp/a.pen","input":"syntax((("}`)); err == nil {
		t.Fatal("expected execute error")
	}
	if d.NodeCount() != before {
		t.Fatal("failed execute mutated document")
	}
	if _, err := h.Call("execute", json.RawMessage(
		`{"filePath":"/tmp/missing.pen","input":"1"}`)); err == nil {
		t.Fatal("expected doc-not-open error")
	}
	st2, err := h.Call("get_style", json.RawMessage(`{"name":"starter"}`))
	if err != nil || st2.(map[string]any)["name"] != "starter" {
		t.Fatalf("get_style: %v %v", st2, err)
	}
	if txt := ReadSkill(""); !strings.Contains(txt, "execute") {
		t.Fatal("SKILL.md missing")
	}
}
