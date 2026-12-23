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
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// subagentCalls are the steps taken inside the sub-agent call id.
func subagentCalls(steps []agentchat.Step, id string) []*agentchat.Step {
	var calls []*agentchat.Step
	for i := range steps {
		if steps[i].Call != nil && steps[i].Call.Parent == id {
			calls = append(calls, &steps[i])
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

// agentSubagents is the card of a turn's sub-agents: how many stand where,
// then their lanes in the order they were started.
func (a *editorApp) agentSubagents(group []*agentchat.Step, steps []agentchat.Step, clock *ui.Signal[time.Time], colors agentPalette) {
	p := a.panel()
	var states [laneStopped + 1]int
	for _, step := range group {
		states[p.laneState(step.Call, clock != nil)]++
	}
	chrome := appPalette()
	ui.Column().Style(s.Width(s.Fill), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.outline)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 12), s.Gap(8), s.Align(s.Center)).Children(func() {
			components.Icon(lucide.GitFork()).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
			components.Text(textfmt.Count(len(group), "sub-agent", "sub-agents")).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
			ui.Row().Style(s.Grow(1))
			tally := func(n int, label string, tint s.Color) {
				if n > 0 {
					components.Text(label).Style(s.FontSize(12), s.TextColor(tint), s.NoShrink(true), s.SingleLine(true))
				}
			}
			number := func(state laneState, word string) string { return textfmt.Count(states[state], word, word) }
			tally(states[laneRunning], number(laneRunning, "running"), chrome.accentText)
			tally(states[laneWaiting], needsYou(states[laneWaiting]), colors.warning)
			tally(states[laneDone], number(laneDone, "done"), colors.muted)
			tally(states[laneFailed], number(laneFailed, "failed"), chrome.danger)
			tally(states[laneStopped], number(laneStopped, "stopped"), colors.muted)
		})
		for _, step := range group {
			a.agentLane(step, subagentCalls(steps, step.Call.ID), clock, colors)
		}
	})
}

// agentLane is one sub-agent: a finished one on one line, another with its
// latest step under it. A lane with a brief or calls opens to them.
func (a *editorApp) agentLane(step *agentchat.Step, calls []*agentchat.Step, clock *ui.Signal[time.Time], colors agentPalette) {
	p, call, chrome := a.panel(), step.Call, appPalette()
	state := p.laneState(call, clock != nil)
	icon, tint, word, wordTint := lucide.LoaderCircle(), colors.accent, "Running", chrome.accentText
	nameTint, elapsed, latest := colors.text, fixedTime(step.Took), ""
	if len(calls) > 0 {
		latest = calls[len(calls)-1].Call.Label()
	}
	switch state {
	case laneRunning:
		elapsed = runningTime(clock, step.Started)
	case laneWaiting:
		icon, tint, word, wordTint = lucide.Hand(), colors.warning, "Needs you", colors.warning
		elapsed, latest = runningTime(clock, step.Started), waitingFor(p.waitingOn(call.ID).Request)
	case laneDone:
		icon, tint, word, wordTint = lucide.Check(), colors.muted, "Done", colors.muted
		nameTint, latest = colors.secondary, ""
	case laneFailed:
		icon, tint, word, wordTint = lucide.CircleX(), chrome.danger, "Failed", chrome.danger
		latest, _, _ = strings.Cut(call.Error, "\n")
	case laneStopped:
		icon, tint, word, wordTint = lucide.Square(), colors.muted, "Stopped", colors.muted
	}
	openable := call.Prompt != "" || len(calls) > 0
	open := openable && step.Toggled
	row := func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(20), s.Gap(8), s.Align(s.Center)).Children(func() {
				components.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(tint))
				components.Text(call.Label()).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(nameTint), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
				ui.Row().Style(s.Grow(1))
				components.Text(word).Style(s.FontSize(12), s.TextColor(wordTint), s.NoShrink(true), s.SingleLine(true))
				if elapsed != nil {
					ui.Text(elapsed).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.muted), s.NoShrink(true), s.SingleLine(true))
				}
			})
			if open || latest == "" {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 22), s.Gap(8), s.Align(s.Start)).Children(func() {
				components.Text(latest).Style(s.FontSize(12), s.TextColor(colors.secondary), s.Grow(1), s.MinWidth(0))
				if len(calls) > 0 {
					components.Text(textfmt.Count(len(calls), "step", "steps")).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.muted), s.NoShrink(true), s.SingleLine(true))
				}
			})
		})
	}
	ui.Column().Key("lane-"+call.ID).Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(6), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colors.line)).Children(func() {
		if !openable {
			row()
			return
		}
		action := "Show sub-agent: "
		if open {
			action = "Hide sub-agent: "
		}
		components.Button("", components.ButtonGhost).Key("toggle").Label(action+call.Label()).Style(s.Width(s.Fill), s.Height(s.Auto), s.Padding(0), s.Radius(6), s.Justify(s.Start), s.TextAlign(s.Start)).
			OnClick(func() { step.Toggled = !step.Toggled }).Children(row)
		if open {
			laneBody(step, calls, colors)
		}
	})
}

// laneBody is what an opened sub-agent shows: its brief, its calls and, if it
// failed, why.
func laneBody(step *agentchat.Step, calls []*agentchat.Step, colors agentPalette) {
	timelineGuide(colors, 8, func() {
		if step.Call.Prompt != "" {
			components.Text(step.Call.Prompt).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(colors.muted))
		}
		if len(calls) > 0 {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, inner := range calls {
					agentCall(inner, colors)
				}
			})
		}
		if step.Call.Error != "" {
			callDetails(step.Call, colors)
		}
	})
}

// agentUnfinished is the row a folded turn keeps for a sub-agent that did not
// finish.
func agentUnfinished(step *agentchat.Step, calls []*agentchat.Step, colors agentPalette) {
	call := step.Call
	openable := call.Prompt != "" || call.Error != "" || len(calls) > 0
	var chevron *ui.SVG
	action := "Show sub-agent: "
	switch {
	case openable && step.Toggled:
		chevron, action = lucide.ChevronDown(), "Hide sub-agent: "
	case openable:
		chevron = lucide.ChevronRight()
	}
	row := func() {
		timelineRow(colors, lucide.CircleX(), appPalette().danger, call.Label()+" did not finish", colors.secondary, chevron, fixedTime(step.Took), func() {})
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		if !openable {
			row()
			return
		}
		timelineToggle(action+call.Label(), func() { step.Toggled = !step.Toggled }).Children(row)
		if step.Toggled {
			laneBody(step, calls, colors)
		}
	})
}
