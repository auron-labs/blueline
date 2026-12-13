package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// checkFixture opens the Romlin design, with a copied colour and a missing
// token added, behind the tool socket.
func checkFixture(t *testing.T) (*canvas, string) {
	t.Helper()
	doc := seededCheckDocument(t)
	s := newCanvas(doc)
	path := filepath.Join(doc.Dir(), "romlin.ble")
	return s, path
}

func seededCheckDocument(t *testing.T) *ble.Document {
	t.Helper()
	dir := t.TempDir()
	for _, name := range harnessFiles {
		data, err := os.ReadFile(filepath.Join("..", "..", "fixtures", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil { //nolint:gosec // G703: test writes fixture names into t.TempDir()
			t.Fatal(err)
		}
	}
	f, err := os.Open(filepath.Join(dir, "romlin.ble"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	doc, err := ble.Parse(f, dir)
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
		FilePath string               `json:"filePath"`
		Message  string               `json:"message"`
		Findings []ble.BindingFinding `json:"findings"`
	}
	raw, _ := json.Marshal(res)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.FilePath != path || out.Message != "" {
		t.Errorf("result = %+v", out)
	}
	kinds := map[string]ble.BindingFinding{}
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
	findings := s.CheckFindings()
	if len(findings) != 2 {
		t.Fatalf("findings = %+v", findings)
	}
	literal := findings[0]
	if literal.Kind != ble.FindingLiteral {
		literal = findings[1]
	}
	before := s.WS.UndoDepth()
	if err := s.WS.BindToken(literal.NodeID, literal.Property, literal.SuggestedTokens[0]); err != nil {
		t.Fatal(err)
	}
	if got := s.WS.UndoDepth() - before; got != 1 {
		t.Fatalf("bind took %d undo steps", got)
	}
	if v := s.Doc.Find(literal.NodeID).Value("fill"); v != literal.SuggestedTokens[0] {
		t.Errorf("fill = %v", v)
	}
	if rest := s.CheckFindings(); len(rest) != 1 || rest[0].Kind != ble.FindingMissingToken {
		t.Errorf("after the fix: %+v", rest)
	}

	s.WS.Undo()
	if v := s.Doc.Find(literal.NodeID).Value("fill"); v != "#f4f0fa" {
		t.Errorf("undo left fill = %v", v)
	}
}

// A frame overlapping two others has a finding for each, and the Design tab
// lists both, as warnings.
func TestChecksListAFrameOverlappingTwoOthers(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"wide","name":"wide","type":"frame","width":300,"height":100},
		{"id":"left","name":"left","type":"frame","x":10,"width":50,"height":50},
		{"id":"right","name":"right","type":"frame","x":200,"width":50,"height":50}
	]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &editorApp{doc: &harnessDocument{}, cv: newCanvas(doc), inspectorTab: "Design"}
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	if err := tt.Click("Show Overlapping screens"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, want := range []string{"Overlaps left. Move one clear.", "Overlaps right. Move one clear."} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in %v", want, tt.Texts())
		}
	}
}

// The Design tab counts the design's errors once a frame has shown it, and
// again after an edit.
func TestDesignTabCountsErrorsAfterEachChange(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"card","type":"frame","width":100,"height":100,"fill":"$missing"}
	]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &editorApp{doc: &harnessDocument{}, cv: newCanvas(doc)}
	tt := newTester(a.view, 1440, 900)
	settle(tt)
	settle(tt)
	if !slices.Contains(tt.Texts(), "1") {
		t.Fatalf("no error count: %q", tt.Texts())
	}
	card := a.cv.FindPath("card")
	if err := a.cv.editProps("Fill", card, func() { a.cv.setProp(card, "fill", "#ffffff") }); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	settle(tt)
	if slices.Contains(tt.Texts(), "1") {
		t.Fatalf("the error count stayed: %q", tt.Texts())
	}
}
