package editor

// The agent asks before it acts beyond Blueline's own tools: file writes, shell
// commands and design deletion. The question is a card at the end of the
// turn's transcript in the Agent panel of its window, and the turn waits for
// the answer.

import (
	"blueline/internal/agent"
	"context"
	"math"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
)

type agentPermission struct {
	request agent.Permission
	reply   chan agent.Decision // buffered; answered once
}

// askAgentPermission shows the question in the panel and waits for the answer
// or the end of the turn. update runs a function on the UI thread; this runs on
// the turn's own goroutines, never on it.
func (a *editorApp) askAgentPermission(ctx context.Context, update func(func()), token string, request agent.Permission) (agent.Decision, error) {
	perm := &agentPermission{request: request, reply: make(chan agent.Decision, 1)}
	update(func() {
		p := a.panel()
		if p.closed || p.turn != token {
			perm.reply <- agent.Deny
			return
		}
		p.pending = append(p.pending, perm)
		// Bring the card into view, even if the transcript was scrolled back.
		p.conversation().scroll.Y = math.MaxFloat32
		p.notifyAgent("The agent needs your OK", request.Title)
	})
	select {
	case decision := <-perm.reply:
		return decision, nil
	case <-ctx.Done():
		update(func() { a.panel().dropPending(perm) })
		return agent.Deny, ctx.Err()
	}
}

func (p *agentPanel) dropPending(perm *agentPermission) bool {
	i := slices.Index(p.pending, perm)
	if i < 0 {
		return false
	}
	p.pending = slices.Delete(p.pending, i, i+1)
	return true
}

// answer resolves a question once; a stale click does nothing.
func (p *agentPanel) answer(perm *agentPermission, decision agent.Decision) {
	if p.dropPending(perm) {
		perm.reply <- decision
	}
}

func (a *editorApp) agentPermissionCard(c *ui.Context, colors chromePalette) {
	p := a.panel()
	if len(p.pending) == 0 {
		return
	}
	perm := p.pending[0]
	request := perm.request
	ui.Column(c.Key("agent-permission")).FillWidth().Padding(12).Radius(10).Border(1, colors.accent).Background(colors.raised).Gap(8).Children(func() {
		components.Text(c, "The agent needs your OK").FontSize(12).TextColor(colors.accent)
		components.Text(c, request.Title).Wrap().FontSize(14).Bold()
		if request.Detail != "" {
			components.Text(c, request.Detail).Wrap().FontSize(12).TextColor(colors.muted)
		}
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			components.Button(c, "Allow once", components.ButtonPrimary).Label("Allow once: " + request.Title).Height(28).OnClick(func() { p.answer(perm, agent.AllowOnce) })
			components.Button(c, "Deny", components.ButtonSecondary).Label("Deny: " + request.Title).Height(28).OnClick(func() { p.answer(perm, agent.Deny) })
		})
		if request.CanAlways {
			components.Button(c, "Always allow for this turn", components.ButtonSecondary).Label("Always allow for this turn: " + request.Title).FillWidth().Height(28).OnClick(func() { p.answer(perm, agent.AllowAlways) })
		}
		if len(p.pending) > 1 {
			components.Text(c, "More requests are waiting.").FontSize(11).TextColor(colors.muted)
		}
	})
}

// askInDialog asks for agents that run outside the Agent panel, such as a
// terminal agent connected through `blueline-cli mcp`: they have no turn to show a
// card in, so a dialog over the focused editor window asks instead.
func askInDialog(request agent.Permission) (agent.Decision, error) {
	result, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent: mygo.FocusedWindow(), Type: mygo.MessageWarning, Title: "Blueline",
		Message: request.Title + "?", Detail: request.Detail + "\n\nAn agent connected to Blueline asked for this.",
		Buttons: []string{"Allow", "Deny"}, DefaultButton: 1, CancelButton: 1, DestructiveButtons: []int{0},
	})
	if err != nil {
		return agent.Deny, err
	}
	if result.Button != 0 {
		return agent.Deny, nil
	}
	return agent.AllowOnce, nil
}
