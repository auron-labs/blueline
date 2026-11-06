package editor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"penpoc/internal/pen"
)

// checkFixture opens the Romlin design, with a copied colour and a missing
// token added, behind the tool socket.
func checkFixture(t *testing.T) (*session, string) {
	t.Helper()
	pen.TextMeasure = pen.EstimateMeasurer{}
	doc := seededCheckDocument(t)
	s := newSession(doc)
	path := filepath.Join(doc.Dir(), "romlin.pen")
	return s, path
}

func seededCheckDocument(t *testing.T) *pen.Document {
	t.Helper()
	dir := t.TempDir()
	for _, name := range harnessFiles {
		data, err := os.ReadFile(filepath.Join("..", "..", "fixtures", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(filepath.Join(dir, "romlin.pen"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := pen.Parse(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	seedCheckFindings(doc)
	return doc
}

func TestCheckDesignToolReportsFindings(t *testing.T) {
	s, path := checkFixture(t)
	h := &toolHost{sessions: map[string]*session{path: s}}
	sock := shortSockPath(t)
	ln, err := serveToolSocket(h, sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	cs := connectMCP(t, sock)

	before := s.ws.UndoDepth()
	res := callTool(t, cs, "check_design", map[string]any{"filePath": path})
	if res.IsError {
		t.Fatal(resultText(t, res))
	}
	var out struct {
		FilePath string
		Message  string
		Findings []pen.BindingFinding
	}
	if err := json.Unmarshal([]byte(resultText(t, res)), &out); err != nil {
		t.Fatal(err)
	}
	if out.FilePath != path || out.Message != "" {
		t.Errorf("result = %+v", out)
	}
	kinds := map[string]pen.BindingFinding{}
	for _, f := range out.Findings {
		kinds[f.NodeID+"/"+f.Kind] = f
	}
	if f := kinds["copied-ink/literal"]; f.Property != "fill" || len(f.SuggestedTokens) != 1 || f.SuggestedTokens[0] != "$romlin:color.ink" {
		t.Errorf("literal finding = %+v in %+v", f, out.Findings)
	}
	if f := kinds["lost-token/missing-token"]; f.Value != "$romlin:color.gone" {
		t.Errorf("missing-token finding = %+v", f)
	}
	if len(out.Findings) != 2 {
		t.Errorf("findings = %+v", out.Findings)
	}
	if s.ws.UndoDepth() != before {
		t.Error("check_design edited the design")
	}

	if res := callTool(t, cs, "check_design", map[string]any{}); !res.IsError || !strings.Contains(resultText(t, res), "filePath") {
		t.Errorf("missing filePath: %+v", res)
	}
}

func TestCheckDesignWithoutSystemSaysSo(t *testing.T) {
	doc, err := pen.Parse(strings.NewReader(`{"version":"2.22","children":[]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &toolHost{sessions: map[string]*session{"/p/plain.pen": newSession(doc)}}
	got, err := h.call("check_design", json.RawMessage(`{"filePath":"/p/plain.pen"}`))
	if err != nil {
		t.Fatal(err)
	}
	result := got.(map[string]any)
	if result["message"] == nil || len(result["findings"].([]pen.BindingFinding)) != 0 {
		t.Errorf("result = %+v", result)
	}
}

func TestBindFindingFixesOneFindingInOneUndoStep(t *testing.T) {
	s, _ := checkFixture(t)
	s.refresh()
	findings := s.scopedFindings()
	if len(findings) != 2 {
		t.Fatalf("findings = %+v", findings)
	}
	literal := findings[0]
	if literal.Kind != pen.FindingLiteral {
		literal = findings[1]
	}
	before := s.ws.UndoDepth()
	if err := s.bindFinding(literal, literal.SuggestedTokens[0]); err != nil {
		t.Fatal(err)
	}
	if got := s.ws.UndoDepth() - before; got != 1 {
		t.Fatalf("bind took %d undo steps", got)
	}
	if v := s.doc.Find(literal.NodeID).Props["fill"]; v != literal.SuggestedTokens[0] {
		t.Errorf("fill = %v", v)
	}
	if rest := s.scopedFindings(); len(rest) != 1 || rest[0].Kind != pen.FindingMissingToken {
		t.Errorf("after the fix: %+v", rest)
	}

	// Selecting a layer scopes the list to it.
	s.selectNode("lost-token")
	if scoped := s.scopedFindings(); len(scoped) != 1 || scoped[0].NodeID != "lost-token" {
		t.Errorf("scoped = %+v", scoped)
	}
	s.selectNode("screen-title")
	if scoped := s.scopedFindings(); len(scoped) != 0 {
		t.Errorf("screen-title scoped = %+v", scoped)
	}

	s.ws.Undo()
	if v := s.doc.Find(literal.NodeID).Props["fill"]; v != "#f4f0fa" {
		t.Errorf("undo left fill = %v", v)
	}
}
