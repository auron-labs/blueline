package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"blueline/internal/session"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func candidateCardJSON(id, content string, x int) string {
	return fmt.Sprintf(`{"id":%q,"type":"frame","x":%d,"y":0,"width":120,"height":80,"fill":"#ffffff","padding":10,"layout":"vertical","children":[
		{"id":%q,"type":"text","content":%q,"fontSize":16,"fill":"#111111"},
		{"id":%q,"type":"rectangle","x":4,"y":5,"width":16,"height":16,"fill":"#3366ff"},
		{"id":%q,"type":"text","content":"Value","fontSize":12,"fill":"#666666"}]}`,
		id, x, id+"-title", content, id+"-swatch", id+"-value")
}

func candidateDesign(children ...string) string {
	return `{"version":"1","children":[` + strings.Join(children, ",") + `]}`
}

func writeDesignFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func projectWithOpener(t *testing.T, h *Host, root string) {
	t.Helper()
	testEnv(h).projectList = func() []projects.Project { return []projects.Project{{Name: "Project", Path: root}} }
	testEnv(h).open = func(path string) (string, error) {
		data, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			return "", fmt.Errorf("read design: %w", err)
		}
		doc, err := ble.Parse(strings.NewReader(string(data)), filepath.Dir(path))
		if err != nil {
			return "", err
		}
		h.RegisterSession("", path, session.New(doc))
		return path, nil
	}
}

func checkDesignResult(t *testing.T, h *Host, path string, nodeIDs ...string) map[string]any {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{"filePath": path, "nodeIds": nodeIDs})
	got, err := h.Call("check_design", payload)
	if err != nil {
		t.Fatal(err)
	}
	return got.(map[string]any)
}

func componentCandidates(result map[string]any) []ble.Finding {
	var out []ble.Finding
	for _, finding := range result["findings"].([]ble.Finding) {
		if finding.Kind == ble.FindingComponentCandidate {
			out = append(out, finding)
		}
	}
	return out
}

func TestCheckDesignReportsDuplicatesAcrossProjectWithoutOpeningThem(t *testing.T) {
	root := t.TempDir()
	designs := filepath.Join(root, ".blueline")
	a := filepath.Join(designs, "A.ble")
	b := filepath.Join(designs, "B.ble")
	writeDesignFile(t, a, candidateDesign(candidateCardJSON("card-a", "First", 0)))
	writeDesignFile(t, b, candidateDesign(candidateCardJSON("card-b", "Second", 200)))
	writeDesignFile(t, filepath.Join(designs, "Broken.ble"), `{"version":"1",`)
	writeDesignFile(t, filepath.Join(designs, "Theme.lib.ble"), candidateDesign(candidateCardJSON("card-system", "System", 400)))

	h := newTestHost(nil)
	projectWithOpener(t, h, root)
	result := checkDesignResult(t, h, a)
	found := componentCandidates(result)
	if len(found) != 1 {
		t.Fatalf("component findings = %+v, all = %+v", found, result["findings"])
	}
	candidate := found[0].Candidate
	if candidate == nil || candidate.Count != 2 || candidate.Files != 2 || candidate.Nodes != 4 || candidate.Variant {
		t.Fatalf("candidate = %+v", candidate)
	}
	if found[0].NodeID != "card-a" || candidate.Occurrences[0].FilePath != docpath.Canonical(a) || candidate.Occurrences[1].FilePath != docpath.Canonical(b) {
		t.Fatalf("finding/occurrences = %+v %+v", found[0], candidate.Occurrences)
	}
	if h.Session(b) != nil {
		t.Fatal("scanning opened the sibling design")
	}
	if h.Session(a) == nil {
		t.Fatal("check_design did not open the checked design")
	}
	if !strings.Contains(found[0].Problem, "2 copies") || !strings.Contains(found[0].Problem, "2 files") {
		t.Fatalf("problem = %q", found[0].Problem)
	}
}

func TestCheckDesignCapsComponentCandidatePayload(t *testing.T) {
	root := t.TempDir()
	designs := filepath.Join(root, ".blueline")
	a := filepath.Join(designs, "A.ble")
	const copies = 200
	children := make([]string, 0, copies)
	longContent := strings.Repeat("long content ", 80)
	for i := range copies {
		id := fmt.Sprintf("card-%03d", i)
		children = append(children, candidateCardJSON(id, fmt.Sprintf("%03d %s", i, longContent), i*150))
	}
	writeDesignFile(t, a, candidateDesign(children...))

	h := newTestHost(nil)
	projectWithOpener(t, h, root)
	found := componentCandidates(checkDesignResult(t, h, a, "card-000"))
	if len(found) != 1 {
		t.Fatalf("component findings = %+v", found)
	}
	candidate := found[0].Candidate
	if candidate == nil || candidate.Count != copies {
		t.Fatalf("candidate = %+v", candidate)
	}
	if len(candidate.Occurrences) != componentCandidateOccurrenceLimit || candidate.OccurrencesOmitted != copies-componentCandidateOccurrenceLimit {
		t.Fatalf("occurrence sample = %d omitted %d", len(candidate.Occurrences), candidate.OccurrencesOmitted)
	}
	for _, override := range candidate.Overrides {
		if len(override.Values) != len(candidate.Occurrences) || override.ValuesOmitted != candidate.Count-len(candidate.Occurrences) {
			t.Fatalf("override values do not align with the occurrence sample: %+v", override)
		}
		for _, value := range override.Values {
			if text, ok := value.(string); ok && len(text) > componentCandidateStringValueBytes+40 {
				t.Fatalf("override value was not truncated (%d bytes): %q", len(text), text)
			}
		}
	}
}

