package tools

import (
	"bytes"
	"encoding/json"
	"maquette/internal/history"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/session"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAgentTurnGroupsEditsPerDesign(t *testing.T) {
	a, b, c := session.New(mqt.NewDocument()), session.New(mqt.NewDocument()), session.New(mqt.NewDocument())
	dir := filepath.Join(t.TempDir(), ".maquette")
	pa, pb, pc := filepath.Join(dir, "a.mqt"), filepath.Join(dir, "b.mqt"), filepath.Join(dir, "c.mqt")
	project := projects.Project{Name: "P", Path: filepath.Dir(dir)}
	h := newTestHost(map[string]*session.Session{pa: a, pb: b, pc: c})
	versions := recordVersions(h)
	originalA, _ := a.Doc.Bytes()
	sock := shortSockPath(t)
	ln, err := ServeSocket(h, sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := ln.Close(); err != nil {
			t.Error(err)
		}
	})
	cs := connectMCP(t, sock)

	// The MCP server identifies itself with the turn token it was launched with.
	token, err := h.beginTurn(&project, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(agentTurnEnv, token)
	edit := func(path, input string) {
		t.Helper()
		if res := callTool(t, cs, "execute", map[string]any{"filePath": path, "input": input}); res.IsError {
			t.Fatal(resultText(t, res))
		}
	}
	edit(pa, "doc.create('rectangle',{id:'a1',width:10,height:10})")
	edit(pb, "doc.create('rectangle',{id:'b1',width:10,height:10})")
	edit(pa, "doc.create('rectangle',{id:'a2',width:20,height:10})")
	edit(pb, "doc.create('rectangle',{id:'b2',width:20,height:10})")
	edit(pc, "doc.children()") // reads leave no version and no step

	for path, s := range map[string]*session.Session{pa: a, pb: b} {
		if s.WS.UndoDepth() != 1 || s.WS.UndoLabel() != "Agent changes" || s.Doc.NodeCount() != 2 {
			t.Fatalf("%s: undo depth %d (%q), nodes %d; want one step covering both edits", path, s.WS.UndoDepth(), s.WS.UndoLabel(), s.Doc.NodeCount())
		}
		if got := versions[path]; len(got) != 1 || got[0].reason != history.BeforeAgent || !bytes.Equal(got[0].data, originalA) {
			t.Fatalf("%s: versions %+v; want one BeforeAgent version of the unedited design", path, got)
		}
	}
	if len(versions[pc]) != 0 || c.WS.UndoDepth() != 0 {
		t.Fatalf("read-only call recorded a version or step: %+v", versions[pc])
	}
	if touched := h.EndTurn(token); strings.Join(touched, ",") != pa+","+pb {
		t.Fatalf("touched designs %v", touched)
	}

	// A lingering agent process cannot act once its turn ends.
	res := callTool(t, cs, "execute", map[string]any{"filePath": pa, "input": "doc.create('rectangle',{id:'a3',width:5,height:5})"})
	if !res.IsError || !strings.Contains(resultText(t, res), "ended") || a.WS.UndoDepth() != 1 {
		t.Fatalf("ended turn's call ran: %s, depth %d", resultText(t, res), a.WS.UndoDepth())
	}
	a.WS.Undo()
	if after, _ := a.Doc.Bytes(); !bytes.Equal(after, originalA) {
		t.Fatal("one undo did not restore the design from before the turn")
	}
	b.WS.Undo()
	if b.Doc.NodeCount() != 0 || b.WS.UndoDepth() != 0 {
		t.Fatal("one undo did not revert all of the turn's edits to the second design")
	}
}

