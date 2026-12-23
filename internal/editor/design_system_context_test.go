package editor

import (
	"blueline/internal/ble"
	"bytes"
	"testing"
)

func TestDesignSystemContextBindingsAndIsolation(t *testing.T) {
	d := parseFixture(t, "romlin.ble")
	d.ThemeOverride = ble.Theme{"mode": "Console"}
	before, _ := d.Bytes()
	context := d.DesignSystemContext()
	if context.Alias != "romlin" || context.Title != "Romlin" || context.ActiveTheme["mode"] != "Console" || context.Themes["mode"][0] != "Cabinet" {
		t.Fatalf("system identity/modes: %+v", context)
	}
	if token := context.Tokens["$romlin:color.action.primary"]; token.Type != "color" || token.Value != "$romlin:palette.accent" || token.Description == "" {
		t.Fatalf("qualified alias/notes: %+v", token)
	}
	if context.TextStyles["body"].Properties["fontSize"] != "$romlin:type.body.size" || context.Components["romlin:game-card"].Name != "Game card" || context.Components["romlin:button-primary"].Description == "" {
		t.Fatalf("styles/components: %+v", context)
	}
	context.Themes["mode"][0] = "Changed"
	context.TextStyles["body"].Properties["fontSize"] = "20"
	context.Tokens["$romlin:color.surface.page"].Value.([]any)[0].(map[string]any)["value"] = "#000000"
	if after, _ := d.Bytes(); !bytes.Equal(after, before) || d.Library("romlin").Themes["mode"][0] != "Cabinet" || d.Library("romlin").DesignSystem().TextStyles["body"].Properties["fontSize"] != "$type.body.size" {
		t.Fatal("context shared authoritative data")
	}
	local := parseFixture(t, "romlin.lib.ble").DesignSystemContext()
	if local.Alias != "" || local.Tokens["$color.action.primary"].Value != "$palette.accent" || local.Components["game-card"].Name == "" {
		t.Fatal("library context must use local references")
	}
	if ble.NewDocument().DesignSystemContext() != nil {
		t.Fatal("ordinary document acquired a system")
	}
	detached := ble.NewDocument()
	detached.Blueline = &ble.BluelineMetadata{SchemaVersion: 1, DesignSystemAlias: "romlin"}
	if missing := detached.DesignSystemContext(); missing.Alias != "romlin" || missing.Unavailable == "" {
		t.Fatal("missing attached system was hidden")
	}
}