func repeatedTextGroupJSON(id string, textCount int, content string, x int) string {
	children := make([]string, 0, textCount)
	for i := range textCount {
		children = append(children, fmt.Sprintf(`{"id":%q,"type":"text","content":%q,"fontSize":14,"fill":"#111111"}`, fmt.Sprintf("%s-text-%d", id, i), content))
	}
	return fmt.Sprintf(`{"id":%q,"type":"frame","x":%d,"y":0,"width":300,"height":4000,"fill":"#ffffff","padding":10,"layout":"vertical","children":[%s]}`, id, x, strings.Join(children, ","))
}

func TestCheckDesignSharesComponentCandidatePayloadBudget(t *testing.T) {
	root := t.TempDir()
	designs := filepath.Join(root, ".blueline")
	a := filepath.Join(designs, "A.ble")
	children := make([]string, 0, 48)
	for kind := range 4 {
		for replica := range 12 {
			id := fmt.Sprintf("group-%d-%02d", kind, replica)
			content := fmt.Sprintf("%s %s", id, strings.Repeat("verbose repeated content ", 30))
			children = append(children, repeatedTextGroupJSON(id, kind+3, content, (kind*12+replica)*400))
		}
	}
	writeDesignFile(t, a, candidateDesign(children...))

	h := newTestHost(nil)
	projectWithOpener(t, h, root)
	found := componentCandidates(checkDesignResult(t, h, a, "group-0-00", "group-1-00", "group-2-00", "group-3-00"))
	if len(found) != 4 {
		t.Fatalf("component findings = %+v", found)
	}
	total := 0
	for _, finding := range found {
		raw, err := json.Marshal(finding.Candidate)
		if err != nil {
			t.Fatal(err)
		}
		total += len(raw)
	}
	if total > componentCandidatesPayloadBytes {
		t.Fatalf("component candidate payloads total %d bytes", total)
	}
}

func TestCapComponentCandidateCapsOverridesAndSamplesAcrossFiles(t *testing.T) {
	candidate := ble.ComponentCandidate{Count: 12, Files: 2}
	for i := range 12 {
		file := "a.ble"
		if i%2 == 1 {
			file = "b.ble"
		}
		candidate.Occurrences = append(candidate.Occurrences, ble.ComponentOccurrence{FilePath: file, NodeID: fmt.Sprintf("n%d", i)})
	}
	for i := range 10 {
		values := make([]any, 12)
		for j := range values {
			values[j] = j
		}
		candidate.Overrides = append(candidate.Overrides, ble.ComponentOverride{Path: "x", Property: fmt.Sprintf("p%d", i), Values: values})
	}

	capped := capComponentCandidateWithin(candidate, componentCandidatePayloadBytes)
	if len(capped.Occurrences) != componentCandidateOccurrenceLimit || capped.OccurrencesOmitted != 4 {
		t.Fatalf("occurrences = %+v omitted %d", capped.Occurrences, capped.OccurrencesOmitted)
	}
	seen := map[string]bool{}
	for _, occurrence := range capped.Occurrences {
		seen[occurrence.FilePath] = true
	}
	if !seen["a.ble"] || !seen["b.ble"] {
		t.Fatalf("sample does not represent both files: %+v", capped.Occurrences)
	}
	if len(capped.Overrides) != componentCandidateOverrideLimit || capped.OverridesOmitted != 2 {
		t.Fatalf("overrides = %d omitted %d", len(capped.Overrides), capped.OverridesOmitted)
	}
}

