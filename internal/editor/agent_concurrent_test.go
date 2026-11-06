package editor

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"penpoc/internal/history"
	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

// scopedProject is a project root with its open design sessions registered.
type scopedProject struct {
	project projects.Project
	designs []string
}

func newScopedProject(t *testing.T, h *toolHost, name string, designs ...string) scopedProject {
	t.Helper()
	root := t.TempDir()
	sp := scopedProject{project: projects.Project{Name: name, Path: root}}
	for _, design := range designs {
		path := filepath.Join(root, ".pen", design+".pen")
		h.registerSession("", path, newSession(pen.NewDocument()))
		sp.designs = append(sp.designs, path)
	}
	return sp
}

func addRectangle(h *toolHost, token, path string) error {
	payload, _ := json.Marshal(map[string]string{"filePath": path, "input": "doc.create('rectangle',{width:10,height:10})"})
	_, err := h.callFrom(token, "execute", payload)
	return err
}

func TestAgentTurnsSeeAndReachOnlyTheirOwnProject(t *testing.T) {
	pen.TextMeasure = pen.EstimateMeasurer{}
	h := &toolHost{}
	h.recordVersion = func(string, []byte, history.Reason) {}
	one := newScopedProject(t, h, "One", "home", "settings")
	two := newScopedProject(t, h, "Two", "profile")
	alone := filepath.Join(t.TempDir(), "loose.pen")
	h.registerSession("", alone, newSession(pen.NewDocument()))

	tokenOne, err := h.beginTurn(&one.project, one.designs[0])
	if err != nil {
		t.Fatal(err)
	}
	tokenTwo, err := h.beginTurn(&two.project, two.designs[0])
	if err != nil {
		t.Fatal(err)
	}
	tokenLoose, err := h.beginTurn(nil, alone)
	if err != nil {
		t.Fatal(err)
	}

	listed := func(token string) []string {
		t.Helper()
		out, err := h.callFrom(token, "get_app_state", nil)
		if err != nil {
			t.Fatal(err)
		}
		var paths []string
		for _, doc := range out.(map[string]any)["documents"].([]map[string]any) {
			paths = append(paths, doc["filePath"].(string))
		}
		return paths
	}
	if got := listed(tokenOne); len(got) != 2 || !strings.HasPrefix(got[0], one.project.Path) || !strings.HasPrefix(got[1], one.project.Path) {
		t.Errorf("project one sees %v", got)
	}
	if got := listed(tokenTwo); len(got) != 1 || got[0] != two.designs[0] {
		t.Errorf("project two sees %v", got)
	}
	if got := listed(tokenLoose); len(got) != 1 || got[0] != alone {
		t.Errorf("a design outside any project sees %v", got)
	}
	if got := listed(""); len(got) != 4 {
		t.Errorf("an external client sees %v; want every open design", got)
	}

	// Designs in other projects are rejected by every tool that takes a filePath.
	for _, name := range []string{"execute", "get_style", "get_screenshot", "save", "open_design", "rename_design", "check_design"} {
		payload, _ := json.Marshal(map[string]string{"filePath": two.designs[0], "input": "1", "name": "x", "style": "document"})
		if _, err := h.callFrom(tokenOne, name, payload); err == nil || !strings.Contains(err.Error(), "outside this agent's scope") {
			t.Errorf("%s on another project's design: %v", name, err)
		}
	}
	// Paths that merely resemble the project, or leave its .pen folder, are outside it too.
	for _, path := range []string{
		filepath.Join(one.project.Path, "home.pen"),
		filepath.Join(one.project.Path, ".pen", "..", "..", "x", ".pen", "home.pen"),
		one.project.Path + "-copy/.pen/home.pen",
		alone,
	} {
		if err := addRectangle(h, tokenOne, path); err == nil || !strings.Contains(err.Error(), "outside this agent's scope") {
			t.Errorf("execute on %s: %v", path, err)
		}
	}
	if err := addRectangle(h, tokenLoose, one.designs[0]); err == nil || !strings.Contains(err.Error(), "outside this agent's scope") {
		t.Errorf("a loose design's turn reached a project design: %v", err)
	}

	// Designs in the turn's own project work, including by default when only one is in scope.
	if err := addRectangle(h, tokenOne, one.designs[1]); err != nil {
		t.Fatal(err)
	}
	payload := json.RawMessage(`{"input":"doc.create('rectangle',{width:5,height:5})"}`)
	if _, err := h.callFrom(tokenTwo, "execute", payload); err != nil {
		t.Errorf("default design for project two: %v", err)
	}
	if _, err := h.callFrom(tokenOne, "execute", payload); err == nil || !strings.Contains(err.Error(), "filePath required: 2 documents open") {
		t.Errorf("ambiguous default in project one: %v", err)
	}
	if h.sessions[two.designs[0]].doc.NodeCount() != 1 || h.sessions[alone].doc.NodeCount() != 0 || h.sessions[one.designs[0]].doc.NodeCount() != 0 {
		t.Error("an edit landed in the wrong design")
	}
	// An external client keeps reaching any open design.
	if err := addRectangle(h, "", alone); err != nil {
		t.Errorf("external client: %v", err)
	}
}

