package editor

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"penpoc/internal/agent"
	"penpoc/internal/history"
	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

type recordedVersion struct {
	data   []byte
	reason history.Reason
}

func recordVersions(h *toolHost) map[string][]recordedVersion {
	versions := map[string][]recordedVersion{}
	h.recordVersion = func(path string, data []byte, reason history.Reason) {
		versions[path] = append(versions[path], recordedVersion{data, reason})
	}
	return versions
}

func TestAgentTurnGroupsEditsPerDesign(t *testing.T) {
	pen.TextMeasure = pen.EstimateMeasurer{}
	a, b, c := newSession(pen.NewDocument()), newSession(pen.NewDocument()), newSession(pen.NewDocument())
	dir := filepath.Join(t.TempDir(), ".pen")
	pa, pb, pc := filepath.Join(dir, "a.pen"), filepath.Join(dir, "b.pen"), filepath.Join(dir, "c.pen")
	project := projects.Project{Name: "P", Path: filepath.Dir(dir)}
	h := &toolHost{sessions: map[string]*session{pa: a, pb: b, pc: c}}
	versions := recordVersions(h)
	originalA, _ := a.doc.Bytes()
	sock := shortSockPath(t)
	ln, err := serveToolSocket(h, sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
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

	for path, s := range map[string]*session{pa: a, pb: b} {
		if s.ws.UndoDepth() != 1 || s.ws.UndoLabel() != "Agent changes" || s.doc.NodeCount() != 2 {
			t.Fatalf("%s: undo depth %d (%q), nodes %d; want one step covering both edits", path, s.ws.UndoDepth(), s.ws.UndoLabel(), s.doc.NodeCount())
		}
		if got := versions[path]; len(got) != 1 || got[0].reason != history.BeforeAgent || !bytes.Equal(got[0].data, originalA) {
			t.Fatalf("%s: versions %+v; want one BeforeAgent version of the unedited design", path, got)
		}
	}
	if len(versions[pc]) != 0 || c.ws.UndoDepth() != 0 {
		t.Fatalf("read-only call recorded a version or step: %+v", versions[pc])
	}
	if touched := h.endTurn(token); strings.Join(touched, ",") != pa+","+pb {
		t.Fatalf("touched designs %v", touched)
	}

	// A lingering agent process cannot act once its turn ends.
	res := callTool(t, cs, "execute", map[string]any{"filePath": pa, "input": "doc.create('rectangle',{id:'a3',width:5,height:5})"})
	if !res.IsError || !strings.Contains(resultText(t, res), "ended") || a.ws.UndoDepth() != 1 {
		t.Fatalf("ended turn's call ran: %s, depth %d", resultText(t, res), a.ws.UndoDepth())
	}
	a.ws.Undo()
	if after, _ := a.doc.Bytes(); !bytes.Equal(after, originalA) {
		t.Fatal("one undo did not restore the design from before the turn")
	}
	b.ws.Undo()
	if b.doc.NodeCount() != 0 || b.ws.UndoDepth() != 0 {
		t.Fatal("one undo did not revert all of the turn's edits to the second design")
	}
}

func TestCreateDesignForAgentTurn(t *testing.T) {
	pen.TextMeasure = pen.EstimateMeasurer{}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	registered, _, err := projects.Register(nil, "Example", root)
	if err != nil {
		t.Fatal(err)
	}
	project := registered[0]
	writeSystemFixture(t, filepath.Join(root, ".pen"), "Romlin")

	h := &toolHost{}
	versions := recordVersions(h)
	h.openDesign = func(path string) (string, error) {
		f, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer f.Close()
		doc, err := pen.Parse(f, filepath.Dir(path))
		if err != nil {
			return "", err
		}
		h.registerSession("", path, newSession(doc))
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
	if filepath.Base(signIn) != "Sign in.pen" || filepath.Base(dashboard) != "Dashboard.pen" || filepath.Dir(signIn) != filepath.Join(canonicalDocumentPath(root), ".pen") {
		t.Fatalf("designs created at %s and %s", signIn, dashboard)
	}
	designs, err := projects.DiscoverDesigns(project)
	if err != nil || len(designs) != 3 {
		t.Fatalf("project designs %v (%v); want the system and both new designs", designs, err)
	}

	for _, path := range []string{signIn, dashboard} {
		s := h.sessions[path]
		if s == nil || s.doc.Library("Romlin") == nil || s.doc.Penpoc.DesignSystemAlias != "Romlin" {
			t.Fatalf("%s is not bound to the system", path)
		}
		for _, input := range []string{"doc.create('ref',{ref:'Romlin:button',x:10,y:10})", "doc.create('rectangle',{width:50,height:50})"} {
			payload, _ := json.Marshal(map[string]string{"filePath": path, "input": input})
			if _, err := h.callFrom(token, "execute", payload); err != nil {
				t.Fatal(err)
			}
		}
		if s.ws.UndoDepth() != 1 || s.doc.NodeCount() != 2 {
			t.Fatalf("%s: undo depth %d; want one step", path, s.ws.UndoDepth())
		}
		if got := versions[path]; len(got) != 1 || got[0].reason != history.BeforeAgent {
			t.Fatalf("%s: versions %+v", path, got)
		}
		s.ws.Undo()
		if s.doc.NodeCount() != 0 {
			t.Fatalf("%s: undo left agent edits", path)
		}
	}
	if touched := h.endTurn(token); len(touched) != 2 {
		t.Fatalf("touched %v", touched)
	}
}

func TestAgentPromptNamesDesignProjectAndSystem(t *testing.T) {
	system := &pen.DesignSystemContext{Title: "Romlin"}
	prompt, err := buildAgentPrompt("/work/app/.pen/home.pen", &projects.Project{Name: "App", Path: "/work/app"}, system, []agentMessage{{Role: "You", Text: "earlier"}}, "design a sign-in screen", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Current design: /work/app/.pen/home.pen", "Project: App (/work/app)", `Design system: "Romlin"`, "earlier", "design a sign-in screen"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q", want)
		}
	}
	if strings.Contains(prompt, `"children"`) {
		t.Error("prompt carries document JSON instead of leaving it to the tools")
	}
}

