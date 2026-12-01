package session

import (
	"blueline/internal/ble"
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
