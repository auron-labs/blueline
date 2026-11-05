package editor

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"encoding/json"
	"penpoc/internal/agent"
	"penpoc/internal/pen"
)

func TestDesignSystemContextBindingsAndIsolation(t *testing.T) {
	d := parseFixture(t, "romlin.pen")
	d.ThemeOverride = pen.Theme{"mode": "Console"}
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
	local := parseFixture(t, "romlin.lib.pen").DesignSystemContext()
	if local.Alias != "" || local.Tokens["$color.action.primary"].Value != "$palette.accent" || local.Components["game-card"].Name == "" {
		t.Fatal("library context must use local references")
	}
	if pen.NewDocument().DesignSystemContext() != nil {
		t.Fatal("ordinary document acquired a system")
	}
	d.DropLibrary("romlin")
	if missing := d.DesignSystemContext(); missing.Alias != "romlin" || missing.Unavailable == "" {
		t.Fatal("missing attached system was hidden")
	}
}

func TestAgentPromptCountsCompleteContext(t *testing.T) {
	d := parseFixture(t, "romlin.pen")
	snapshot, _ := d.Bytes()
	messages := []agentMessage{{"You", "Use the library"}}
	prompt, err := buildAgentPrompt(d, snapshot, messages, "Update the footer")
	if err != nil || !strings.Contains(prompt, `"$romlin:color.action.primary"`) || !strings.Contains(prompt, `"romlin:game-card"`) || !strings.Contains(prompt, "Use the library") || !strings.HasSuffix(prompt, "Update the footer") {
		t.Fatalf("prompt missing context: %v", err)
	}
	base, err := buildAgentPrompt(d, snapshot, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	request := strings.Repeat("x", agent.Limit-len(base))
	if exact, err := buildAgentPrompt(d, snapshot, nil, request); err != nil || len(exact) != agent.Limit {
		t.Fatalf("exact input boundary: %d, %v", len(exact), err)
	}
	if _, err := buildAgentPrompt(d, snapshot, nil, request+"x"); err == nil {
		t.Fatal("accepted oversized complete prompt")
	}
	d.Library("romlin").DesignSystem().Overview = strings.Repeat("x", agent.Limit)
	if _, err := buildAgentPrompt(d, snapshot, nil, "small request"); err == nil {
		t.Fatal("catalogue excluded from input limit")
	}
}

func TestAgentDesignSystemPreservationAndSavedResponse(t *testing.T) {
	for _, name := range []string{"romlin.pen", "romlin.lib.pen"} {
		d := parseFixture(t, name)
		snapshot, _ := d.Bytes()
		var raw map[string]any
		_ = json.Unmarshal(snapshot, &raw)
		delete(raw, "penpoc")
		removed, _ := json.Marshal(raw)
		if _, err := agent.ParseDocument(string(removed), snapshot, d.Dir()); err == nil {
			t.Fatalf("%s lost its system metadata", name)
		}
	}
	d := parseFixture(t, "romlin.pen")
	snapshot, _ := d.Bytes()
	for _, mutate := range []func(*pen.Document){
		func(d *pen.Document) { d.Penpoc.DesignSystemAlias = "" },
		func(d *pen.Document) { delete(d.Imports, "romlin") },
		func(d *pen.Document) { d.Imports["romlin"] = "other.lib.pen" },
		func(d *pen.Document) { d.Imports["new"] = "romlin.lib.pen" },
	} {
		candidate := d.Clone()
		mutate(candidate)
		raw, _ := candidate.Bytes()
		if _, err := agent.ParseDocument(string(raw), snapshot, d.Dir()); err == nil {
			t.Fatal("accepted system/import replacement")
		}
	}
	raw, err := os.ReadFile("../../fixtures/romlin-agent-response.json")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := agent.DecodeReply(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := agent.ParseDocument(reply.Document, snapshot, d.Dir())
	if err != nil {
		t.Fatal(err)
	}
	w := pen.NewWorkspace(d)
	d.ThemeOverride = pen.Theme{"mode": "Console"}
	if changed, err := agent.ApplyDocument(w, snapshot, d.Dir(), candidate); err != nil || !changed || w.UndoDepth() != 1 {
		t.Fatalf("saved response: %v %v, undo=%d", changed, err, w.UndoDepth())
	}
	if d.Penpoc.DesignSystemAlias != "romlin" || d.Imports["romlin"] != "./romlin.lib.pen" || d.FindLocal("body-copy").Str("content") != "Your next favorite is ready." || d.ThemeOverride["mode"] != "Console" {
		t.Fatal("response lost imports, metadata, content or session mode")
	}
	if !w.Undo() {
		t.Fatal("Agent undo missing")
	}
	if restored, _ := d.Bytes(); !bytes.Equal(snapshot, restored) || !w.Redo() {
		t.Fatal("saved response did not undo/redo as one step")
	}
	library := parseFixture(t, "romlin.lib.pen")
	before, _ := library.Bytes()
	library.DesignSystem().Overview = "Updated guidance"
	updated, _ := library.Bytes()
	proposal, err := agent.ParseDocument(string(updated), before, library.Dir())
	if err != nil {
		t.Fatal(err)
	}
	original, err := pen.Parse(bytes.NewReader(before), library.Dir())
	if err != nil {
		t.Fatal(err)
	}
	ws := pen.NewWorkspace(original)
	if changed, err := agent.ApplyDocument(ws, before, library.Dir(), proposal); !changed || err != nil || !ws.Undo() || original.DesignSystem().Overview == "Updated guidance" {
		t.Fatalf("library metadata edit: %v, %v", changed, err)
	}
}

func TestAgentApplyKeepsLatestLoadedSystem(t *testing.T) {
	s, path := bindingConsumer(t)
	snapshot, _ := s.doc.Bytes()
	proposal := s.doc.Clone()
	proposal.FindLocal("body").Set("content", "Agent copy")
	raw, _ := proposal.Bytes()
	candidate, err := agent.ParseDocument(string(raw), snapshot, s.doc.Dir())
	if err != nil {
		t.Fatal(err)
	}
	source, err := pen.ReadDesignSystem(path)
	if err != nil {
		t.Fatal(err)
	}
	source.Variables["palette.accent"].Value = "#112233"
	saveBindingDocument(t, source, path)
	if err := s.doc.ReloadLibraries(); err != nil {
		t.Fatal(err)
	}
	if changed, err := agent.ApplyDocument(s.ws, snapshot, s.doc.Dir(), candidate); !changed || err != nil {
		t.Fatalf("apply after source save: %v %v", changed, err)
	}
	for _, undo := range []bool{false, true} {
		if undo && !s.ws.Undo() {
			t.Fatal("undo Agent edit")
		}
		if got, err := s.doc.Eval("$romlin:color.action.primary", nil); err != nil || got != "#112233" {
			t.Fatalf("Agent apply/undo resurrected an old system: %v %v", got, err)
		}
	}
	// A proposal referring to a component removed by a newer source save must fail.
	snapshot, _ = s.doc.Bytes()
	proposal = s.doc.Clone()
	proposal.AddChild(nil, &pen.Node{ID: "proposed-instance", Type: "ref", Props: map[string]any{"ref": "romlin:button-primary"}})
	raw, _ = proposal.Bytes()
	candidate, err = agent.ParseDocument(string(raw), snapshot, s.doc.Dir())
	if err != nil {
		t.Fatal(err)
	}
	source.Children = nil
	saveBindingDocument(t, source, path)
	if err := s.doc.ReloadLibraries(); err != nil {
		t.Fatal(err)
	}
	steps := s.ws.UndoDepth()
	if changed, err := agent.ApplyDocument(s.ws, snapshot, s.doc.Dir(), candidate); changed || err == nil {
		t.Fatal("proposal accepted a deleted source component")
	}
	if after, _ := s.doc.Bytes(); !bytes.Equal(snapshot, after) || s.ws.UndoDepth() != steps || s.doc.Library("romlin").FindLocal("button-primary") != nil {
		t.Fatal("rejected proposal changed consumer/history or revived a source component")
	}
}
