package editor

// The agent asks before it acts beyond Blueline's own tools: file writes, shell
// commands and design deletion. The question is the latest item of the turn's
// transcript in the Agent panel of its window, and the turn waits for the
// answer. An allow for the turn is remembered here, never by the provider.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/applog"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// turnPermit is how one turn asks. Each turn takes its own, so what the person
// allows for the turn ends with it, although the conversation's token does not.
func (a *editorApp) turnPermit(update func(func()), token string) agent.Permit {
	allowed := agentchat.Allowance{}
	return func(ctx context.Context, request agent.Permission) (agent.Decision, error) {
		return a.askAgentPermission(ctx, update, token, allowed, request)
	}
}

// askAgentPermission shows the question in the panel and waits for the answer
// or the end of the turn. update runs a function on the UI thread; this runs on
// the turn's own goroutines, never on it.
func (a *editorApp) askAgentPermission(ctx context.Context, update func(func()), token string, allowed agentchat.Allowance, request agent.Permission) (agent.Decision, error) {
	slog.Debug("agent permission asked", "turn", token, "request", applog.JSON{V: request})
	perm := agentchat.NewQuestion(request, allowed, time.Now())
	update(func() {
		p := a.panel()
		switch {
		case p.closed || p.turnID != token || ctx.Err() != nil:
			perm.Decide(agent.Deny)
		case allowed.Covers(request):
			slog.Info("agent permission covered by the turn's allow", "turn", token, "kind", request.Kind, "title", request.Title)
			perm.Decide(agent.AllowOnce)
		default:
			p.turn.Ask(perm)
			body := firstLine(request.Detail)
			if body != "" {
				body = ": " + body
			}
			a.notifyAgent("The agent needs your OK", request.Title+body)
		}
	})
	select {
	case decision := <-perm.Reply():
		if err := ctx.Err(); err != nil {
			return agent.Deny, fmt.Errorf("permission request: %w", err)
		}
		slog.Debug("agent permission answered", "turn", token, "decision", decision)
		return decision, nil
	case <-ctx.Done():
		update(func() { a.panel().turn.Drop(perm) })
		return agent.Deny, fmt.Errorf("permission request: %w", ctx.Err())
	}
}

// firstLine is a request's detail where there is room for one line, marked when
// more follows.
func firstLine(detail string) string {
	line, _, more := strings.Cut(detail, "\n")
	if more {
		line += " …"
	}
	return line
}

// permissionCard asks the person the question. from names the sub-agent that
// asks, if one does.
func (p *agentPanel) permissionCard(colors agentPalette, perm *agentchat.Question, from string) {
	request := perm.Request
	answer := func(decision agent.Decision) func() {
		return func() { p.turn.Answer(perm, decision, time.Now()) }
	}
	ui.Column().Key("agent-permission").Style(s.Width(s.Fill), s.Padding(10, 12, 12), s.Gap(10), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.outline)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			components.Icon(lucide.Hand()).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(colors.warning))
			components.Text(request.Title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.MinWidth(0), s.Shrink(1))
			if from != "" {
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(func() {
					components.Icon(lucide.Bot()).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(colors.muted))
					components.Text(from).Style(s.FontSize(12), s.TextColor(colors.muted), s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…"))
				})
			}
			ui.Row().Style(s.Grow(1))
			components.Text("Needs you").Style(style12(colors.warning))
		})
		if request.Detail != "" {
			ui.Column().Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(6), s.Background(colors.raised)).Children(func() {
				components.Text(request.Detail).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.text), s.MinWidth(0))
			})
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			if request.ForTurn {
				components.Button("Allow for this turn", components.ButtonGhost).Label("Allow for this turn: "+request.Title).Style(s.Height(28), s.Padding(0, 8), s.TextColor(colors.secondary)).OnClick(answer(agent.AllowTurn))
			}
			ui.Row().Style(s.Grow(1))
			components.Button("Deny", components.ButtonGhost).Label("Deny: "+request.Title).Style(s.Height(28), s.Padding(0, 12), s.BorderWidth(1), s.BorderColor(colors.outline), s.TextColor(colors.text)).OnClick(answer(agent.Deny))
			components.Button("Allow", components.ButtonPrimary).Label("Allow: "+request.Title).Style(s.Height(28), s.Padding(0, 12)).OnClick(answer(agent.AllowOnce))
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
