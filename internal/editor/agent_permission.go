package editor

// The agent asks before it acts beyond Blueline's own tools: file writes, shell
// commands and design deletion. The question is a card at the end of the
// turn's transcript in the Agent panel of its window, and the turn waits for
// the answer.

import (
	"blueline/internal/agent"
	"blueline/internal/applog"
	"context"
	"fmt"
	"log/slog"
	"math"
	"slices"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type agentPermission struct {
	request agent.Permission
	reply   chan agent.Decision // buffered; answered once
}

// askAgentPermission shows the question in the panel and waits for the answer
// or the end of the turn. update runs a function on the UI thread; this runs on
// the turn's own goroutines, never on it.
func (a *editorApp) askAgentPermission(ctx context.Context, update func(func()), token string, request agent.Permission) (agent.Decision, error) {
	slog.Debug("agent permission asked", "turn", token, "request", applog.JSON{V: request})
	perm := &agentPermission{request: request, reply: make(chan agent.Decision, 1)}
	update(func() { //nolint:contextcheck // runs on the UI thread; the turn's ctx cannot cross
		p := a.panel()
		if p.closed || p.turn != token {
			perm.reply <- agent.Deny
			return
		}
		p.pending = append(p.pending, perm)
		// Bring the card into view, even if the transcript was scrolled back.
		p.conversation().scroll.Y = math.MaxFloat32
		a.notifyAgent("The agent needs your OK", request.Title)
	})
	select {
	case decision := <-perm.reply:
		slog.Debug("agent permission answered", "turn", token, "decision", decision)
		return decision, nil
	case <-ctx.Done():
		update(func() { a.panel().dropPending(perm) })
		return agent.Deny, fmt.Errorf("permission request: %w", ctx.Err())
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

func (a *editorApp) agentPermissionCard(c *ui.Context, colors agentPalette) {
	p := a.panel()
	if len(p.pending) == 0 {
		return
	}
	perm := p.pending[0]
	request := perm.request
	ui.Column(c.Key("agent-permission")).FillWidth().Padding(12).Radius(10).Border(1, colors.outline).Background(colors.raised).Gap(12).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Size(6, 6).Radius(3).Background(colors.warning)
			components.Text(c, "Needs your OK").FontSize(11).FontWeight(600).TextColor(colors.warning)
			if request.Parent != "" {
				ui.Spacer(c).Grow(1)
				components.Icon(c, lucide.Bot()).Size(12, 12).TextColor(colors.muted)
				components.Text(c, p.subagentLabel(request.Parent)).FontSize(12).TextColor(colors.secondary).SingleLine()
			}
		})
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			components.Text(c, request.Title).Wrap().FontSize(13).FontWeight(600).TextColor(colors.text)
			if request.Detail != "" {
				components.Text(c, request.Detail).Font(monoFont).Wrap().FontSize(12).TextColor(colors.secondary)
			}
		})
		ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			components.Button(c, "Allow once", components.ButtonPrimary).Label("Allow once: "+request.Title).Height(28).Padding(0, 12).FontWeight(600).Background(colors.primary).Border(1, colors.primary).TextColor(colors.onPrimary).OnClick(func() { p.answer(perm, agent.AllowOnce) })
			components.Button(c, "Deny", components.ButtonGhost).Label("Deny: "+request.Title).Height(28).Padding(0, 12).TextColor(colors.secondary).OnClick(func() { p.answer(perm, agent.Deny) })
			ui.Spacer(c).Grow(1)
			if request.CanAlways {
				components.Button(c, "Allow for this turn", components.ButtonGhost).Label("Always allow for this turn: "+request.Title).Height(28).Padding(0, 8).TextColor(colors.secondary).OnClick(func() { p.answer(perm, agent.AllowAlways) })
			}
		})
		note := ""
		switch waiting := len(p.pending) - 1; {
		case waiting > 1:
			note = fmt.Sprintf("%d more requests waiting", waiting)
		case waiting == 1:
			note = "1 more request waiting"
		case request.Parent != "" && p.otherSubagentsRunning(request.Parent):
			note = "The other sub-agents keep working while this waits."
		}
		if note != "" {
			ui.Row(c).FillWidth().Padding(8, 0, 0).Border(1, colors.line).BorderWidth(1, 0, 0, 0).Children(func() {
				components.Text(c, note).FontSize(12).TextColor(colors.muted)
			})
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
		return agent.Deny, fmt.Errorf("show permission dialog: %w", err)
	}
	if result.Button != 0 {
		return agent.Deny, nil
	}
	return agent.AllowOnce, nil
}