func TestCapComponentCandidateKeepsLargePayloadsBounded(t *testing.T) {
	candidate := ble.ComponentCandidate{Count: 12, Files: 1}
	for i := range 12 {
		candidate.Occurrences = append(candidate.Occurrences, ble.ComponentOccurrence{FilePath: "a.ble", NodeID: fmt.Sprintf("n%d", i)})
	}
	for i := range 10 {
		values := make([]any, 12)
		for j := range values {
			values[j] = strings.Repeat(fmt.Sprintf("value-%d-%d ", i, j), 20)
		}
		candidate.Overrides = append(candidate.Overrides, ble.ComponentOverride{Path: "node", Property: fmt.Sprintf("property-%d", i), Values: values})
	}

	capped := capComponentCandidateWithin(candidate, componentCandidatePayloadBytes)
	raw, err := json.Marshal(capped)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > componentCandidatePayloadBytes {
		t.Fatalf("capped payload is %d bytes: %s", len(raw), raw)
	}
	if len(capped.Occurrences) == 0 || capped.OccurrencesOmitted == 0 {
		t.Fatalf("payload cap lost the occurrence sample: %+v", capped)
	}
}

func TestOrdinaryProjectDesignsSkipsLibrariesAndNonDesigns(t *testing.T) {
	root := t.TempDir()
	designs := filepath.Join(root, ".blueline")
	writeDesignFile(t, filepath.Join(designs, "A.ble"), candidateDesign())
	writeDesignFile(t, filepath.Join(designs, "Theme.lib.ble"), candidateDesign())
	writeDesignFile(t, filepath.Join(designs, "notes.txt"), "not a design")

	got, err := ordinaryProjectDesigns(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || filepath.Base(got[0]) != "A.ble" {
		t.Fatalf("ordinaryProjectDesigns = %+v", got)
	}
}

func TestComponentCandidateScanSkipsAndCachesMalformedSibling(t *testing.T) {
	root := t.TempDir()
	designs := filepath.Join(root, ".blueline")
	a := filepath.Join(designs, "A.ble")
	broken := filepath.Join(designs, "Broken.ble")
	writeDesignFile(t, a, candidateDesign())
	writeDesignFile(t, broken, `{"version":"1",`)

	h := newTestHost(nil)
	projectWithOpener(t, h, root)
	_ = checkDesignResult(t, h, a)
	item := h.componentScans.entries().Get(docpath.Canonical(broken))
	if item == nil {
		t.Fatalf("malformed sibling was not cached; entries = %v", h.componentScans.entries().Keys())
	}
	entry := item.Value()
	if entry.err == nil || entry.index != nil {
		t.Fatalf("malformed sibling cache entry = %+v", entry)
	}
}

func TestComponentScanCostIncludesRetainedNodes(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(candidateDesign(candidateCardJSON("card-a", "First", 0))), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	index := ble.NewSubtreeIndex(doc)
	want := int64(1000 + index.NodeCount()*componentScanNodeCostBytes)
	if got := componentScanCost(1000, index); got != want {
		t.Fatalf("componentScanCost = %d, want %d", got, want)
	}
}

func candidateCardNode(id, content string) *ble.Node {
	card := ble.NewNode(id, "frame", map[string]any{"x": 0., "y": 0., "width": 120., "height": 80., "fill": "#ffffff", "padding": 10., "layout": "vertical"})
	card.AppendChild(ble.NewNode(id+"-title", "text", map[string]any{"content": content, "fontSize": 16., "fill": "#111111"}))
	card.AppendChild(ble.NewNode(id+"-swatch", "rectangle", map[string]any{"x": 4., "y": 5., "width": 16., "height": 16., "fill": "#3366ff"}))
	card.AppendChild(ble.NewNode(id+"-value", "text", map[string]any{"content": "Value", "fontSize": 12., "fill": "#666666"}))
	return card
}

func TestComponentCandidateScanIncludesUnsavedOpenDocumentEdits(t *testing.T) {
	root := t.TempDir()
	designs := filepath.Join(root, ".blueline")
	a := filepath.Join(designs, "A.ble")
	b := filepath.Join(designs, "B.ble")
	writeDesignFile(t, a, candidateDesign())
	writeDesignFile(t, b, candidateDesign(candidateCardJSON("card-b", "Second", 200)))
	doc, err := ble.Parse(strings.NewReader(candidateDesign()), designs)
	if err != nil {
		t.Fatal(err)
	}
	open := session.New(doc)
	h := newTestHost(map[string]*session.Session{a: open})
	projectWithOpener(t, h, root)

	if found := componentCandidates(checkDesignResult(t, h, a)); len(found) != 0 {
		t.Fatalf("initial candidates = %+v", found)
	}
	if err := open.WS.EditSimple("Add card", func(d *ble.Document) { d.AddChild(nil, candidateCardNode("card-a", "First")) }); err != nil {
		t.Fatal(err)
	}
	found := componentCandidates(checkDesignResult(t, h, a))
	if len(found) != 1 || found[0].Candidate.Count != 2 {
		t.Fatalf("unsaved edit was not scanned: %+v", found)
	}
}

func TestComponentCandidateCacheInvalidatesWhenAClosedFileChanges(t *testing.T) {
	root := t.TempDir()
	designs := filepath.Join(root, ".blueline")
	a := filepath.Join(designs, "A.ble")
	b := filepath.Join(designs, "B.ble")
	writeDesignFile(t, a, candidateDesign(candidateCardJSON("card-a", "First", 0)))
	writeDesignFile(t, b, candidateDesign())

	h := newTestHost(nil)
	projectWithOpener(t, h, root)
	if found := componentCandidates(checkDesignResult(t, h, a)); len(found) != 0 {
		t.Fatalf("initial candidates = %+v", found)
	}
	writeDesignFile(t, b, candidateDesign(candidateCardJSON("card-b", "Second", 200), `{"id":"extra","type":"text","content":"size change"}`))
	if found := componentCandidates(checkDesignResult(t, h, a)); len(found) != 1 {
		t.Fatalf("changed closed file was not rescanned: %+v", found)
	}
	writeDesignFile(t, b, candidateDesign())
	if found := componentCandidates(checkDesignResult(t, h, a)); len(found) != 0 {
		t.Fatalf("stale closed-file index survived: %+v", found)
	}
}

func TestComponentCandidateCacheDoesNotReuseIndexAcrossReopenedDocuments(t *testing.T) {
	root := t.TempDir()
	designs := filepath.Join(root, ".blueline")
	a := filepath.Join(designs, "A.ble")
	b := filepath.Join(designs, "B.ble")
	writeDesignFile(t, a, candidateDesign())
	writeDesignFile(t, b, candidateDesign(candidateCardJSON("card-b", "Second", 200)))

	h := newTestHost(nil)
	projectWithOpener(t, h, root)
	if found := componentCandidates(checkDesignResult(t, h, a)); len(found) != 0 {
		t.Fatalf("initial candidates = %+v", found)
	}

	// Close A without keeping its empty in-memory document, then put a card in
	// its file. Reopening parses a fresh document whose revision counter starts
	// over; the scan must not confuse it with the document it replaced.
	old := h.Session(a)
	if old == nil {
		t.Fatal("check_design did not open the checked design")
	}
	h.UnregisterSession(a, old)
	writeDesignFile(t, a, candidateDesign(candidateCardJSON("card-a", "First", 0)))

	found := componentCandidates(checkDesignResult(t, h, a))
	if len(found) != 1 || found[0].Candidate.Count != 2 {
		t.Fatalf("reopened document used a stale index: %+v", found)
	}
}

func TestStandaloneDesignDoesNotScanNeighboringFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Standalone.ble")
	doc, err := ble.Parse(strings.NewReader(candidateDesign(candidateCardJSON("card-a", "First", 0))), dir)
	if err != nil {
		t.Fatal(err)
	}
	h := newTestHost(map[string]*session.Session{path: session.New(doc)})
	writeDesignFile(t, filepath.Join(dir, "Neighbor.ble"), candidateDesign(candidateCardJSON("card-b", "Second", 200)))
	if found := componentCandidates(checkDesignResult(t, h, path)); len(found) != 0 {
		t.Fatalf("standalone design scanned neighbors: %+v", found)
	}
}

