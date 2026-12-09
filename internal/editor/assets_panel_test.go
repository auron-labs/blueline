package editor

import (
	"blueline/internal/ble"
	"slices"
	"testing"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func assetsTester(t *testing.T, a *editorApp) *ui.Tester {
	t.Helper()
	return newTester(func() {
		applyAppearance()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.assets() })
	}, 360, 734)
}

func TestAssetsComponentVariantsSearchAndPlacement(t *testing.T) {
	d := ble.NewDocument()
	for id, name := range map[string]string{"btn": "Button", "primary": "Button / Primary", "logo": "Logo / Claude"} {
		d.AddChild(nil, ble.NewNode(id, "frame", map[string]any{"name": name, "reusable": true, "width": 40., "height": 20.}))
	}
	a := &editorApp{cv: newCanvas(d)}
	tt := assetsTester(t, a)
	// Only a component with a base nests; "Logo / Claude" has none.
	if !tt.HasText("Primary") || !tt.HasText("Logo / Claude") {
		t.Fatalf("variants not nested: %v", tt.Texts())
	}
	if err := tt.Click("Hide variants of Button"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Primary") || !tt.HasText("1 variant") {
		t.Fatalf("variants not folded: %v", tt.Texts())
	}
	a.assetsTab.componentQuery = "primary"
	settle(tt)
	if !tt.HasText("1 of 3 components match") || tt.HasText("Logo / Claude") {
		t.Fatalf("search: %v", tt.Texts())
	}
	before := len(d.Children)
	if err := tt.Click("Button / Primary"); err != nil {
		t.Fatal(err)
	}
	if len(d.Children) != before+1 || d.Children[before].RefID() != "primary" {
		t.Fatal("click did not place the variant")
	}
}

func TestAssetsTokenFilingAndAddVariable(t *testing.T) {
	system := ble.NewDesignSystem("Kit")
	system.Variables = map[string]*ble.Variable{
		"color.text.primary": {Type: "color", Value: "#111111"},
		"type.body.color":    {Type: "color", Value: "$color.text.primary"},
		"type.body.size":     {Type: "number", Value: 13.},
		"space.md":           {Type: "number", Value: 16.},
	}
	system.DesignSystem().TextStyles = map[string]ble.TextStyleMetadata{
		"body": {Properties: map[string]string{"fill": "$color.text.primary", "fontSize": "$type.body.size"}},
	}
	got := catalogueTokensOf(system)
	if !slices.Equal(got.colours, []string{"color.text.primary"}) || !slices.Equal(got.sizes, []string{"space.md"}) ||
		!slices.Equal(got.styles, []string{"body"}) || !slices.Equal(got.others, []string{"type.body.color"}) {
		t.Fatalf("filed as %+v", got)
	}

	d := ble.NewDocument()
	a := &editorApp{cv: newCanvas(d)}
	a.assetsTab.tokens = true
	tt := assetsTester(t, a)
	for _, label := range []string{"Add variable", "Number"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if v := d.Variables["number"]; v == nil || v.Type != "number" {
		t.Fatalf("variables: %v", d.Variables)
	}
}
