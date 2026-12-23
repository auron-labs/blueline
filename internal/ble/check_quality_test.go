package ble

import (
	"strings"
	"testing"
)

func TestCheckQualityContrast(t *testing.T) {
	d := &Document{}
	canvasText := addNode(d, nil, "text", map[string]any{"content": "a", "fill": "#f4f0fa"}) // light text on the white canvas
	card := addNode(d, nil, "frame", map[string]any{"fill": "#1f1c24"})
	onDark := addNode(d, card, "text", map[string]any{"content": "b", "fill": "#f4f0fa"})
	muted := addNode(d, card, "text", map[string]any{"content": "c", "fill": "#4a4654"})
	large := addNode(d, nil, "text", map[string]any{"content": "d", "fontSize": 32., "fill": "#8a8a8a"}) // 3.4:1, fine when large
	small := addNode(d, nil, "text", map[string]any{"content": "e", "fontSize": 14., "fill": "#8a8a8a"})
	gradient := addNode(d, nil, "frame", map[string]any{"fill": map[string]any{"type": "gradient"}})
	onGradient := addNode(d, gradient, "text", map[string]any{"content": "f", "fill": "#ffffff"})

	got := checkQuality(d)
	for id, want := range map[string]bool{
		canvasText.ID: true, onDark.ID: false, muted.ID: true, large.ID: false, small.ID: true, onGradient.ID: false,
	} {
		if has := len(findingsFor(got, id)) > 0; has != want {
			t.Errorf("%s: low-contrast finding = %v, want %v (%+v)", id, has, want, got)
		}
	}
}

func TestCheckQualityResolvesTokensInTheNodeMode(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	frame := addNode(d, nil, "frame", map[string]any{"fill": "$romlin:color.ink"})
	text := addNode(d, frame, "text", map[string]any{"content": "x", "fill": "$romlin:color.ink"})
	if got := findingsFor(checkQuality(d), text.ID); len(got) != 1 || got[0].Kind != FindingLowContrast {
		t.Fatalf("same token on itself should be unreadable, got %+v", got)
	}
}

func TestCheckQualityGeneratedIDsOnlyInComponents(t *testing.T) {
	d := &Document{}
	layer := addNode(d, nil, "frame", map[string]any{}) // ordinary layer: not reported
	comp := addNode(d, nil, "frame", map[string]any{"reusable": true, "name": "Button"})
	label := addNode(d, comp, "text", map[string]any{"name": "Label", "content": "x", "fill": "#000000"})
	comp.ID = "button"
	got := checkQuality(d)
	if len(findingsFor(got, layer.ID)) != 0 || len(findingsFor(got, comp.ID)) != 0 {
		t.Fatalf("unexpected findings %+v", got)
	}
	f := findingsFor(got, label.ID)
	if len(f) != 1 || f[0].Kind != FindingGeneratedID || !strings.Contains(f[0].Problem, `"button-label"`) {
		t.Fatalf("got %+v", f)
	}
}

// checkQuality is what LayerQuality reports in every top-level layer.
func checkQuality(d *Document) []Finding {
	findings := make([]Finding, 0, len(d.Children))
	for _, root := range d.Children {
		findings = append(findings, d.LayerQuality(root)...)
	}
	return findings
}
