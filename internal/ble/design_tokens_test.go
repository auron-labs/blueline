package ble_test

import (
	"blueline/internal/ble"
	"maps"
	"testing"
)

// The token import dialog keeps the modes last chosen, which may no longer
// exist, and a system may have an axis with no modes yet. Within repairs the
// destination so the import lands in the first mode instead of failing.
func TestTokenImportIntoAStaleThemeLandsInTheFirstMode(t *testing.T) {
	d := ble.NewDesignSystem("Brand")
	d.Themes = map[string][]string{"mode": {"Light", "Dark"}, "density": {}}
	theme := ble.Theme{"mode": "Sepia", "density": ""}.Within(d.Themes)
	if want := (ble.Theme{"mode": "Light"}); !maps.Equal(theme, want) {
		t.Fatalf("Within = %v, want %v", theme, want)
	}
	source, err := ble.ParseDesignTokens([]byte(`{"accent":{"$type":"color","$value":{"colorSpace":"srgb","components":[1,0,0]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ble.NewWorkspace(d).ImportDesignTokens(source, theme, d.DefaultTheme()); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Eval("$accent", ble.Theme{"mode": "Light"}); got != "#FF0000" {
		t.Fatalf("accent in Light = %v, want #FF0000", got)
	}
	if modes := d.Themes["mode"]; len(modes) != 2 {
		t.Fatalf("modes = %v, want the import to add none", modes)
	}
}
