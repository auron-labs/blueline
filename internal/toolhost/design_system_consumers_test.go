package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/projects"
	"blueline/internal/session"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// consumerFixture is a system with a color.brand token and three designs:
// Home (open, imports the system as Romlin), Settings (closed, imports it as
// ui) and Plain (closed, imports nothing).
type consumerFixture struct {
	*updateFixture
	home, settings, plain string
}

func newConsumerFixture(t *testing.T) *consumerFixture {
	t.Helper()
	f := &consumerFixture{updateFixture: newUpdateFixture(t)}
	f.mustUpdate(
		op("addToken", map[string]any{"name": "color.brand", "type": "color", "value": "#1F6FEB"}),
		op("addToken", map[string]any{"name": "color.spare", "type": "color", "value": "#222222"}),
	)
	if _, errText := f.call("save", map[string]any{"filePath": f.path}); errText != "" {
		t.Fatal(errText)
	}
	design, errText := f.call("create_design", map[string]any{"name": "Home", "designSystem": "Romlin"})
	if errText != "" {
		t.Fatal(errText)
	}
	f.home = design["filePath"].(string)
	if _, errText := f.call("execute", map[string]any{"filePath": f.home, "input": "doc.create('rectangle',{id:'card',width:8,height:8,fill:'$Romlin:color.brand'}); doc.create('rectangle',{id:'spare',width:8,height:8,fill:'$Romlin:color.spare'})"}); errText != "" {
		t.Fatal(errText)
	}
	dir := filepath.Dir(f.path)
	f.settings = filepath.Join(dir, "Settings.ble")
	f.plain = filepath.Join(dir, "Plain.ble")
	settings := `{"version":"1","imports":{"ui":"Romlin.lib.ble"},"blueline":{"schemaVersion":1,"designSystemAlias":"ui"},"children":[
	 {"id":"bar","type":"rectangle","width":8,"height":8,"fill":"$ui:color.brand","stroke":"$ui:color.brand","strokeWidth":1},
	 {"id":"inst","type":"ref","ref":"ui:button","descendants":{"x":{"fill":"$ui:color.brand"}}},
	 {"id":"spare","type":"rectangle","width":8,"height":8,"fill":"$ui:color.spare"}]}`
	if err := os.WriteFile(f.settings, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.plain, []byte(`{"version":"1","children":[{"id":"r","type":"rectangle","width":8,"height":8,"fill":"$color.brand"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *consumerFixture) diskBytes(path string) string {
	f.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		f.t.Fatal(err)
	}
	return string(data)
}

func fillsOf(s *session.Session) []any {
	var fills []any
	s.Doc.EachNode(func(n *ble.Node) bool {
		if fill, ok := n.Get("fill"); ok {
			fills = append(fills, fill)
		}
		return true
	})
	return fills
}

func fillOf(t *testing.T, s *session.Session, id string) any {
	t.Helper()
	node := s.Doc.Find(id)
	if node == nil {
		t.Fatalf("no node %s", id)
	}
	return node.Value("fill")
}

func TestRenameTokenRewritesEveryConsumerAsOneUndoStepEach(t *testing.T) {
	f := newConsumerFixture(t)
	home := f.h.sessions[f.home]
	homeBefore, homeDepth := docBytes(t, home), home.WS.UndoDepth()
	plainBefore := f.diskBytes(f.plain)

	out := f.mustUpdate(op("renameToken", map[string]any{"from": "color.brand", "to": "color.primary"}))

	changed, _ := out["renamedIn"].([]any)
	if len(changed) != 2 {
		t.Fatalf("renamedIn %v", out["renamedIn"])
	}
	for _, c := range changed {
		use := c.(map[string]any)
		switch use["filePath"] {
		case f.home:
			if use["nodes"] != float64(1) {
				t.Errorf("Home %v", use)
			}
		case f.settings:
			if use["nodes"] != float64(2) {
				t.Errorf("Settings %v", use)
			}
		default:
			t.Errorf("unexpected consumer %v", use)
		}
	}

	settings := f.h.sessions[f.settings]
	if settings == nil {
		t.Fatal("the closed consumer was not opened in the editor")
	}
	if f.h.sessions[f.plain] != nil {
		t.Error("a design that does not use the system was opened")
	}
	if got := fillsOf(home); !reflect.DeepEqual(got, []any{"$Romlin:color.primary", "$Romlin:color.spare"}) {
		t.Errorf("Home fills %v", got)
	}
	stroke := settings.Doc.Find("bar").Value("stroke")
	override := settings.Doc.Find("inst").Value("descendants").(map[string]any)["x"].(map[string]any)
	if fillOf(t, settings, "bar") != "$ui:color.primary" || stroke != "$ui:color.primary" || override["fill"] != "$ui:color.primary" || fillOf(t, settings, "spare") != "$ui:color.spare" {
		t.Errorf("Settings not rewritten:\n%s", docBytes(t, settings))
	}
	if f.diskBytes(f.plain) != plainBefore {
		t.Error("an unrelated design changed")
	}

	// The system keeps the old name as an alias, so a design that was not rewritten still resolves.
	if v, err := f.s.Doc.Eval("$color.brand", nil); err != nil || v != "#1F6FEB" {
		t.Errorf("retained alias: %v, %v", v, err)
	}

	if f.s.WS.UndoDepth() != 2 || settings.WS.UndoDepth() != 1 || home.WS.UndoDepth() != homeDepth+1 {
		t.Fatalf("undo depths: system %d, Settings %d, Home %d (was %d)", f.s.WS.UndoDepth(), settings.WS.UndoDepth(), home.WS.UndoDepth(), homeDepth)
	}
	home.WS.Undo()
	if docBytes(t, home) != homeBefore {
		t.Errorf("one undo did not restore Home:\n%s", docBytes(t, home))
	}
	settings.WS.Undo()
	if fillOf(t, settings, "bar") != "$ui:color.brand" {
		t.Error("one undo did not restore Settings")
	}
}

func TestRenameTokenCanLeaveConsumersAlone(t *testing.T) {
	f := newConsumerFixture(t)
	home := f.h.sessions[f.home]
	before, depth := docBytes(t, home), home.WS.UndoDepth()

	out, errText := f.call("update_design_system", map[string]any{"filePath": f.path, "consumers": false, "operations": []any{
		op("renameToken", map[string]any{"from": "color.brand", "to": "color.primary"}),
	}})
	if errText != "" {
		t.Fatal(errText)
	}
	if out["renamedIn"] != nil || docBytes(t, home) != before || home.WS.UndoDepth() != depth || f.h.sessions[f.settings] != nil {
		t.Fatalf("consumers:false touched a consumer: %v", out)
	}
	if f.s.Doc.Variables["color.primary"] == nil {
		t.Error("the system was not renamed")
	}
}

func TestRenameChainRewritesFromTheOriginalName(t *testing.T) {
	f := newConsumerFixture(t)
	out := f.mustUpdate(
		op("renameToken", map[string]any{"from": "color.brand", "to": "color.primary"}),
		op("renameToken", map[string]any{"from": "color.primary", "to": "color.accent"}),
	)
	home := f.h.sessions[f.home]
	if got := fillsOf(home); !reflect.DeepEqual(got, []any{"$Romlin:color.accent", "$Romlin:color.spare"}) {
		t.Errorf("Home fills %v", got)
	}
	nodes := map[string]float64{}
	for _, c := range out["renamedIn"].([]any) {
		use := c.(map[string]any)
		nodes[filepath.Base(use["filePath"].(string))] = use["nodes"].(float64)
	}
	if nodes["Home.ble"] != 1 || nodes["Settings.ble"] != 2 {
		t.Errorf("a chained rename counted a node twice: %v", nodes)
	}
}

func TestRemoveTokenReportsConsumersWithoutRewritingThem(t *testing.T) {
	f := newConsumerFixture(t)
	home := f.h.sessions[f.home]
	homeBefore, depth := docBytes(t, home), home.WS.UndoDepth()
	settingsBefore := f.diskBytes(f.settings)

	out := f.mustUpdate(
		op("removeToken", map[string]any{"name": "color.brand"}),
		op("removeToken", map[string]any{"name": "color.spare"}),
	)
	refs, _ := out["stillReferencedBy"].([]any)
	got := map[string]float64{}
	for _, r := range refs {
		use := r.(map[string]any)
		got[use["token"].(string)+" "+filepath.Base(use["filePath"].(string))] = use["nodes"].(float64)
	}
	want := map[string]float64{"color.brand Home.ble": 1, "color.brand Settings.ble": 2, "color.spare Home.ble": 1, "color.spare Settings.ble": 1}
	if len(got) != len(want) {
		t.Fatalf("stillReferencedBy %v", got)
	}
	for key, nodes := range want {
		if got[key] != nodes {
			t.Errorf("%s: %v nodes, want %v (all: %v)", key, got[key], nodes, got)
		}
	}
	if out["renamedIn"] != nil {
		t.Error("a removal reported renames")
	}
	if docBytes(t, home) != homeBefore || home.WS.UndoDepth() != depth {
		t.Error("removal rewrote an open consumer")
	}
	if f.h.sessions[f.settings] != nil || f.diskBytes(f.settings) != settingsBefore {
		t.Error("removal opened or changed a closed consumer")
	}
	if f.s.Doc.Variables["color.brand"] != nil {
		t.Error("the token was not removed from the system")
	}
}

func TestRemoveTokenWithoutConsumersReportsNothing(t *testing.T) {
	f := newConsumerFixture(t)
	f.mustUpdate(op("addToken", map[string]any{"name": "space.md", "type": "number", "value": 16}))
	if out := f.mustUpdate(op("removeToken", map[string]any{"name": "space.md"})); out["stillReferencedBy"] != nil {
		t.Errorf("reported %v", out["stillReferencedBy"])
	}
}

func TestRenameTokenInAnAgentTurnKeepsOneVersionAndUndoStepPerDesign(t *testing.T) {
	f := newConsumerFixture(t)
	versions := recordVersions(f.h)
	home := f.h.sessions[f.home]
	homeBefore, homeDepth := docBytes(t, home), home.WS.UndoDepth()
	settingsBefore := f.diskBytes(f.settings)
	token, err := f.h.beginTurnAs("", &projects.Project{Name: "Example", Path: filepath.Dir(filepath.Dir(f.path))}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(AgentTurnEnv, token)
	defer f.h.EndTurn(token)

	f.mustUpdate(op("renameToken", map[string]any{"from": "color.brand", "to": "color.primary"}))
	f.mustUpdate(op("renameToken", map[string]any{"from": "color.primary", "to": "color.accent"}))
	if _, errText := f.call("execute", map[string]any{"filePath": f.settings, "input": "doc.create('rectangle',{id:'extra',width:8,height:8})"}); errText != "" {
		t.Fatal(errText)
	}

	settings := f.h.sessions[f.settings]
	if home.WS.UndoDepth() != homeDepth+1 || settings.WS.UndoDepth() != 1 || f.s.WS.UndoDepth() != 2 {
		t.Fatalf("undo depths: Home %d (was %d), Settings %d, system %d", home.WS.UndoDepth(), homeDepth, settings.WS.UndoDepth(), f.s.WS.UndoDepth())
	}
	for path, before := range map[string]string{f.home: homeBefore, f.settings: settingsBefore} {
		got := versions[path]
		if len(got) != 1 || got[0].reason != history.BeforeAgent {
			t.Fatalf("%s versions %+v", filepath.Base(path), got)
		}
		if path == f.home && string(got[0].data) != before {
			t.Errorf("Home's BeforeAgent version is not its state before the turn")
		}
		if path == f.settings && !strings.Contains(string(got[0].data), "$ui:color.brand") {
			t.Errorf("Settings' BeforeAgent version is not its state before the turn")
		}
	}
}