// BenchmarkComponentCandidateScan reads a scratch corpus when
// BLUELINE_COMPONENT_CORPUS names its project root. CI never sets it; the
// shadcn import benchmark uses it locally.
func BenchmarkComponentCandidateScan(b *testing.B) {
	root := os.Getenv("BLUELINE_COMPONENT_CORPUS")
	if root == "" {
		b.Skip("set BLUELINE_COMPONENT_CORPUS to a scratch project root")
	}
	paths, err := ordinaryProjectDesigns(root)
	if err != nil || len(paths) == 0 {
		b.Skipf("no corpus designs in %s: %v", root, err)
	}
	var bytesTotal int64
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil { //nolint:gosec // G703: a benchmark corpus
			bytesTotal += info.Size()
		}
	}
	first := paths[0]
	b.Run("cold", func(b *testing.B) {
		h := newTestHost(nil)
		call := &toolCall{Host: h}
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			h.componentScans = componentScanCache{}
			_ = call.componentCandidateFindings(first)
		}
		b.StopTimer()
		b.ReportMetric(float64(len(paths)), "files")
		b.ReportMetric(float64(bytesTotal)/(1<<20), "file-MB")
	})
	b.Run("warm", func(b *testing.B) {
		h := newTestHost(nil)
		call := &toolCall{Host: h}
		_ = call.componentCandidateFindings(first)
		b.ReportAllocs()
		b.ResetTimer()
		for b.Loop() {
			_ = call.componentCandidateFindings(first)
		}
		b.StopTimer()
		b.ReportMetric(float64(len(paths)), "files")
		b.ReportMetric(float64(bytesTotal)/(1<<20), "file-MB")
	})
}
