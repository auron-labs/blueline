package session

import (
	"blueline/internal/ble"
	"blueline/internal/testsupport/benchdoc"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A layer that only moved keeps the findings it had; the session's findings
// must still be what checking the design afresh finds, overlap included.
func TestFindingsAfterMovesMatchAFreshCheck(t *testing.T) {
	paths, err := benchdoc.MultiScreen(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(paths.Design)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(string(data)), filepath.Dir(paths.Design))
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	if len(s.CheckFindings()) == 0 {
		t.Fatal("the fixture has no findings to keep")
	}
	s1 := doc.Find("s1")
	x1, _ := s1.Num("x")
	y1, _ := s1.Num("y")
	for i, at := range [][2]float64{{10, 20}, {x1 + 15, y1 + 30}, {-400.5, 7.25}, {x1, y1}} {
		screen := doc.Find("s0")
		if err := s.WS.EditSimple("Move", func(*ble.Document) { screen.Set("x", at[0]); screen.Set("y", at[1]) }); err != nil {
			t.Fatal(err)
		}
		if !s.WS.MovedOnly(screen) {
			t.Fatalf("move %d was not seen as a move", i)
		}
		got, want := s.CheckFindings(), New(doc).CheckFindings()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("after move %d the session has %d findings, a fresh check %d", i, len(got), len(want))
		}
		if i == 1 && !hasKind(got, ble.FindingOverlap) {
			t.Fatal("moving a screen onto another did not report the overlap")
		}
	}
}

// Moving a layer whose position is a token to a literal is not just a move:
// the token's finding goes.
func TestMovingOffAMissingTokenDropsItsFinding(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"a","type":"frame","x":"$nowhere","y":0,"width":10,"height":10}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	if !hasKind(s.CheckFindings(), ble.FindingMissingToken) {
		t.Fatal("no finding for the missing token")
	}
	if err := s.WS.EditSimple("Move", func(d *ble.Document) { d.Find("a").Set("x", 40.) }); err != nil {
		t.Fatal(err)
	}
	if hasKind(s.CheckFindings(), ble.FindingMissingToken) {
		t.Fatal("the missing token's finding outlived the token")
	}
}

// A link breaks when the frame it leads to goes, though its own screen did not
// change, and is reported on the component and not on each instance.
func TestLinksToMissingFramesAreFound(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"home","type":"frame","x":0,"y":0,"width":100,"height":100,"children":[
			{"id":"one","type":"ref","ref":"button"},
			{"id":"back","type":"rectangle","width":10,"height":10,"blueline":{"link":{"back":true}}}]},
		{"id":"next","type":"frame","x":200,"y":0,"width":100,"height":100},
		{"id":"button","type":"frame","reusable":true,"x":400,"y":0,"width":50,"height":20,"blueline":{"link":{"to":"next"}}}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	if hasKind(s.CheckFindings(), ble.FindingBrokenLink) {
		t.Fatal("a link to a frame was reported")
	}
	if err := s.WS.Delete(doc.Find("next")); err != nil {
		t.Fatal(err)
	}
	var on []string
	for _, f := range s.CheckFindings() {
		if f.Kind == ble.FindingBrokenLink {
			on = append(on, f.NodeID)
		}
	}
	if !reflect.DeepEqual(on, []string{"button"}) {
		t.Fatalf("broken links on %v, want the component alone", on)
	}
}

func hasKind(findings []ble.BindingFinding, kind string) bool {
	for _, f := range findings {
		if f.Kind == kind {
			return true
		}
	}
	return false
}

