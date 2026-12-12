package editor

// The agent asks before it acts beyond Blueline's own tools: file writes, shell
// commands and design deletion. The question is the latest item of the turn's
// transcript in the Agent panel of its window, and the turn waits for the
// answer. An allow for the turn is remembered here, never by the provider.

import (
	"blueline/internal/agent"
	"blueline/internal/applog"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

type agentPermission struct {
	request agent.Permission
	allowed turnAllowance // of the turn that asks
	asked   time.Time
	reply   chan agent.Decision // buffered; answered once
}

func newAgentPermission(request agent.Permission, allowed turnAllowance) *agentPermission {
	return &agentPermission{request: request, allowed: allowed, asked: time.Now(), reply: make(chan agent.Decision, 1)}
}

// turnAllowance is the kinds of action the person allowed for one turn. Only
// the UI thread uses it.
type turnAllowance map[actionKind]bool

// actionKind is a kind of action as the person was shown it.
type actionKind struct{ kind, title string }

func (t turnAllowance) allow(request agent.Permission) {
	if request.ForTurn {
		t[actionKind{request.Kind, request.Title}] = true
	}
}

func (t turnAllowance) covers(request agent.Permission) bool {
	return request.ForTurn && t[actionKind{request.Kind, request.Title}]
}

// turnPermit is how one turn asks. Each turn takes its own, so what the person
// allows for the turn ends with it, although the conversation's token does not.
func (a *editorApp) turnPermit(update func(func()), token string) agent.Permit {
	allowed := turnAllowance{}
	return func(ctx context.Context, request agent.Permission) (agent.Decision, error) {
		return a.askAgentPermission(ctx, update, token, allowed, request)
	}
}

// askAgentPermission shows the question in the panel and waits for the answer
// or the end of the turn. update runs a function on the UI thread; this runs on
// the turn's own goroutines, never on it.
func (a *editorApp) askAgentPermission(ctx context.Context, update func(func()), token string, allowed turnAllowance, request agent.Permission) (agent.Decision, error) {
	slog.Debug("agent permission asked", "turn", token, "request", applog.JSON{V: request})
	perm := newAgentPermission(request, allowed)
	update(func() {
		p := a.panel()
		switch {
		case p.closed || p.turn != token || ctx.Err() != nil:
			perm.reply <- agent.Deny
		case allowed.covers(request):
			slog.Info("agent permission covered by the turn's allow", "turn", token, "kind", request.Kind, "title", request.Title)
			perm.reply <- agent.AllowOnce
		default:
			p.pending = append(p.pending, perm)
			p.setAsking(request.CallID, true)
			body := firstLine(request.Detail)
			if body != "" {
				body = ": " + body
			}
			a.notifyAgent("The agent needs your OK", request.Title+body)
		}
	})
	select {
	case decision := <-perm.reply:
		if err := ctx.Err(); err != nil {
			return agent.Deny, fmt.Errorf("permission request: %w", err)
		}
		slog.Debug("agent permission answered", "turn", token, "decision", decision)
		return decision, nil
	case <-ctx.Done():
		update(func() { a.panel().dropPending(perm) })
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

// callStep is the index of the running turn's step for the call id, or -1.
func (p *agentPanel) callStep(id string) int {
	if id == "" {
		return -1
	}
	return slices.IndexFunc(p.live, func(s agentStep) bool { return s.call != nil && s.call.ID == id })
}

// setAsking marks the call that waits for an answer: it has not run yet, so the
// question stands in its place.
func (p *agentPanel) setAsking(callID string, asking bool) {
	if i := p.callStep(callID); i >= 0 {
		p.live[i].asking = asking
	}
}

func (p *agentPanel) dropPending(perm *agentPermission) bool {
	i := slices.Index(p.pending, perm)
	if i < 0 {
		return false
	}
	p.pending = slices.Delete(p.pending, i, i+1)
	p.setAsking(perm.request.CallID, false)
	return true
}

// answer resolves a question once; a stale click does nothing. An allow for
// the turn also lets through the questions of that kind already waiting.
func (p *agentPanel) answer(perm *agentPermission, decision agent.Decision) {
	if !p.dropPending(perm) {
		return
	}
	p.recordAnswer(perm, decision)
	perm.reply <- decision
	if decision != agent.AllowTurn {
		return
	}
	perm.allowed.allow(perm.request)
	for _, waiting := range slices.Clone(p.pending) {
		if waiting.allowed.covers(waiting.request) {
			p.dropPending(waiting)
			waiting.reply <- agent.AllowOnce
		}
	}
}

// recordAnswer leaves the answer in the turn's transcript, ahead of the call it
// lets run when that is one of the agent's own.
func (p *agentPanel) recordAnswer(perm *agentPermission, decision agent.Decision) {
	request := perm.request
	step := agentStep{permission: &agentPermissionTrace{Title: request.Title, Detail: request.Detail, Parent: request.Parent, Decision: decision, Took: time.Since(perm.asked)}}
	if i := p.callStep(request.CallID); i >= 0 && p.live[i].call.Parent == "" && !p.live[i].call.Subagent {
		p.live = slices.Insert(p.live, i, step)
		return
	}
	p.live = append(p.live, step)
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
	ui.Column().Key("agent-permission").Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			components.Icon(lucide.Hand()).Style(s.Width(14), s.Height(14), s.TextColor(colors.warning))
			components.Text(request.Title).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.MinWidth(0), s.Shrink(1))
			if request.Parent != "" {
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(func() {
					components.Icon(lucide.Bot()).Style(s.Width(12), s.Height(12), s.TextColor(colors.muted))
					components.Text(subagentLabel(p.live, request.Parent)).Style(s.FontSize(12), s.TextColor(colors.muted), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
				})
			}
			ui.Row().Style(s.Grow(1))
			components.Text("Needs you").Style(s.FontSize(13), s.TextColor(colors.warning), s.NoShrink(true), s.SingleLine(true))
		})
		timelineGuide(colors, 8, func() {
			if request.Detail != "" {
				ui.Column().Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(6), s.Background(colors.raised)).Children(func() {
					components.Text(request.Detail).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.text), s.MinWidth(0))
				})
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				if request.ForTurn {
					components.Button("Allow for this turn", components.ButtonGhost).Label("Allow for this turn: "+request.Title).Style(s.Height(28), s.Padding(0, 8), s.TextColor(colors.secondary)).OnClick(func() { p.answer(perm, agent.AllowTurn) })
				}
				ui.Row().Style(s.Grow(1))
				components.Button("Deny", components.ButtonGhost).Label("Deny: "+request.Title).Style(s.Height(28), s.Padding(0, 12), s.BorderWidth(1), s.BorderColor(colors.outline), s.TextColor(colors.text)).OnClick(func() { p.answer(perm, agent.Deny) })
				components.Button("Allow", components.ButtonPrimary).Label("Allow: "+request.Title).Style(s.Height(28), s.Padding(0, 12)).OnClick(func() { p.answer(perm, agent.AllowOnce) })
			})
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
