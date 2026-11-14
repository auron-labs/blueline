package editor

import (
	"encoding/json"
	"maquette/internal/mqt"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// checkFixture opens the Romlin design, with a copied colour and a missing
// token added, behind the tool socket.
func checkFixture(t *testing.T) (*canvas, string) {
	t.Helper()
	doc := seededCheckDocument(t)
	s := newCanvas(doc)
	path := filepath.Join(doc.Dir(), "romlin.mqt")
	return s, path
}

func seededCheckDocument(t *testing.T) *mqt.Document {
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
	f, err := os.Open(filepath.Join(dir, "romlin.mqt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := mqt.Parse(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	seedCheckFindings(doc)
	return doc
}

func TestCheckDesignToolReportsFindings(t *testing.T) {
	s, path := checkFixture(t)
	h := newTestHost(map[string]*session.Session{path: s.Session})
	before := s.WS.UndoDepth()
	res, err := h.Call("check_design", json.RawMessage(`{"filePath":`+strconv.Quote(path)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		FilePath string
		Message  string
		Findings []mqt.BindingFinding
	}
	raw, _ := json.Marshal(res)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.FilePath != path || out.Message != "" {
		t.Errorf("result = %+v", out)
	}
	kinds := map[string]mqt.BindingFinding{}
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
	if s.WS.UndoDepth() != before {
		t.Error("check_design edited the design")
	}

	if _, err := h.Call("check_design", json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "filePath") {
		t.Errorf("missing filePath: %v", err)
	}
}

func TestBindFindingFixesOneFindingInOneUndoStep(t *testing.T) {
	s, _ := checkFixture(t)
	s.InvalidateLayout()
	findings := s.scopedFindings()
	if len(findings) != 2 {
		t.Fatalf("findings = %+v", findings)
	}
	literal := findings[0]
	if literal.Kind != mqt.FindingLiteral {
		literal = findings[1]
	}
	before := s.WS.UndoDepth()
	if err := s.WS.BindToken(literal.NodeID, literal.Property, literal.SuggestedTokens[0]); err != nil {
		t.Fatal(err)
	}
	if got := s.WS.UndoDepth() - before; got != 1 {
		t.Fatalf("bind took %d undo steps", got)
	}
	if v := s.Doc.Find(literal.NodeID).Props["fill"]; v != literal.SuggestedTokens[0] {
		t.Errorf("fill = %v", v)
	}
	if rest := s.scopedFindings(); len(rest) != 1 || rest[0].Kind != mqt.FindingMissingToken {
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

	s.WS.Undo()
	if v := s.Doc.Find(literal.NodeID).Props["fill"]; v != "#f4f0fa" {
		t.Errorf("undo left fill = %v", v)
	}
}

// A frame overlapping two others has a finding for each, and the inspector
// lists both.
func TestChecksListAFrameOverlappingTwoOthers(t *testing.T) {
	doc, err := mqt.Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"wide","type":"frame","width":300,"height":100},
		{"id":"left","type":"frame","x":10,"width":50,"height":50},
		{"id":"right","type":"frame","x":200,"width":50,"height":50}
	]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &editorApp{doc: &harnessDocument{}, cv: newCanvas(doc)}
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	if !tt.HasText("DESIGN CHECK · 2") {
		t.Fatalf("checks: %v", tt.Texts())
	}
}