func TestOneAgentTurnPerProject(t *testing.T) {
	h := &toolHost{}
	one := newScopedProject(t, h, "One", "home")
	two := newScopedProject(t, h, "Two", "profile")
	alone := filepath.Join(t.TempDir(), "loose.pen")

	token, err := h.beginTurn(&one.project, one.designs[0])
	if err != nil {
		t.Fatal(err)
	}
	if !h.projectBusy(&one.project, one.designs[0]) || h.projectBusy(&two.project, two.designs[0]) {
		t.Fatal("busy state is not per project")
	}
	// The same project is refused, however the second window reaches it.
	for _, design := range []string{one.designs[0], "other-window.pen"} {
		if _, err := h.beginTurn(&one.project, design); err == nil || !strings.Contains(err.Error(), "already working in project One") {
			t.Errorf("second turn in project One from %s: %v", design, err)
		}
	}
	if _, err := h.beginTurn(&two.project, two.designs[0]); err != nil {
		t.Errorf("another project was refused: %v", err)
	}
	if _, err := h.beginTurn(nil, alone); err != nil {
		t.Errorf("a loose design was refused: %v", err)
	}
	if _, err := h.beginTurn(nil, alone); err == nil {
		t.Error("two turns on one loose design")
	}
	h.endTurn(token)
	if _, err := h.beginTurn(&one.project, one.designs[0]); err != nil {
		t.Errorf("project One stayed busy after its turn ended: %v", err)
	}
}

// Two turns run at once. Stopping one reports it as stopped and leaves the
// other running to a normal finish; each keeps its own undo step.
func TestStoppingOneProjectsAgentLeavesTheOtherRunning(t *testing.T) {
	pen.TextMeasure = pen.EstimateMeasurer{}
	h := &toolHost{}
	h.recordVersion = func(string, []byte, history.Reason) {}
	saved := appTools
	appTools = h
	defer func() { appTools = saved }()
	one := newScopedProject(t, h, "One", "home")
	two := newScopedProject(t, h, "Two", "profile")

	type run struct {
		app    *editorApp
		panel  *agentConversation
		token  string
		ctx    context.Context
		cancel context.CancelFunc
		done   chan struct{}
		step   chan struct{}
	}
	start := func(sp scopedProject) *run {
		token, err := h.beginTurn(&sp.project, sp.designs[0])
		if err != nil {
			t.Fatal(err)
		}
		r := &run{app: &editorApp{sess: newSession(pen.NewDocument())}, token: token, done: make(chan struct{}), step: make(chan struct{})}
		r.panel = r.app.agent.conversation()
		r.ctx, r.cancel = context.WithCancel(context.Background())
		r.app.agent.running, r.app.agent.turn, r.app.agent.cancel = true, token, r.cancel
		return r
	}
	a, b := start(one), start(two)
	defer a.cancel()
	defer b.cancel()

	// Each fake agent edits its design until stopped, from its own goroutine.
	var wg sync.WaitGroup
	var mu sync.Mutex // the app thread serializes tool calls in the real host
	for _, r := range []*run{a, b} {
		sp := map[*run]scopedProject{a: one, b: two}[r]
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-r.ctx.Done():
					close(r.done)
					return
				case <-r.step:
					mu.Lock()
					err := addRectangle(h, r.token, sp.designs[0])
					mu.Unlock()
					if err != nil {
						t.Error(err)
					}
				}
			}
		}()
	}
	a.step <- struct{}{}
	b.step <- struct{}{}

	a.app.agent.cancel() // the Stop button
	<-a.done
	mu.Lock()
	a.app.finishAgent(a.ctx, a.panel, a.token, "Made the home screen", nil)
	mu.Unlock()
	if text := a.panel.messages[0].Text; !strings.HasPrefix(text, "Stopped before finishing.") || strings.Contains(text, "Made the home screen") || !strings.Contains(text, "Changed home.pen") {
		t.Fatalf("stopped agent reported %q", text)
	}
	if !h.projectBusy(&two.project, "") || h.projectBusy(&one.project, "") {
		t.Fatal("stopping project One changed project Two's turn")
	}
	if b.ctx.Err() != nil || len(b.panel.messages) != 0 || !b.app.agent.running {
		t.Fatal("project Two's agent was affected")
	}

	// Project Two's agent keeps working, and still finishes normally.
	b.step <- struct{}{}
	b.cancel()
	<-b.done
	wg.Wait()
	b.app.agent.running = true
	mu.Lock()
	b.app.finishAgent(context.Background(), b.panel, b.token, "Made the profile screen", nil)
	mu.Unlock()
	if text := b.panel.messages[0].Text; !strings.HasPrefix(text, "Made the profile screen") || !strings.Contains(text, "Changed profile.pen") {
		t.Fatalf("running agent reported %q", text)
	}
	if h.sessions[one.designs[0]].doc.NodeCount() != 1 || h.sessions[two.designs[0]].doc.NodeCount() != 2 {
		t.Error("edits crossed projects")
	}
	if depth := h.sessions[one.designs[0]].ws.UndoDepth(); depth != 1 {
		t.Errorf("project One undo depth %d; the stopped turn's edits should be one undo step", depth)
	}
	if len(h.turns) != 0 {
		t.Error("turns left behind")
	}
}
