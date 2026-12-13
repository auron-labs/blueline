package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"encoding/json"
	"fmt"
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
	doc.AddChild(nil, ble.NewNode("plain", "rectangle", map[string]any{"fill": "#F4F0FAFF"}))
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
	if s.Doc.Find("plain").Value("fill") != "$romlin:color.ink" {
		t.Errorf("fill = %v", s.Doc.Find("plain").Value("fill"))
	}
}

// scopedCheckSession has 55 literal fills in frame "a", one in frame "b", an
// overlap between the two and a section holding "b".
func scopedCheckSession(t *testing.T) *session.Session {
	t.Helper()
	doc := parseFixture(t, "romlin.ble")
	frame := func(id string, x float64) *ble.Node {
		n := ble.NewNode(id, "frame", map[string]any{"x": x, "y": 5000., "width": 100., "height": 100.})
		doc.AddChild(nil, n)
		return n
	}
	a, b := frame("a", 5000), frame("b", 5050)
	for i := range 55 {
		doc.AddChild(a, ble.NewNode(fmt.Sprintf("a-%d", i), "rectangle", map[string]any{"fill": "#F4F0FAFF"}))
	}
	doc.AddChild(b, ble.NewNode("b-0", "rectangle", map[string]any{"fill": "#F4F0FAFF"}))
	sec := ble.NewNode("sec", ble.SectionType, map[string]any{"name": "Group"})
	doc.AddChild(nil, sec)
	doc.SetLayerSection("b", sec)
	return session.New(doc)
}

func checkScoped(t *testing.T, s *session.Session, args string) map[string]any {
	t.Helper()
	h := newTestHost(map[string]*session.Session{"/p/a.ble": s})
	got, err := h.Call("check_design", json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	return got.(map[string]any)
}

func TestCheckDesignCapsFindingsDefectsFirst(t *testing.T) {
	result := checkScoped(t, scopedCheckSession(t), `{"filePath":"/p/a.ble"}`)
	findings := result["findings"].([]ble.BindingFinding)
	counts := result["counts"].(map[string]int)
	if len(findings) != 50 || findings[0].Kind != ble.FindingOverlap || result["omitted"] != 7 || counts[ble.FindingLiteral] != 56 {
		t.Errorf("findings = %d, first = %+v, omitted = %v, counts = %v", len(findings), findings[0], result["omitted"], counts)
	}
}

func TestCheckDesignNodeIDsScopeToSubtreesAndSections(t *testing.T) {
	s := scopedCheckSession(t)
	for _, id := range []string{"b", "b-0", "sec"} {
		result := checkScoped(t, s, `{"filePath":"/p/a.ble","nodeIds":["`+id+`"]}`)
		counts := result["counts"].(map[string]int)
		wantLiteral, wantOverlap := 1, 1
		if id == "b-0" {
			wantOverlap = 0
		}
		if counts[ble.FindingLiteral] != wantLiteral || counts[ble.FindingOverlap] != wantOverlap || result["omitted"] != nil {
			t.Errorf("nodeIds %q: counts = %v, omitted = %v", id, counts, result["omitted"])
		}
	}
}

func TestCheckDesignUnknownNodeID(t *testing.T) {
	h := newTestHost(map[string]*session.Session{"/p/a.ble": scopedCheckSession(t)})
	if _, err := h.Call("check_design", json.RawMessage(`{"filePath":"/p/a.ble","nodeIds":["nope"]}`)); err == nil {
		t.Error("unknown node id did not fail")
	}
}
