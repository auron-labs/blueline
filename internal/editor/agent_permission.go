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

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
		p.conversation().scrollState().ScrollTo(0, math.MaxFloat32)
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
		p.live = append(p.live, agentStep{permission: &agentPermissionTrace{Title: perm.request.Title, Detail: perm.request.Detail, Parent: perm.request.Parent, Decision: decision}})
		perm.reply <- decision
	}
}

func (a *editorApp) agentPermissionCard(colors agentPalette) {
	p := a.panel()
	next := func() *agentPermission {
		if len(p.pending) == 0 {
			return nil
		}
		return p.pending[0]
	}
	ui.DynamicOn(live(next), func(perm *agentPermission) {
		if perm != nil {
			a.permissionCard(colors, perm)
		}
	})
}

func (a *editorApp) permissionCard(colors agentPalette, perm *agentPermission) {
	p := a.panel()
	request := perm.request
	ui.Column().Key("agent-permission").Style(s.Width(s.Fill), s.Padding(12), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.outline), s.Background(colors.raised), s.Gap(12)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(colors.warning))
			components.Text("Needs your OK").Style(s.FontSize(11), s.FontWeight(600), s.TextColor(colors.warning))
			if request.Parent != "" {
				ui.Spacer().Style(s.Grow(1))
				components.Icon(lucide.Bot()).Style(s.Width(12), s.Height(12), s.TextColor(colors.muted))
				components.Text(subagentLabel(p.live, request.Parent)).Style(s.FontSize(12), s.TextColor(colors.secondary), s.SingleLine(true))
			}
		})
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			components.Text(request.Title).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(colors.text))
			if request.Detail != "" {
				components.Text(request.Detail).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.secondary))
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
			components.Button("Allow once", components.ButtonPrimary).Label("Allow once: "+request.Title).Style(s.Height(28), s.Padding(0, 12), s.FontWeight(600), s.Background(colors.primary), s.BorderWidth(1), s.BorderColor(colors.primary), s.TextColor(colors.onPrimary)).OnClick(func() { p.answer(perm, agent.AllowOnce) })
			components.Button("Deny", components.ButtonGhost).Label("Deny: "+request.Title).Style(s.Height(28), s.Padding(0, 12), s.TextColor(colors.secondary)).OnClick(func() { p.answer(perm, agent.Deny) })
			ui.Spacer().Style(s.Grow(1))
			if request.CanAlways {
				components.Button("Allow for this turn", components.ButtonGhost).Label("Always allow for this turn: "+request.Title).Style(s.Height(28), s.Padding(0, 8), s.TextColor(colors.secondary)).OnClick(func() { p.answer(perm, agent.AllowAlways) })
			}
		})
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