func TestCheckFindingsSkipsTopLevelRefsThatDoNotExpand(t *testing.T) {
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("dangling", "ref", map[string]any{"ref": "missing:component", "x": 0., "y": 0.}))
	frame := ble.NewNode("frame", "frame", map[string]any{"x": 0., "y": 0., "width": 40., "height": 40.})
	frame.AppendChild(ble.NewNode("icon", "icon", map[string]any{"x": 0., "y": 0., "width": 24., "height": 24., "library": "lucide", "icon": "not-an-icon"}))
	doc.AddChild(nil, frame)

	findings := New(doc).CheckFindings()
	unknown := 0
	for _, finding := range findings {
		if finding.Kind == ble.FindingUnknownIcon {
			unknown++
		}
	}
	if unknown != 1 {
		t.Fatalf("%d unknown-icon findings, want 1: %+v", unknown, findings)
	}
}

func unknownIcons(findings []ble.BindingFinding) []ble.BindingFinding {
	var out []ble.BindingFinding
	for _, finding := range findings {
		if finding.Kind == ble.FindingUnknownIcon {
			out = append(out, finding)
		}
	}
	return out
}

func TestCheckFindingsReportsComponentIconOnlyAtItsDefinition(t *testing.T) {
	doc := ble.NewDocument()
	comp := ble.NewNode("badge", "frame", map[string]any{"reusable": true, "x": 0., "y": 0., "width": 40., "height": 40.})
	comp.AppendChild(ble.NewNode("inner", "icon", map[string]any{"x": 0., "y": 0., "width": 24., "height": 24., "library": "lucide", "icon": "not-an-icon"}))
	doc.AddChild(nil, comp)
	doc.AddChild(nil, ble.NewNode("one", "ref", map[string]any{"ref": "badge", "x": 50., "y": 0.}))
	doc.AddChild(nil, ble.NewNode("two", "ref", map[string]any{"ref": "badge", "x": 100., "y": 0.}))

	findings := unknownIcons(New(doc).CheckFindings())
	if len(findings) != 1 || findings[0].NodeID != "inner" {
		t.Fatalf("unknown-icon findings = %+v, want only the component definition", findings)
	}
}

func TestCheckFindingsDeduplicatesInheritedExternalComponentIcons(t *testing.T) {
	dir := t.TempDir()
	library := `{"version":"1","children":[{"id":"badge","type":"frame","reusable":true,"width":40,"height":40,"children":[{"id":"inner","type":"icon","width":24,"height":24,"library":"lucide","icon":"not-an-icon"}]}]}`
	design := `{"version":"1","imports":{"ui":"library.lib.ble"},"children":[{"id":"one","type":"ref","ref":"ui:badge","x":0,"y":0},{"id":"two","type":"ref","ref":"ui:badge","x":50,"y":0}]}`
	if err := os.WriteFile(filepath.Join(dir, "library.lib.ble"), []byte(library), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(design), dir)
	if err != nil {
		t.Fatal(err)
	}
	findings := unknownIcons(New(doc).CheckFindings())
	if len(findings) != 1 || !strings.Contains(findings[0].NodeID, "one") {
		t.Fatalf("inherited external icon findings = %+v, want one deduplicated instance finding", findings)
	}
}

func TestCheckFindingsReportsOverriddenExternalComponentIcon(t *testing.T) {
	dir := t.TempDir()
	library := `{"version":"1","children":[{"id":"badge","type":"frame","reusable":true,"width":40,"height":40,"children":[{"id":"inner","type":"icon","width":24,"height":24,"library":"lucide","icon":"home"}]}]}`
	design := `{"version":"1","imports":{"ui":"library.lib.ble"},"children":[{"id":"instance","type":"ref","ref":"ui:badge","x":0,"y":0,"descendants":{"inner":{"icon":"not-an-icon"}}}]}`
	if err := os.WriteFile(filepath.Join(dir, "library.lib.ble"), []byte(library), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(design), dir)
	if err != nil {
		t.Fatal(err)
	}
	findings := unknownIcons(New(doc).CheckFindings())
	if len(findings) != 1 || !strings.Contains(findings[0].NodeID, "instance") {
		t.Fatalf("overridden external icon findings = %+v, want one instance-path finding", findings)
	}
}
