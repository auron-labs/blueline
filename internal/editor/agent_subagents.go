package editor

// The sub-agents the agent started during a turn, shown together where it
// started them: a lane each with its state, latest step, step count and
// elapsed time, opening to the brief it was given and its calls.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/textfmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/components/chat"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// inside is the indices of the calls the sub-agent whose call is at index i made.
func (t *turnSteps) inside(i int) []int {
	id := t.steps[i].Call.ID
	var calls []int
	for at := range t.steps {
		if call := t.steps[at].Call; call != nil && call.Parent == id {
			calls = append(calls, at)
		}
	}
	return calls
}

// subagentLabel is the task of the sub-agent call id among a turn's steps.
func subagentLabel(steps []agentchat.Step, id string) string {
	for _, step := range steps {
		if step.Call != nil && step.Call.ID == id {
			return step.Call.Label()
		}
	}
	return ""
}

// waitingOn is the sub-agent's first unanswered request, or nil.
func (p *agentPanel) waitingOn(id string) *agentchat.Question {
	for _, perm := range p.turn.Pending {
		if perm.Request.Parent == id {
			return perm
		}
	}
	return nil
}

type laneState int

const (
	laneRunning laneState = iota
	laneWaiting           // for the person to answer a request
	laneDone
	laneFailed
	laneStopped // the turn ended first
)

// laneState is how the sub-agent call stands in a turn that is running or not.
func (p *agentPanel) laneState(call *agent.Call, running bool) laneState {
	switch {
	case call.Status == agent.ToolDone:
		return laneDone
	case call.Status == agent.ToolFailed:
		return laneFailed
	case !running:
		return laneStopped
	case p.waitingOn(call.ID) != nil:
		return laneWaiting
	}
	return laneRunning
}

// requestedAction is what a request asks to do and what to, as "edit
// App.lib.ble", or empty when it does not say both. A request of no known kind
// of action may run anything, whatever its Kind claims.
func requestedAction(request agent.Permission) string {
	if !request.ForTurn || request.Detail == "" {
		return ""
	}
	target, _, more := strings.Cut(request.Detail, "\n")
	var action string
	switch request.Kind {
	case "edit", "delete", "read", "move":
		action = request.Kind + " " + filepath.Base(target)
	case "execute":
		action = "run " + target
	default:
		return ""
	}
	if more {
		action += " …"
	}
	return action
}

// waitingFor names what a sub-agent waits for permission to do.
func waitingFor(request agent.Permission) string {
	if action := requestedAction(request); action != "" {
		return "Waiting for permission to " + action
	}
	return "Waiting for permission: " + request.Title
}

// lane is one sub-agent as its card shows it.
type lane struct {
	step    agentchat.Step
	state   laneState
	waiting *agentchat.Question // what it waits on, when it does
	calls   []chat.Activity
	latest  string // its latest call
	opened  *chat.ActivityState
}

func (t *turnSteps) lane(i int) lane {
	step := t.steps[i]
	l := lane{step: step, state: t.p.laneState(step.Call, t.running()), opened: t.view.activity(t.keys[i], false)}
	if l.state == laneWaiting {
		l.waiting = t.p.waitingOn(step.Call.ID)
	}
	for _, at := range t.inside(i) {
		l.calls = append(l.calls, t.callRow(at, t.steps[at].Call.Status == agent.ToolFailed))
		l.latest = t.steps[at].Call.Label()
	}
	return l
}

// subagents is the card of a turn's sub-agents: how many stand where, then
// their lanes in the order they were started.
func (t *turnSteps) subagents(started []int) chat.View {
	var states [laneStopped + 1]int
	lanes := make([]lane, len(started))
	for i, at := range started {
		lanes[i] = t.lane(at)
		states[lanes[i].state]++
	}
	colors, chrome := t.colors, palette
	return func() {
		ui.Column().Style(s.Width(s.Fill), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.outline)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
				components.Icon(lucide.GitFork()).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
				components.Text(textfmt.Count(len(lanes), "sub-agent", "sub-agents")).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
				ui.Row().Style(s.Grow(1))
				tally := func(n int, label string, tint s.Color) {
					if n > 0 {
						components.Text(label).Style(style12(tint))
					}
				}
				number := func(state laneState, word string) string { return textfmt.Count(states[state], word, word) }
				tally(states[laneRunning], number(laneRunning, "running"), chrome.accentText)
				tally(states[laneWaiting], needsYou(states[laneWaiting]), colors.warning)
				tally(states[laneDone], number(laneDone, "done"), colors.muted)
				tally(states[laneFailed], number(laneFailed, "failed"), chrome.danger)
				tally(states[laneStopped], number(laneStopped, "stopped"), colors.muted)
			})
			for _, l := range lanes {
				t.agentLane(l)
			}
		})
	}
}

