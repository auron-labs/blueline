package editor

import (
	"blueline/internal/agentchat"
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/toolhost"
	"context"
	"path/filepath"
	"testing"
)

// Two turns run at once. Stopping one reports it as stopped and leaves the
// other running to a normal finish.
func TestStoppingOneProjectsAgentLeavesTheOtherRunning(t *testing.T) {
	h := newTestHost(nil)
	saved := appTools
	appTools = h
	defer func() { appTools = saved }()
	one := projects.Project{Name: "One", Path: t.TempDir()}
	two := projects.Project{Name: "Two", Path: t.TempDir()}

	type run struct {
		app    *editorApp
		panel  *agentConversation
		token  string
		ctx    context.Context //nolint:containedctx // the test drives the turn's ctx directly
		cancel context.CancelFunc
	}
	start := func(project projects.Project) *run {
		token, _, err := h.StartTurn(context.Background(), toolhost.TurnStart{Project: &project, Design: filepath.Join(project.Path, ".blueline", "a.ble"), Request: "tidy"})
		if err != nil {
			t.Fatal(err)
		}
		r := &run{app: &editorApp{cv: newCanvas(ble.NewDocument())}, token: token}
		r.panel = r.app.agent.conversation()
		r.ctx, r.cancel = context.WithCancel(context.Background())
		r.app.agent.running, r.app.agent.turnID, r.app.agent.cancel = true, token, r.cancel
		return r
	}
	a, b := start(one), start(two)
	defer a.cancel()
	defer b.cancel()

	a.app.agent.cancel() // the Stop button
	a.app.finishAgent(a.ctx, a.panel, a.token, "Made the home screen", nil)
	if m := a.panel.Messages[0]; m.Ended != agentchat.Stopped || m.Text != "" {
		t.Fatalf("stopped agent reported %+v", m)
	}
	if !h.ProjectBusy(&two, "") || h.ProjectBusy(&one, "") {
		t.Fatal("stopping project One changed project Two's turn")
	}
	if b.ctx.Err() != nil || len(b.panel.Messages) != 0 || !b.app.agent.running {
		t.Fatal("project Two's agent was affected")
	}

	// Project Two's agent still finishes normally.
	b.app.finishAgent(context.Background(), b.panel, b.token, "Made the profile screen", nil)
	if text := b.panel.Messages[0].Text; text != "Made the profile screen" {
		t.Fatalf("running agent reported %q", text)
	}
}
