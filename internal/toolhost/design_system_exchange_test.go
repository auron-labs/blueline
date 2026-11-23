package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/projects"
	"blueline/internal/session"
	"encoding/json"
	"maps"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func docBytes(t *testing.T, s *session.Session) string {
	t.Helper()
	data, err := s.Doc.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAttachDesignSystemBindsAPlainDesignAsOneUndoStep(t *testing.T) {
	f := newUpdateFixture(t)
	f.mustUpdate(op("addToken", map[string]any{"name": "color.brand", "type": "color", "values": map[string]any{"Cabinet": "#FFFFFF", "Console": "#0B1220"}}))
	if _, errText := f.call("save", map[string]any{"filePath": f.path}); errText != "" {
		t.Fatal(errText)
	}
	plain, errText := f.call("create_design", map[string]any{"name": "Home"})
	if errText != "" {
		t.Fatal(errText)
	}
	home := plain["filePath"].(string)
	s := f.h.sessions[home]
	before := docBytes(t, s)

	out, errText := f.call("attach_design_system", map[string]any{"filePath": home, "system": "romlin"})
	if errText != "" {
		t.Fatal(errText)
	}
	if out["alias"] != "Romlin" || s.WS.UndoDepth() != 1 {
		t.Fatalf("attach result %v, undo depth %d", out, s.WS.UndoDepth())
	}
	if _, errText := f.call("execute", map[string]any{"filePath": home, "input": "doc.create('rectangle',{id:'card',width:8,height:8,fill:'$Romlin:color.brand'})"}); errText != "" {
		t.Fatal(errText)
	}
	if v, err := s.Doc.Eval("$Romlin:color.brand", ble.Theme{"mode": "Console"}); err != nil || v != "#0B1220" {
		t.Fatalf("binding after attach: %v, %v", v, err)
	}

	// Attaching the same system again changes nothing.
	depth := s.WS.UndoDepth()
	if again, errText := f.call("attach_design_system", map[string]any{"filePath": home, "system": f.path}); errText != "" || again["unchanged"] != true || s.WS.UndoDepth() != depth {
		t.Fatalf("second attach: %v %q, undo depth %d", again, errText, s.WS.UndoDepth())
	}

	s.WS.Undo()
	s.WS.Undo()
	if docBytes(t, s) != before {
		t.Fatalf("undo did not restore the unattached design:\n%s", docBytes(t, s))
	}
}

func TestAttachDesignSystemSwitchesSystemsAndOpensAClosedDesign(t *testing.T) {
	f := newUpdateFixture(t)
	if _, errText := f.call("create_design_system", map[string]any{"title": "Brand"}); errText != "" {
		t.Fatal(errText)
	}
	design, _ := f.call("create_design", map[string]any{"name": "Home", "designSystem": "Romlin"})
	home := design["filePath"].(string)
	delete(f.h.sessions, home)

	out, errText := f.call("attach_design_system", map[string]any{"filePath": home, "system": "Brand"})
	if errText != "" {
		t.Fatal(errText)
	}
	s := f.h.sessions[home]
	if s == nil || out["replaced"] != "Romlin" || out["alias"] != "Brand" || s.Doc.Blueline.DesignSystemAlias != "Brand" || len(s.Doc.Imports) != 2 || s.WS.UndoDepth() != 1 {
		t.Fatalf("switch: %v; imports %v; undo %d", out, s.Doc.Imports, s.WS.UndoDepth())
	}
}

func TestAttachDesignSystemMovesMatchingBindings(t *testing.T) {
	f := newUpdateFixture(t)
	f.mustUpdate(
		op("addToken", map[string]any{"name": "color.brand", "type": "color", "value": "#111111"}),
		op("addToken", map[string]any{"name": "color.legacy", "type": "color", "value": "#222222"}),
	)
	brand, errText := f.call("create_design_system", map[string]any{"title": "Brand"})
	if errText != "" {
		t.Fatal(errText)
	}
	brandPath := brand["filePath"].(string)
	if _, errText := f.call("update_design_system", map[string]any{"filePath": brandPath, "operations": []any{op("addToken", map[string]any{"name": "color.brand", "type": "color", "value": "#333333"})}}); errText != "" {
		t.Fatal(errText)
	}
	if _, errText := f.call("execute", map[string]any{"filePath": brandPath, "input": "doc.create('frame',{id:'button',reusable:true,width:8,height:8})"}); errText != "" {
		t.Fatal(errText)
	}
	for _, path := range []string{f.path, brandPath} {
		if _, errText := f.call("save", map[string]any{"filePath": path}); errText != "" {
			t.Fatal(errText)
		}
	}
	design, _ := f.call("create_design", map[string]any{"name": "Home", "designSystem": "Romlin"})
	home := design["filePath"].(string)
	if _, errText := f.call("execute", map[string]any{"filePath": home, "input": `
		doc.create('rectangle',{id:'a',width:8,height:8,fill:'$Romlin:color.brand',stroke:'$Romlin:color.legacy'});
		doc.create('ref',{id:'b',ref:'Romlin:button',x:20})`}); errText != "" {
		t.Fatal(errText)
	}

	out, errText := f.call("attach_design_system", map[string]any{"filePath": home, "system": "Brand"})
	if errText != "" {
		t.Fatal(errText)
	}
	s := f.h.sessions[home]
	a, b := s.Doc.FindLocal("a"), s.Doc.FindLocal("b")
	if a.Value("fill") != "$Brand:color.brand" || a.Value("stroke") != "$Romlin:color.legacy" || b.Value("ref") != "Brand:button" {
		t.Errorf("after switch: a %v, b %v", maps.Collect(a.Props()), maps.Collect(b.Props()))
	}
	if left, _ := out["unmatched"].([]any); len(left) != 1 || left[0] != "$Romlin:color.legacy" {
		t.Errorf("unmatched = %v", out["unmatched"])
	}
}

func TestAttachDesignSystemRejections(t *testing.T) {
	f := newUpdateFixture(t)
	design, _ := f.call("create_design", map[string]any{"name": "Home"})
	home := design["filePath"].(string)
	s := f.h.sessions[home]
	before := docBytes(t, s)
	outside := filepath.Join(t.TempDir(), "Other.ble")

	for name, args := range map[string]map[string]any{
		"unknown system":         {"filePath": home, "system": "Ghost"},
		"empty system":           {"filePath": home, "system": " "},
		"a design as system":     {"filePath": home, "system": "Home"},
		"target is a system":     {"filePath": f.path, "system": "Romlin"},
		"target outside":         {"filePath": outside, "system": "Romlin"},
		"target is not a file":   {"filePath": "", "system": "Romlin"},
		"missing design":         {"filePath": filepath.Join(filepath.Dir(home), "Ghost.ble"), "system": "Romlin"},
		"system outside as path": {"filePath": home, "system": filepath.Join(t.TempDir(), "Romlin.lib.ble")},
	} {
		if _, errText := f.call("attach_design_system", args); errText == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	if docBytes(t, s) != before || s.WS.UndoDepth() != 0 {
		t.Fatal("a rejected attach changed the design")
	}
}

func TestAttachDesignSystemInAnAgentTurnJoinsTheTurnsUndoStep(t *testing.T) {
	f := newUpdateFixture(t)
	versions := recordVersions(f.h)
	design, _ := f.call("create_design", map[string]any{"name": "Home"})
	home := design["filePath"].(string)
	s := f.h.sessions[home]
	before := docBytes(t, s)
	token, err := f.h.beginTurn(&projects.Project{Name: "Example", Path: filepath.Dir(filepath.Dir(f.path))}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(AgentTurnEnv, token)
	defer f.h.EndTurn(token)

	if _, errText := f.call("attach_design_system", map[string]any{"filePath": home, "system": "Romlin"}); errText != "" {
		t.Fatal(errText)
	}
	if _, errText := f.call("execute", map[string]any{"filePath": home, "input": "doc.create('rectangle',{id:'card',width:8,height:8})"}); errText != "" {
		t.Fatal(errText)
	}
	if s.WS.UndoDepth() != 1 {
		t.Fatalf("undo depth %d, want one step", s.WS.UndoDepth())
	}
	if got := versions[home]; len(got) != 1 || got[0].reason != history.BeforeAgent || string(got[0].data) != before {
		t.Fatalf("versions %+v", got)
	}
}

func exportedTokens(t *testing.T, call func(string, map[string]any) (map[string]any, string), path string, extra map[string]any) map[string]any {
	t.Helper()
	args := map[string]any{"filePath": path}
	for k, v := range extra {
		args[k] = v
	}
	out, errText := call("export_tokens", args)
	if errText != "" {
		t.Fatal(errText)
	}
	return out
}

func TestImportTokensRoundTripsThroughExport(t *testing.T) {
	f := newUpdateFixture(t)
	var tokens map[string]any
	if err := json.Unmarshal([]byte(interchangeFixture), &tokens); err != nil {
		t.Fatal(err)
	}
	brand, errText := f.call("create_design_system", map[string]any{"title": "Brand"})
	if errText != "" {
		t.Fatal(errText)
	}
	path := brand["filePath"].(string)
	s := f.h.sessions[path]

	out, errText := f.call("import_tokens", map[string]any{"filePath": path, "tokens": tokens})
	if errText != "" {
		t.Fatal(errText)
	}
	if out["imported"] != float64(7) || out["skipped"] != float64(0) || s.WS.UndoDepth() != 1 {
		t.Fatalf("import summary %v, undo depth %d", out, s.WS.UndoDepth())
	}
	first := exportedTokens(t, f.call, path, nil)

	// The export is the editor exporter's output for the open system.
	want, _, err := ble.ExportDesignTokens(s.Doc, s.Doc.DefaultTheme())
	if err != nil {
		t.Fatal(err)
	}
	var wantTokens map[string]any
	if err := json.Unmarshal(want, &wantTokens); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first["tokens"], wantTokens) {
		t.Fatalf("export differs from the editor exporter:\n%v\n%v", first["tokens"], wantTokens)
	}

	// Importing the export into another system and exporting again is stable.
	other, _ := f.call("create_design_system", map[string]any{"title": "Copy"})
	otherPath := other["filePath"].(string)
	if _, errText := f.call("import_tokens", map[string]any{"filePath": otherPath, "tokens": first["tokens"]}); errText != "" {
		t.Fatal(errText)
	}
	if second := exportedTokens(t, f.call, otherPath, nil); !reflect.DeepEqual(second["tokens"], first["tokens"]) {
		t.Fatalf("round trip changed the tokens:\n%v\n%v", second["tokens"], first["tokens"])
	}

	s.WS.Undo()
	if len(s.Doc.Variables) != 0 {
		t.Fatalf("one undo should remove the import, %d variables left", len(s.Doc.Variables))
	}
}

func TestImportTokensIntoANamedMode(t *testing.T) {
	f := newUpdateFixture(t)
	f.mustUpdate(op("addToken", map[string]any{"name": "color.accent", "type": "color", "value": "#111111"}))
	tokens := map[string]any{"color": map[string]any{"accent": map[string]any{"$type": "color", "$value": "#222222"}}}
	depth := f.s.WS.UndoDepth()

	if _, errText := f.call("import_tokens", map[string]any{"filePath": f.path, "tokens": tokens, "mode": "Console"}); errText != "" {
		t.Fatal(errText)
	}
	if f.value("color.accent", "Console") != "#222222" || f.value("color.accent", "Cabinet") != "#111111" || f.s.WS.UndoDepth() != depth+1 {
		t.Fatal("mode import changed the wrong mode or step count")
	}
	console := exportedTokens(t, f.call, f.path, map[string]any{"mode": "Console"})
	cabinet := exportedTokens(t, f.call, f.path, nil)
	if reflect.DeepEqual(console["tokens"], cabinet["tokens"]) {
		t.Fatalf("the Console export equals the default mode's: %v", console["tokens"])
	}
	if _, errText := f.call("export_tokens", map[string]any{"filePath": f.path, "mode": "Ghost"}); errText == "" {
		t.Error("export of an unknown mode was accepted")
	}
}

func TestImportTokensRejectionsLeaveTheSystemUnchanged(t *testing.T) {
	f := newUpdateFixture(t)
	design, _ := f.call("create_design", map[string]any{"name": "Home", "designSystem": "Romlin"})
	before, depth := f.bytes(), f.s.WS.UndoDepth()
	bad := func(typ, value any) map[string]any {
		return map[string]any{"x": map[string]any{"$type": typ, "$value": value}}
	}
	for name, args := range map[string]map[string]any{
		"not token JSON":      {"filePath": f.path, "tokens": "{not json"},
		"array":               {"filePath": f.path, "tokens": []any{1}},
		"no tokens":           {"filePath": f.path},
		"unsupported type":    {"filePath": f.path, "tokens": bad("shadow", "none")},
		"bad color":           {"filePath": f.path, "tokens": bad("color", "nothex")},
		"resolver manifest":   {"filePath": f.path, "tokens": map[string]any{"resolutionOrder": []any{}}},
		"a design":            {"filePath": design["filePath"], "tokens": bad("number", 1)},
		"outside the project": {"filePath": filepath.Join(t.TempDir(), "X.lib.ble"), "tokens": bad("number", 1)},
	} {
		if _, errText := f.call("import_tokens", args); errText == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	if f.bytes() != before || f.s.WS.UndoDepth() != depth {
		t.Fatal("a rejected import changed the system")
	}
	if _, errText := f.call("import_tokens", map[string]any{"filePath": f.path, "tokens": bad("color", "nothex")}); !strings.Contains(errText, "nothing was changed") {
		t.Errorf("error should name the skipped token: %q", errText)
	}
}

func TestImportTokensInAnAgentTurnIsOneUndoStep(t *testing.T) {
	f := newUpdateFixture(t)
	versions := recordVersions(f.h)
	before := f.bytes()
	token, err := f.h.beginTurn(&projects.Project{Name: "Example", Path: filepath.Dir(filepath.Dir(f.path))}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(AgentTurnEnv, token)
	defer f.h.EndTurn(token)

	tokens := map[string]any{"space": map[string]any{"md": map[string]any{"$type": "number", "$value": 16}}}
	if _, errText := f.call("import_tokens", map[string]any{"filePath": f.path, "tokens": tokens}); errText != "" {
		t.Fatal(errText)
	}
	f.mustUpdate(op("setOverview", map[string]any{"text": "Compact"}))
	if f.s.WS.UndoDepth() != 1 {
		t.Fatalf("undo depth %d, want one step", f.s.WS.UndoDepth())
	}
	if got := versions[f.path]; len(got) != 1 || got[0].reason != history.BeforeAgent || string(got[0].data) != before {
		t.Fatalf("versions %+v", got)
	}
}
