package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/projects"
	"blueline/internal/session"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

type scopedProject struct {
	project projects.Project
	designs []string
}

func newScopedProject(t *testing.T, h *Host, name string, designs ...string) scopedProject {
	t.Helper()
	root := t.TempDir()
	sp := scopedProject{project: projects.Project{Name: name, Path: root}}
	for _, design := range designs {
		path := filepath.Join(root, ".blueline", design+".ble")
		h.RegisterSession("", path, session.New(ble.NewDocument()))
		sp.designs = append(sp.designs, path)
	}
	return sp
}

func addRectangle(h *Host, token, path string) error {
	payload, _ := json.Marshal(map[string]string{"filePath": path, "input": "doc.create('rectangle',{width:10,height:10})"})
	_, err := h.callFrom(token, "execute", payload)
	return err
}

func TestAgentTurnsSeeAndReachOnlyTheirOwnProject(t *testing.T) {
	h := newTestHost(nil)
	testEnv(h).record = func(string, []byte, history.Reason) {}
	one := newScopedProject(t, h, "One", "home", "settings")
	two := newScopedProject(t, h, "Two", "profile")
	alone := filepath.Join(t.TempDir(), "loose.ble")
	h.RegisterSession("", alone, session.New(ble.NewDocument()))

	tokenOne, err := h.beginTurnAs("", &one.project, one.designs[0])
	if err != nil {
		t.Fatal(err)
	}
	tokenTwo, err := h.beginTurnAs("", &two.project, two.designs[0])
	if err != nil {
		t.Fatal(err)
	}
	tokenLoose, err := h.beginTurnAs("", nil, alone)
	if err != nil {
		t.Fatal(err)
	}

	listed := func(token string) []string {
		t.Helper()
		out, err := h.callFrom(token, "get_app_state", nil)
		if err != nil {
			t.Fatal(err)
		}
		docs := out.(map[string]any)["documents"].([]map[string]any)
		paths := make([]string, 0, len(docs))
		for _, doc := range docs {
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
	// Paths that merely resemble the project, or leave its .blueline folder, are outside it too.
	for _, path := range []string{
		filepath.Join(one.project.Path, "home.ble"),
		filepath.Join(one.project.Path, ".blueline", "..", "..", "x", ".blueline", "home.ble"),
		one.project.Path + "-copy/.blueline/home.ble",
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
	if h.sessions[two.designs[0]].Doc.NodeCount() != 1 || h.sessions[alone].Doc.NodeCount() != 0 || h.sessions[one.designs[0]].Doc.NodeCount() != 0 {
		t.Error("an edit landed in the wrong design")
	}
	// An external client keeps reaching any open design.
	if err := addRectangle(h, "", alone); err != nil {
		t.Errorf("external client: %v", err)
	}
}

func TestOneAgentTurnPerProject(t *testing.T) {
	h := newTestHost(nil)
	one := newScopedProject(t, h, "One", "home")
	two := newScopedProject(t, h, "Two", "profile")
	alone := filepath.Join(t.TempDir(), "loose.ble")

	token, err := h.beginTurnAs("", &one.project, one.designs[0])
	if err != nil {
		t.Fatal(err)
	}
	if !h.ProjectBusy(&one.project, one.designs[0]) || h.ProjectBusy(&two.project, two.designs[0]) {
		t.Fatal("busy state is not per project")
	}
	// The same project is refused, however the second window reaches it.
	for _, design := range []string{one.designs[0], "other-window.ble"} {
		if _, err := h.beginTurnAs("", &one.project, design); err == nil || !strings.Contains(err.Error(), "already working in project One") {
			t.Errorf("second turn in project One from %s: %v", design, err)
		}
	}
	if _, err := h.beginTurnAs("", &two.project, two.designs[0]); err != nil {
		t.Errorf("another project was refused: %v", err)
	}
	if _, err := h.beginTurnAs("", nil, alone); err != nil {
		t.Errorf("a loose design was refused: %v", err)
	}
	if _, err := h.beginTurnAs("", nil, alone); err == nil {
		t.Error("two turns on one loose design")
	}
	h.EndTurn(token)
	if _, err := h.beginTurnAs("", &one.project, one.designs[0]); err != nil {
		t.Errorf("project One stayed busy after its turn ended: %v", err)
	}
}

// Two turns run at once. Ending one leaves the other running, and each keeps
// its own undo step.
func TestEndingOneProjectsTurnLeavesTheOtherRunning(t *testing.T) {
	h := newTestHost(nil)
	testEnv(h).record = func(string, []byte, history.Reason) {}
	one := newScopedProject(t, h, "One", "home")
	two := newScopedProject(t, h, "Two", "profile")
	start := func(sp scopedProject) string {
		token, _, err := h.StartTurn(context.Background(), TurnStart{Project: &sp.project, Design: sp.designs[0], Request: "tidy"})
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	a, b := start(one), start(two)
	for _, edit := range []struct {
		token string
		sp    scopedProject
	}{{a, one}, {b, two}, {b, two}} {
		if err := addRectangle(h, edit.token, edit.sp.designs[0]); err != nil {
			t.Fatal(err)
		}
	}

	if touched := h.EndTurn(a); len(touched) != 1 {
		t.Fatalf("ended turn touched %v", touched)
	}
	if !h.ProjectBusy(&two.project, "") || h.ProjectBusy(&one.project, "") {
		t.Fatal("ending project One's turn changed project Two's")
	}
	if err := addRectangle(h, b, two.designs[0]); err != nil {
		t.Fatalf("the other turn stopped working: %v", err)
	}
	if err := addRectangle(h, a, one.designs[0]); err == nil {
		t.Fatal("an ended turn's call ran")
	}
	h.EndTurn(b)
	if h.sessions[one.designs[0]].Doc.NodeCount() != 1 || h.sessions[two.designs[0]].Doc.NodeCount() != 3 {
		t.Error("edits crossed projects")
	}
	if depth := h.sessions[one.designs[0]].WS.UndoDepth(); depth != 1 {
		t.Errorf("project One undo depth %d; the turn's edits should be one undo step", depth)
	}
	if depth := h.sessions[two.designs[0]].WS.UndoDepth(); depth != 1 {
		t.Errorf("project Two undo depth %d; the turn's edits should be one undo step", depth)
	}
	if len(h.turns) != 0 {
		t.Error("turns left behind")
	}
}
