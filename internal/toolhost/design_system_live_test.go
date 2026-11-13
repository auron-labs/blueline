package toolhost

import (
	"testing"
)

func TestOpenDesignsFollowUnsavedSystemEditsAndUndo(t *testing.T) {
	f := newConsumerFixture(t)
	home := f.h.sessions[f.home]
	brand := func() any {
		v, err := home.Doc.Eval("$Romlin:color.brand", nil)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	diskBefore := f.diskBytes(f.path)

	f.mustUpdate(op("setToken", map[string]any{"name": "color.brand", "value": "#FF0000"}))
	if brand() != "#FF0000" {
		t.Fatalf("open design resolves %v, want the unsaved #FF0000", brand())
	}
	if f.diskBytes(f.path) != diskBefore {
		t.Fatal("the system file changed before save")
	}

	if !f.s.WS.Undo() {
		t.Fatal("undo failed")
	}
	if brand() != "#1F6FEB" {
		t.Fatalf("after undo the design resolves %v, want #1F6FEB", brand())
	}

	// A design opened while the system has unsaved edits sees them too.
	f.mustUpdate(op("setToken", map[string]any{"name": "color.brand", "value": "#00FF00"}))
	if _, err := f.h.env.OpenDesign(f.settings); err != nil {
		t.Fatal(err)
	}
	settings := f.h.sessions[f.settings]
	if v, err := settings.Doc.Eval("$ui:color.brand", nil); err != nil || v != "#00FF00" {
		t.Fatalf("design opened later resolves %v (%v), want #00FF00", v, err)
	}

	// Closing the system returns resolution to the saved file.
	f.h.UnregisterSession(f.path, f.s)
	if err := home.ReloadLibraries(); err != nil {
		t.Fatal(err)
	}
	if brand() != "#1F6FEB" {
		t.Fatalf("after closing the system the design resolves %v, want the saved #1F6FEB", brand())
	}
}

func TestScaleTokensMultipliesAndRoundsEveryMode(t *testing.T) {
	f := newUpdateFixture(t)
	f.mustUpdate(
		op("addToken", map[string]any{"name": "space.sm", "type": "number", "value": 4}),
		op("addToken", map[string]any{"name": "space.md", "type": "number", "value": 16, "values": map[string]any{"Console": 12}}),
		op("addToken", map[string]any{"name": "space.gap", "type": "number", "value": "$space.sm"}),
		op("addToken", map[string]any{"name": "radius.md", "type": "number", "value": 6}),
		op("addToken", map[string]any{"name": "color.ink", "type": "color", "value": "#111111"}),
	)
	f.mustUpdate(op("scaleTokens", map[string]any{"prefix": "space", "factor": 1.5, "round": 4}))
	for _, c := range []struct {
		name, mode string
		want       float64
	}{
		{"space.sm", "Cabinet", 8}, {"space.md", "Cabinet", 24}, {"space.md", "Console", 20}, {"space.gap", "Cabinet", 8}, {"radius.md", "Cabinet", 6},
	} {
		if got := f.value(c.name, c.mode); got != c.want {
			t.Errorf("$%s in %s = %v, want %v", c.name, c.mode, got, c.want)
		}
	}

	f.mustUpdate(op("scaleTokens", map[string]any{"prefix": "radius", "factor": 1.25}))
	if got := f.value("radius.md", "Cabinet"); got != 8. {
		t.Errorf("default step: radius.md = %v, want 8", got)
	}
}

func TestScaleTokensRejectsBadSelectionsWithoutChange(t *testing.T) {
	f := newUpdateFixture(t)
	f.mustUpdate(
		op("addToken", map[string]any{"name": "space.md", "type": "number", "value": 16}),
		op("addToken", map[string]any{"name": "space.label", "type": "string", "value": "wide"}),
	)
	before := f.bytes()
	for name, scale := range map[string]map[string]any{
		"non-numeric token": {"prefix": "space", "factor": 2},
		"no match":          {"prefix": "nothing", "factor": 2},
		"no selector":       {"factor": 2},
		"zero factor":       {"prefix": "space.md", "factor": 0},
	} {
		if out, errText := f.update(op("scaleTokens", scale)); errText == "" {
			t.Errorf("%s: accepted: %v", name, out)
		}
	}
	if f.bytes() != before {
		t.Error("a rejected scaleTokens changed the system")
	}
}
