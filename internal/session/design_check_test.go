package session

import (
	"blueline/internal/ble"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