func TestCreateDesignForAgentTurn(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	registered, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	project := registered[0]
	writeSystemFixture(t, filepath.Join(root, ".maquette"), "Romlin")

	h := newTestHost(nil)
	versions := recordVersions(h)
	testEnv(h).open = func(path string) (string, error) {
		doc, err := LoadDesign(path)
		if err != nil {
			return "", err
		}
		h.RegisterSession("", path, session.New(doc))
		return path, nil
	}
	create := func(token, name, system string) (string, error) {
		payload, _ := json.Marshal(map[string]string{"name": name, "designSystem": system})
		out, err := h.callFrom(token, "create_design", payload)
		if err != nil {
			return "", err
		}
		return out.(map[string]any)["filePath"].(string), nil
	}

	if _, err := create("", "Sign in", "Romlin"); err == nil {
		t.Fatal("create_design worked outside an agent turn")
	}
	token, err := h.beginTurn(&project, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := create(token, "Sign in", "Missing"); err == nil || !strings.Contains(err.Error(), "available: Romlin") {
		t.Fatalf("unknown system: %v", err)
	}
	signIn, err := create(token, "Sign in", "romlin")
	if err != nil {
		t.Fatal(err)
	}
	dashboard, err := create(token, "Dashboard", "Romlin")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(signIn) != "Sign in.mqt" || filepath.Base(dashboard) != "Dashboard.mqt" || filepath.Dir(signIn) != filepath.Join(mqt.CanonicalDocumentPath(root), ".maquette") {
		t.Fatalf("designs created at %s and %s", signIn, dashboard)
	}
	designs, err := projects.DiscoverDesigns(project)
	if err != nil || len(designs) != 3 {
		t.Fatalf("project designs %v (%v); want the system and both new designs", designs, err)
	}

	for _, path := range []string{signIn, dashboard} {
		s := h.sessions[path]
		if s == nil || s.Doc.Library("Romlin") == nil || s.Doc.Maquette.DesignSystemAlias != "Romlin" {
			t.Fatalf("%s is not bound to the system", path)
		}
		for _, input := range []string{"doc.create('ref',{ref:'Romlin:button',x:10,y:10})", "doc.create('rectangle',{width:50,height:50})"} {
			payload, _ := json.Marshal(map[string]string{"filePath": path, "input": input})
			if _, err := h.callFrom(token, "execute", payload); err != nil {
				t.Fatal(err)
			}
		}
		if s.WS.UndoDepth() != 1 || s.Doc.NodeCount() != 2 {
			t.Fatalf("%s: undo depth %d; want one step", path, s.WS.UndoDepth())
		}
		if got := versions[path]; len(got) != 1 || got[0].reason != history.BeforeAgent {
			t.Fatalf("%s: versions %+v", path, got)
		}
		s.WS.Undo()
		if s.Doc.NodeCount() != 0 {
			t.Fatalf("%s: undo left agent edits", path)
		}
	}
	if touched := h.EndTurn(token); len(touched) != 2 {
		t.Fatalf("touched %v", touched)
	}
}

func TestConversationTokenServesEachTurnAndIsRefusedBetweenThem(t *testing.T) {
	project := projects.Project{Name: "P", Path: t.TempDir()}
	design := filepath.Join(project.Path, ".maquette", "a.mqt")
	h := newTestHost(nil)
	for turn := range 2 {
		token, err := h.beginTurnAs("conversation-token", &project, design)
		if err != nil || token != "conversation-token" {
			t.Fatalf("turn %d: token %q, %v", turn, token, err)
		}
		call, err := h.newCall(token, nil)
		if err != nil || call.turn == nil {
			t.Fatalf("turn %d: a call from the running turn must be scoped to it: %v", turn, err)
		}
		h.EndTurn(token)
		if _, err := h.newCall(token, nil); err == nil {
			t.Fatalf("turn %d: a kept agent made an unscoped call after its turn ended", turn)
		}
	}
}

func TestToolNamesAreTheMCPTools(t *testing.T) {
	names := toolNames(true)
	for _, want := range []string{"execute", "save", browserToolName} {
		if !slices.Contains(names, want) {
			t.Errorf("tool names lack %q: %v", want, names)
		}
	}
	definitions, err := toolDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	if len(definitions) != len(names) {
		t.Errorf("%d tools are allowed but the server offers %d", len(names), len(definitions))
	}
}
