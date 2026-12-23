package toolhost

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/projects"
	"blueline/internal/session"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateDesignSystemOpensItAndRefusesATakenName(t *testing.T) {
	call, root, h := projectToolsFixture(t)

	out, errText := call("create_design_system", map[string]any{"title": "Brand"})
	if errText != "" {
		t.Fatal(errText)
	}
	path := filepath.Join(root, ".blueline", "Brand.lib.ble")
	if out["filePath"] != path || out["designSystem"] != "Brand" || h.sessions[path] == nil {
		t.Fatalf("created %v; sessions %v", out, h.sessions)
	}

	listed, errText := call("list_designs", nil)
	if errText != "" {
		t.Fatal(errText)
	}
	found := false
	for _, d := range listed["designSystems"].([]any) {
		found = found || d.(map[string]any)["name"] == "Brand"
	}
	if !found {
		t.Fatalf("Brand is not listed as a design system: %v", listed["designSystems"])
	}

	// The returned name attaches the system to a new design.
	if _, errText := call("create_design", map[string]any{"name": "Home", "designSystem": out["designSystem"]}); errText != "" {
		t.Fatal(errText)
	}

	for name, title := range map[string]string{
		"taken":             "Brand",
		"taken, other case": "brand",
		"existing system":   "Romlin",
		"empty":             " ",
		"path":              "../Escape",
	} {
		if _, errText := call("create_design_system", map[string]any{"title": title}); errText == "" {
			t.Errorf("%s: accepted %q", name, title)
		} else if name == "taken" && !strings.Contains(errText, "already has a design system") {
			t.Errorf("taken name error: %s", errText)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(root, ".blueline"))
	if len(entries) != 3 { // Romlin, Brand, Home
		t.Fatalf("rejected calls left files behind: %v", entries)
	}
}

type systemDeletion struct {
	call     func(name string, args map[string]any) (map[string]any, string)
	root     string
	h        *Host
	system   string
	asked    []agent.Permission
	answer   agent.Decision
	versions map[string][]recordedVersion
	closed   []string
}

func newSystemDeletion(t *testing.T) *systemDeletion {
	t.Helper()
	call, root, h := projectToolsFixture(t)
	d := &systemDeletion{call: call, root: root, h: h, system: filepath.Join(root, ".blueline", "Romlin.lib.ble")}
	h.mu.Lock()
	d.versions = recordVersions(h)
	testEnv(h).close = func(path string) { d.closed = append(d.closed, path) }
	testEnv(h).ask = func(p agent.Permission) (agent.Decision, error) {
		d.asked = append(d.asked, p)
		return d.answer, nil
	}
	h.mu.Unlock()
	return d
}

func TestDeleteDesignSystemListsAttachedDesignsAndKeepsThemOnAllow(t *testing.T) {
	d := newSystemDeletion(t)
	created := []map[string]any{
		{"name": "Sign in", "designSystem": "Romlin"},
		{"name": "Settings", "designSystem": "Romlin"},
		{"name": "Notes"},
	}
	designs := make([]string, 0, len(created))
	for _, args := range created {
		out, errText := d.call("create_design", args)
		if errText != "" {
			t.Fatal(errText)
		}
		designs = append(designs, out["filePath"].(string))
	}
	before, err := os.ReadFile(designs[0])
	if err != nil {
		t.Fatal(err)
	}
	system, err := os.ReadFile(d.system)
	if err != nil {
		t.Fatal(err)
	}

	d.answer = agent.Deny
	if _, errText := d.call("delete_design_system", map[string]any{"filePath": d.system}); !strings.Contains(errText, "declined") {
		t.Fatalf("a declined deletion returned %q", errText)
	}
	if !exists(d.system) || len(d.versions[d.system]) != 0 || len(d.closed) != 0 {
		t.Fatalf("a declined deletion changed something: versions=%v closed=%v", d.versions, d.closed)
	}
	if len(d.asked) != 1 || d.asked[0].Title != "Delete design system" || d.asked[0].Kind != "delete" {
		t.Fatalf("asked %+v", d.asked)
	}
	detail := d.asked[0].Detail
	if !strings.Contains(detail, "Romlin.lib.ble") || !strings.Contains(detail, "Sign in") || !strings.Contains(detail, "Settings") || strings.Contains(detail, "Notes") {
		t.Fatalf("the question names the wrong designs: %q", detail)
	}

	d.answer = agent.AllowOnce
	out, errText := d.call("delete_design_system", map[string]any{"filePath": d.system})
	if errText != "" {
		t.Fatal(errText)
	}
	if out["deleted"] != true || len(out["attachedDesigns"].([]any)) != 2 {
		t.Fatalf("result %v", out)
	}
	if exists(d.system) {
		t.Fatal("the design system is still on disk")
	}
	if v := d.versions[d.system]; len(v) != 1 || v[0].reason != history.BeforeDelete || string(v[0].data) != string(system) {
		t.Fatalf("final version: %+v", v)
	}
	if len(d.closed) != 1 || d.closed[0] != d.system {
		t.Fatalf("closed %v", d.closed)
	}
	if after, err := os.ReadFile(designs[0]); err != nil || string(after) != string(before) {
		t.Fatalf("an attached design was rewritten (%v)", err)
	}
	for _, path := range designs {
		if !exists(path) {
			t.Errorf("%s was removed", path)
		}
	}
}

func TestDeleteDesignSystemSaysWhenNothingUsesIt(t *testing.T) {
	d := newSystemDeletion(t)
	d.answer = agent.Deny
	d.call("delete_design_system", map[string]any{"filePath": d.system})
	if len(d.asked) != 1 || !strings.Contains(d.asked[0].Detail, "No designs use it") {
		t.Fatalf("asked %+v", d.asked)
	}
}

func TestDeleteDesignSystemRejectsWithoutAsking(t *testing.T) {
	d := newSystemDeletion(t)
	d.answer = agent.AllowOnce
	plain, errText := d.call("create_design", map[string]any{"name": "Notes"})
	if errText != "" {
		t.Fatal(errText)
	}
	for name, path := range map[string]string{
		"plain design":   plain["filePath"].(string),
		"outside":        filepath.Join(t.TempDir(), ".blueline", "Other.lib.ble"),
		"relative":       "Romlin.lib.ble",
		"missing system": filepath.Join(d.root, ".blueline", "Ghost.lib.ble"),
	} {
		if _, errText := d.call("delete_design_system", map[string]any{"filePath": path}); errText == "" {
			t.Errorf("%s: deleted", name)
		}
	}
	// The design tool still refuses systems and points to the right tool.
	if _, errText := d.call("delete_design", map[string]any{"filePath": d.system}); !strings.Contains(errText, "delete_design_system") {
		t.Errorf("delete_design on a system: %q", errText)
	}
	if len(d.asked) != 0 || !exists(d.system) || !exists(plain["filePath"].(string)) {
		t.Fatalf("asked %v; files were removed", d.asked)
	}
}

// updateFixture is a system with a mode axis (Cabinet, Console) and a button.
type updateFixture struct {
	t    *testing.T
	call func(name string, args map[string]any) (map[string]any, string)
	h    *Host
	path string
	s    *session.Session
}

func newUpdateFixture(t *testing.T) *updateFixture {
	t.Helper()
	call, root, h := projectToolsFixture(t)
	path := filepath.Join(root, ".blueline", "Romlin.lib.ble")
	if _, err := h.env.OpenDesign(path); err != nil {
		t.Fatal(err)
	}
	return &updateFixture{t: t, call: call, h: h, path: path, s: h.sessions[path]}
}

func (f *updateFixture) update(ops ...map[string]any) (map[string]any, string) {
	f.t.Helper()
	return f.call("update_design_system", map[string]any{"filePath": f.path, "operations": ops})
}

func (f *updateFixture) mustUpdate(ops ...map[string]any) map[string]any {
	f.t.Helper()
	out, errText := f.update(ops...)
	if errText != "" {
		f.t.Fatal(errText)
	}
	return out
}

func (f *updateFixture) bytes() string {
	f.t.Helper()
	data, err := f.s.Doc.Bytes()
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

func (f *updateFixture) value(name, mode string) any {
	f.t.Helper()
	v, err := f.s.Doc.Eval("$"+name, ble.Theme{"mode": mode})
	if err != nil {
		f.t.Fatalf("$%s in %s: %v", name, mode, err)
	}
	return v
}

func op(kind string, fields map[string]any) map[string]any {
	fields["op"] = kind
	return fields
}

func TestUpdateDesignSystemAppliesEveryOperationAsOneUndoStep(t *testing.T) {
	f := newUpdateFixture(t)
	before, depth := f.bytes(), f.s.WS.UndoDepth()

	out := f.mustUpdate(
		op("addToken", map[string]any{"name": "color.brand", "type": "color", "value": "#1f6feb", "group": "Colors", "description": "Primary action"}),
		op("addToken", map[string]any{"name": "color.page", "type": "color", "values": map[string]any{"Cabinet": "#FFFFFF", "Console": "#0B1220"}}),
		op("addToken", map[string]any{"name": "color.action", "type": "color", "value": "$color.brand"}),
		op("addToken", map[string]any{"name": "space.md", "type": "number", "value": 16, "values": map[string]any{"Console": 12}}),
		op("setToken", map[string]any{"name": "color.page", "values": map[string]any{"Console": "#000000"}}),
		op("setToken", map[string]any{"name": "space.md", "description": "Default gap", "group": "Spacing"}),
		op("addMode", map[string]any{"name": "Compact", "copyFrom": "Console"}),
		op("setTextStyle", map[string]any{"name": "heading", "group": "Headings", "properties": map[string]any{"fontSize": 28, "fontWeight": 700, "fill": "$color.brand"}}),
		op("setOverview", map[string]any{"text": "Calm, high-contrast UI."}),
		op("setComponentNote", map[string]any{"component": "button", "text": "Primary action", "group": "Actions"}),
		op("renameToken", map[string]any{"from": "color.brand", "to": "color.accent"}),
	)
	if out["applied"] != float64(11) {
		t.Fatalf("result %v", out)
	}
	if f.s.WS.UndoDepth() != depth+1 || f.s.WS.UndoLabel() != "Update design system" {
		t.Fatalf("undo depth %d (%q), want one step over %d", f.s.WS.UndoDepth(), f.s.WS.UndoLabel(), depth)
	}

	// Per-mode values and the fallback.
	if f.value("color.page", "Cabinet") != "#FFFFFF" || f.value("color.page", "Console") != "#000000" {
		t.Error("per-mode values were not kept")
	}
	if f.value("space.md", "Cabinet") != 16. || f.value("space.md", "Console") != 12. || f.value("space.md", "Compact") != 12. {
		t.Errorf("space.md: %v %v %v", f.value("space.md", "Cabinet"), f.value("space.md", "Console"), f.value("space.md", "Compact"))
	}
	// The alias and the rename: bindings inside the system follow the new name,
	// the old name keeps resolving.
	doc := f.s.Doc
	for _, name := range []string{"color.action", "color.brand"} {
		if target, _ := doc.VariableValue(name, ble.Theme{"mode": "Cabinet"}); target != "$color.accent" {
			t.Errorf("$%s is bound to %v, want $color.accent", name, target)
		}
	}
	if f.value("color.action", "Cabinet") != "#1F6FEB" {
		t.Errorf("alias resolves to %v", f.value("color.action", "Cabinet"))
	}
	system := doc.DesignSystem()
	if system.TextStyles["heading"].Properties["fill"] != "$type.heading.color" || system.TextStyles["heading"].Group != "Headings" {
		t.Errorf("text style %+v", system.TextStyles["heading"])
	}
	if fill, _ := doc.VariableValue("type.heading.color", ble.Theme{"mode": "Cabinet"}); fill != "$color.accent" {
		t.Errorf("the style's color token holds %v, want $color.accent", fill)
	}
	if f.value("type.heading.size", "Cabinet") != 28. || f.value("type.heading.weight", "Cabinet") != 700. {
		t.Error("text style literals were not written to its tokens")
	}
	if system.Overview != "Calm, high-contrast UI." || system.Components["button"].Description != "Primary action" || system.Components["button"].Group != "Actions" {
		t.Errorf("notes: %q %+v", system.Overview, system.Components)
	}
	if meta := system.Tokens["color.accent"]; meta.Group != "Colors" || meta.Description != "Primary action" {
		t.Errorf("metadata followed the rename badly: %+v", meta)
	}
	if system.Tokens["space.md"].Group != "Spacing" || system.Tokens["space.md"].Description != "Default gap" {
		t.Errorf("space.md metadata %+v", system.Tokens["space.md"])
	}

	// The result lists the entries that resulted, not the whole system.
	changed := out["changed"].(map[string]any)
	modes := changed["themes"].(map[string]any)["mode"].([]any)
	if len(modes) != 3 || modes[2] != "Compact" || changed["overview"] != "Calm, high-contrast UI." {
		t.Errorf("changed modes %v overview %v", modes, changed["overview"])
	}
	if token := changed["tokens"].(map[string]any)["$color.accent"].(map[string]any); token["type"] != "color" || token["group"] != "Colors" {
		t.Errorf("changed token %v", token)
	}
	if out["designSystem"] != nil {
		t.Error("the whole system was returned")
	}

	// Removals are one more step; two undos restore the start.
	f.mustUpdate(
		op("removeTextStyle", map[string]any{"name": "heading"}),
		op("removeToken", map[string]any{"name": "color.action"}),
		op("removeMode", map[string]any{"name": "Compact"}),
	)
	if doc.Variables["color.action"] != nil || len(system.TextStyles) != 0 || len(doc.Themes["mode"]) != 2 {
		t.Error("removals did not apply")
	}
	for range 2 {
		if !f.s.WS.Undo() {
			t.Fatal("nothing to undo")
		}
	}
	if f.bytes() != before || f.s.WS.UndoDepth() != depth {
		t.Fatal("two undos did not restore the original system")
	}
}

func TestUpdateDesignSystemRemovesModesAndTheirValues(t *testing.T) {
	f := newUpdateFixture(t)
	f.mustUpdate(op("addToken", map[string]any{"name": "color.page", "type": "color", "values": map[string]any{"Cabinet": "#FFFFFF", "Console": "#0B1220"}}))
	f.mustUpdate(op("removeMode", map[string]any{"name": "Cabinet"}))
	if f.value("color.page", "Console") != "#0B1220" || len(f.s.Doc.Themes["mode"]) != 1 {
		t.Fatalf("modes %v, value %v", f.s.Doc.Themes, f.value("color.page", "Console"))
	}
	f.mustUpdate(op("removeMode", map[string]any{"name": "Console"}))
	if len(f.s.Doc.Themes) != 0 || f.s.Doc.Variables["color.page"].Value != "#0B1220" {
		t.Fatalf("last mode: themes %v, value %v", f.s.Doc.Themes, f.s.Doc.Variables["color.page"].Value)
	}
	// A system without modes creates the axis with its first mode.
	f.mustUpdate(op("addMode", map[string]any{"name": "Light"}))
	if got := f.s.Doc.Themes["mode"]; len(got) != 1 || got[0] != "Light" {
		t.Fatalf("themes %v", f.s.Doc.Themes)
	}
}

func TestUpdateDesignSystemFailureChangesNothing(t *testing.T) {
	f := newUpdateFixture(t)
	f.mustUpdate(
		op("addToken", map[string]any{"name": "color.brand", "type": "color", "value": "#112233"}),
		op("addToken", map[string]any{"name": "color.action", "type": "color", "value": "$color.brand"}),
	)
	before, depth, redo := f.bytes(), f.s.WS.UndoDepth(), f.s.WS.RedoDepth()

	good := op("addToken", map[string]any{"name": "color.extra", "type": "color", "value": "#445566"})
	for name, c := range map[string]struct {
		bad  map[string]any
		want string
	}{
		"unknown token":        {op("setToken", map[string]any{"name": "nope", "value": 1}), "no token $nope"},
		"duplicate":            {op("addToken", map[string]any{"name": "color.brand", "type": "color", "value": "#000"}), "already exists"},
		"bad type":             {op("addToken", map[string]any{"name": "x", "type": "length", "value": 1}), "type must be one of"},
		"bad color":            {op("addToken", map[string]any{"name": "x", "type": "color", "value": "blue"}), "not a color value"},
		"wrong literal":        {op("setToken", map[string]any{"name": "color.brand", "value": 3}), "not a color value"},
		"alias to nothing":     {op("addToken", map[string]any{"name": "x", "type": "color", "value": "$missing"}), "no such token"},
		"alias of wrong type":  {op("addToken", map[string]any{"name": "x", "type": "number", "value": "$color.brand"}), "is a color token"},
		"unknown mode":         {op("addToken", map[string]any{"name": "x", "type": "number", "values": map[string]any{"Sepia": 1}}), "no mode \"Sepia\""},
		"mode left uncovered":  {op("addToken", map[string]any{"name": "x", "type": "number", "values": map[string]any{"Cabinet": 1}}), "has no value for"},
		"alias cycle":          {op("setToken", map[string]any{"name": "color.brand", "value": "$color.action"}), "unresolved"},
		"remove in use":        {op("removeToken", map[string]any{"name": "color.brand"}), "token $color.action"},
		"rename to taken name": {op("renameToken", map[string]any{"from": "color.brand", "to": "color.action"}), "already exists"},
		"rename with colon":    {op("renameToken", map[string]any{"from": "color.brand", "to": "a:b"}), "invalid variable name"},
		"unknown component":    {op("setComponentNote", map[string]any{"component": "ghost", "text": "x"}), "no reusable component"},
		"unknown style prop":   {op("setTextStyle", map[string]any{"name": "body", "properties": map[string]any{"kerning": 1}}), "unknown text style property"},
		"remove missing style": {op("removeTextStyle", map[string]any{"name": "ghost"}), "no text style"},
		"unknown mode removed": {op("removeMode", map[string]any{"name": "Sepia"}), "no mode"},
		"nothing to change":    {op("setToken", map[string]any{"name": "color.brand"}), "nothing to change"},
		"unknown field":        {op("setToken", map[string]any{"name": "color.brand", "valeu": "#000000"}), "unknown field \"valeu\""},
		"unknown op":           {map[string]any{"op": "deleteEverything"}, "unknown op"},
	} {
		_, errText := f.update(good, c.bad)
		if errText == "" || !strings.Contains(errText, c.want) {
			t.Errorf("%s: error %q, want it to contain %q", name, errText, c.want)
			continue
		}
		if !strings.Contains(errText, "operations[1]") {
			t.Errorf("%s: error does not name the failing operation: %s", name, errText)
		}
		if f.bytes() != before || f.s.WS.UndoDepth() != depth || f.s.WS.RedoDepth() != redo || f.s.Doc.Variables["color.extra"] != nil {
			t.Fatalf("%s: a rejected list changed the system or its history", name)
		}
	}
	if _, errText := f.call("update_design_system", map[string]any{"filePath": f.path, "operations": []any{}}); errText == "" {
		t.Error("an empty list was accepted")
	}
}

func TestUpdateDesignSystemRefusesRemovingAModeAComponentPins(t *testing.T) {
	f := newUpdateFixture(t)
	f.mustUpdate(op("addToken", map[string]any{"name": "color.ink", "type": "color", "values": map[string]any{"Cabinet": "#111111", "Console": "#EEEEEE"}}))
	if _, _, err := runSnippet(f.s, "doc.set('button','fill','$color.ink'); doc.set('button','theme',{mode:'Console'})", "pin"); err != nil {
		t.Fatal(err)
	}
	before := f.bytes()
	if _, errText := f.update(op("removeMode", map[string]any{"name": "Console"})); !strings.Contains(errText, "operations[0]") || f.bytes() != before {
		t.Fatalf("removing a pinned mode: %q", errText)
	}
}

func TestUpdateDesignSystemRejectsNonSystems(t *testing.T) {
	f := newUpdateFixture(t)
	design, errText := f.call("create_design", map[string]any{"name": "Home", "designSystem": "Romlin"})
	if errText != "" {
		t.Fatal(errText)
	}
	ops := []any{op("setOverview", map[string]any{"text": "x"})}
	for name, path := range map[string]string{
		"design":  design["filePath"].(string),
		"missing": filepath.Join(filepath.Dir(f.path), "Ghost.lib.ble"),
		"outside": filepath.Join(t.TempDir(), "Other.lib.ble"),
		"empty":   "",
	} {
		if _, errText := f.call("update_design_system", map[string]any{"filePath": path, "operations": ops}); errText == "" {
			t.Errorf("%s: accepted %q", name, path)
		}
	}
	if f.s.Doc.DesignSystem().Overview != "" {
		t.Error("a rejected call edited the system")
	}
}

func TestUpdateDesignSystemOpensAClosedSystem(t *testing.T) {
	f := newUpdateFixture(t)
	delete(f.h.sessions, f.path)
	out := f.mustUpdate(op("addToken", map[string]any{"name": "color.brand", "type": "color", "value": "#AABBCC"}))
	opened := f.h.sessions[f.path]
	if out["applied"] != float64(1) || opened == nil {
		t.Fatalf("closed system: %v", out)
	}
	if v, _ := opened.Doc.Eval("$color.brand", nil); v != "#AABBCC" || opened.WS.UndoDepth() != 1 {
		t.Fatalf("value %v, undo depth %d", v, opened.WS.UndoDepth())
	}
}

func TestUpdateDesignSystemInAnAgentTurnIsOneUndoStepWithOtherEdits(t *testing.T) {
	f := newUpdateFixture(t)
	versions := recordVersions(f.h)
	before := f.bytes()
	token, err := f.h.beginTurnAs("", &projects.Project{Name: "Example", Path: filepath.Dir(filepath.Dir(f.path))}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(AgentTurnEnv, token)
	f.mustUpdate(op("addToken", map[string]any{"name": "space.md", "type": "number", "value": 16}))
	f.mustUpdate(op("setOverview", map[string]any{"text": "Compact"}))
	if _, errText := f.call("execute", map[string]any{"filePath": f.path, "input": "doc.create('rectangle',{id:'swatch',width:8,height:8})"}); errText != "" {
		t.Fatal(errText)
	}
	if f.s.WS.UndoDepth() != 1 {
		t.Fatalf("undo depth %d, want one step for the turn's edits", f.s.WS.UndoDepth())
	}
	if got := versions[f.path]; len(got) != 1 || got[0].reason != history.BeforeAgent || string(got[0].data) != before {
		t.Fatalf("versions %+v", got)
	}
	f.h.EndTurn(token)
}

func TestCreateDesignSystemCopiesAStarterLook(t *testing.T) {
	call, root, h := projectToolsFixture(t)
	listed, errText := call("get_style", nil)
	if errText != "" || !strings.Contains(fmt.Sprint(listed["styles"]), "Switchboard") {
		t.Fatalf("get_style does not list the looks: %v %s", listed, errText)
	}
	if _, errText := call("create_design_system", map[string]any{"title": "Depot", "from": "Nowhere"}); !strings.Contains(errText, "Switchboard") {
		t.Fatalf("an unknown look is not refused with the names: %q", errText)
	}

	out, errText := call("create_design_system", map[string]any{"title": "Depot", "from": "switchboard"})
	if errText != "" {
		t.Fatal(errText)
	}
	path := filepath.Join(root, ".blueline", "Depot.lib.ble")
	s := h.sessions[path]
	if out["filePath"] != path || s == nil {
		t.Fatalf("created %v", out)
	}
	system := s.Doc.DesignSystem()
	if system.Title != "Depot" || system.Overview == "" || len(system.Components) == 0 {
		t.Fatalf("the copy is not the look renamed: %+v", system)
	}
}

func TestUpdateDesignSystemResultListsOnlyChangedEntries(t *testing.T) {
	f := newUpdateFixture(t)
	f.mustUpdate(
		op("addToken", map[string]any{"name": "space.md", "type": "number", "value": 10}),
		op("addToken", map[string]any{"name": "color.page", "type": "color", "value": "#FFFFFF"}),
		op("setTextStyle", map[string]any{"name": "heading", "properties": map[string]any{"fontSize": 28}}),
	)

	out := f.mustUpdate(
		op("scaleTokens", map[string]any{"prefix": "space", "factor": 1.55, "round": 1}),
		op("removeTextStyle", map[string]any{"name": "heading"}),
	)
	changed := out["changed"].(map[string]any)
	tokens := changed["tokens"].(map[string]any)
	if len(tokens) != 1 || tokens["$space.md"].(map[string]any)["value"] != 16.0 {
		t.Errorf("changed tokens %v", tokens)
	}
	if changed["textStyles"] != nil || changed["components"] != nil || changed["overview"] != nil {
		t.Errorf("unchanged parts were returned: %v", changed)
	}
	removed := out["removed"].(map[string]any)
	if names := removed["textStyles"].([]any); len(names) != 1 || names[0] != "heading" || removed["tokens"] != nil {
		t.Errorf("removed %v", removed)
	}
}