func TestAgentPromptCountsConversationInInputLimit(t *testing.T) {
	base, err := buildAgentPrompt("/p.pen", nil, nil, nil, "", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	request := strings.Repeat("x", agent.Limit-len(base))
	if exact, err := buildAgentPrompt("/p.pen", nil, nil, nil, request, nil, ""); err != nil || len(exact) != agent.Limit {
		t.Fatalf("exact input boundary: %d, %v", len(exact), err)
	}
	if _, err := buildAgentPrompt("/p.pen", nil, nil, nil, request+"x", nil, ""); err == nil {
		t.Fatal("accepted oversized prompt")
	}
}

// A window whose project had a turn running elsewhere is redrawn when that
// turn ends, so Send enables without a keystroke.
func TestSendEnablesWhenAnotherWindowsTurnEnds(t *testing.T) {
	h := &toolHost{}
	saved := appTools
	appTools = h
	t.Cleanup(func() { appTools = saved })

	project := projects.Project{Name: "P", Path: t.TempDir()}
	design := func(name string) *editorApp {
		path := filepath.Join(project.Path, ".pen", name+".pen")
		a := &editorApp{
			doc:  &harnessDocument{state: mygo.DocumentState{Name: name, Path: path}},
			sess: newSession(pen.NewDocument()),
			nav:  editorNavigation{current: &project, path: path},
		}
		a.agent.setProviders([]agent.Provider{{Name: "First · ACP"}}, nil)
		h.registerSession("", path, a.sess)
		return a
	}
	working, waiting := design("working"), design("waiting")
	redraws := 0
	waiting.sess.invalidateFn = func() { redraws++ }
	waiting.agent.prompt = "Make it blue"

	if waiting.sendBlocked() {
		t.Fatal("Send blocked with a prompt, an agent and no turn running")
	}
	if working.sendBlocked() == false {
		t.Fatal("Send enabled for an empty prompt")
	}

	token, err := h.beginTurn(&project, working.nav.path)
	if err != nil {
		t.Fatal(err)
	}
	working.agent.running, working.agent.turn = true, token
	if !waiting.sendBlocked() {
		t.Fatal("Send enabled while the project has a turn running")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	working.finishAgent(ctx, working.agent.conversation(), token, "Done", nil)
	if redraws == 0 {
		t.Fatal("the waiting window was not redrawn when the turn ended")
	}
	if waiting.sendBlocked() {
		t.Fatal("Send still blocked after the turn ended")
	}
}

func TestAgentPromptListsCanvasSelectionOnlyWhenPresent(t *testing.T) {
	without, err := buildAgentPrompt("/p.pen", nil, nil, nil, "tidy", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	layers := []selectedLayer{{path: "card-1/button/label", name: "Label", kind: "text"}}
	with, err := buildAgentPrompt("/p.pen", nil, nil, nil, "tidy", layers, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(without, "Canvas selection in") {
		t.Error("prompt without a selection mentions one")
	}
	if !strings.Contains(with, `"card-1/button/label"`) || !strings.Contains(with, `"Label"`) || !strings.Contains(with, "text") {
		t.Errorf("prompt lacks the selected layer:\n%s", with)
	}
	if got := summarizeLayers(append(layers, layers...)); got != "Label (text), Label (text)" {
		t.Errorf("summary=%q", got)
	}
	if got := summarizeLayers(append(layers, layers[0], layers[0])); !strings.HasSuffix(got, "+1 more") {
		t.Errorf("summary=%q", got)
	}
}