// agentLane is one sub-agent: a finished one on one line, another with its
// latest step under it. A lane with a brief or calls opens to them.
func (t *turnSteps) agentLane(l lane) {
	call, colors, chrome := l.step.Call, t.colors, palette
	icon := func(svg func() *ui.SVG, tint s.Color) func() {
		return func() {
			components.Icon(svg).Style(s.Width(14), s.Height(14), s.NoShrink(true), s.TextColor(tint))
		}
	}
	mark, word, wordTint := func() { agentSpinner("Running", 14) }, "Running", chrome.accentText
	nameTint, latest := colors.text, l.latest
	elapsed := func() string { return "" }
	switch l.state {
	case laneRunning:
		elapsed = runningTime(t.clock, l.step.Started)
	case laneWaiting:
		mark, word, wordTint = icon(lucide.Hand, colors.warning), "Needs you", colors.warning
		elapsed, latest = runningTime(t.clock, l.step.Started), waitingFor(l.waiting.Request)
	case laneDone:
		mark, word, wordTint = icon(lucide.Check, colors.muted), "Done", colors.muted
		nameTint, latest = colors.secondary, ""
	case laneFailed:
		mark, word, wordTint = icon(lucide.CircleX, chrome.danger), "Failed", chrome.danger
		latest, _, _ = strings.Cut(call.Error, "\n")
	case laneStopped:
		mark, word, wordTint = icon(lucide.Square, colors.muted), "Stopped", colors.muted
	}
	if l.state > laneWaiting && l.step.Took >= time.Second {
		elapsed = func() string { return formatTook(l.step.Took) }
	}
	row := func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(20), s.Gap(8), s.Align(s.Center)).Children(func() {
				mark()
				components.Text(call.Label()).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(nameTint), s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…"))
				ui.Row().Style(s.Grow(1))
				components.Text(word).Style(style12(wordTint))
				ui.Text(elapsed).Style(style12(colors.muted))
			})
			ui.Show(func() bool { return latest != "" && !l.opened.Expanded() }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 22), s.Gap(8), s.Align(s.Start)).Children(func() {
					components.Text(latest).Style(s.FontSize(12), s.TextColor(colors.secondary), s.Grow(1), s.MinWidth(0))
					if len(l.calls) > 0 {
						components.Text(textfmt.Count(len(l.calls), "step", "steps")).Style(style12(colors.muted))
					}
				})
			})
		})
	}
	ui.Column().Key("lane-"+call.ID).Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(6), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colors.line)).Children(func() {
		if call.Prompt == "" && len(l.calls) == 0 {
			row()
			return
		}
		t.disclosure(l.opened, "sub-agent: "+call.Label()).Style(s.Height(s.Auto), s.Padding(0), s.Radius(6), s.TextAlign(s.Start)).Children(row)
		ui.Show(l.opened.Expanded, func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 22)).Children(func() { t.laneBody(l) })
		})
	})
}

// laneBody is what an opened sub-agent shows: its brief, its calls and, if it
// failed, why.
func (t *turnSteps) laneBody(l lane) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		if l.step.Call.Prompt != "" {
			components.Text(l.step.Call.Prompt).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(t.colors.muted))
		}
		if len(l.calls) > 0 {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				for _, call := range l.calls {
					t.conversation.chat.Build(func() { chat.ActivityRow(call) })
				}
			})
		}
		if l.step.Call.Error != "" {
			callDetails(l.step.Call, t.colors)
		}
	})
}

// unfinishedRow is the row a folded turn keeps for the sub-agent at index i,
// which did not finish.
func (t *turnSteps) unfinishedRow(i int) chat.Activity {
	l := t.lane(i)
	call := l.step.Call
	row := chat.Activity{ID: t.keys[i], Icon: lucide.GitFork, Quiet: true, Status: chat.Failed, Action: call.Label() + " did not finish"}
	if call.Prompt != "" || call.Error != "" || len(l.calls) > 0 {
		row.State, row.Content = l.opened, func() { t.laneBody(l) }
	}
	return row
}
