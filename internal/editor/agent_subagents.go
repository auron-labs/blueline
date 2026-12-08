package editor

// The sub-agents the agent started during a turn, shown together where it
// started them: each with its task, latest step, step count and elapsed time.

import (
	"blueline/internal/agent"
	"fmt"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// inSubagentRun reports whether a step is a sub-agent call or a call made
// inside one: the steps a group of sub-agents stands for.
func inSubagentRun(s agentStep) bool {
	return s.call != nil && (s.call.Subagent || s.call.Parent != "")
}

// subagentCalls are the steps taken inside the sub-agent call id.
func subagentCalls(steps []agentStep, id string) []*agentStep {
	var calls []*agentStep
	for i := range steps {
		if steps[i].call != nil && steps[i].call.Parent == id {
			calls = append(calls, &steps[i])
		}
	}
	return calls
}

// subagentLabel is the task of the sub-agent call id among a turn's steps.
func subagentLabel(steps []agentStep, id string) string {
	for _, s := range steps {
		if s.call != nil && s.call.ID == id {
			return s.call.Label()
		}
	}
	return ""
}

func (p *agentPanel) subagentWaiting(id string) bool {
	for _, perm := range p.pending {
		if perm.request.Parent == id {
			return true
		}
	}
	return false
}

// formatClock is a duration as "0:48", or "1:02:03" past an hour.
func formatClock(d time.Duration) string {
	s := int(d / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func (a *editorApp) agentSubagents(group []*agentStep, steps []agentStep, colors agentPalette) {
	p := a.panel()
	var waiting, running, done, failed int
	for _, step := range group {
		switch {
		case step.call.Status == agent.ToolFailed:
			failed++
		case step.call.Status == agent.ToolDone:
			done++
		case p.subagentWaiting(step.call.ID):
			waiting++
		default:
			running++
		}
	}
	var summary []string
	for _, count := range []struct {
		n     int
		label string
	}{{waiting, "waiting"}, {running, "running"}, {done, "done"}, {failed, "failed"}} {
		if count.n > 0 {
			summary = append(summary, fmt.Sprintf("%d %s", count.n, count.label))
		}
	}
	title := fmt.Sprintf("%d sub-agents", len(group))
	if len(group) == 1 {
		title = "1 sub-agent"
	}
	ui.Column().Style(style.Width(style.Fill), style.Radius(10), style.BorderWidth(1), style.BorderColor(colors.outline)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(36), style.Padding(0, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
			components.Icon(lucide.Split()).Style(style.Width(14), style.Height(14), style.TextColor(colors.secondary))
			components.Text(title).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(colors.text), style.NoShrink(true), style.SingleLine(true))
			ui.Row().Style(style.Grow(1))
			components.Text(strings.Join(summary, " · ")).Style(style.FontSize(12), style.TextColor(colors.muted), style.MinWidth(0), style.Shrink(1), style.SingleLine(true))
		})
		for _, step := range group {
			a.agentSubagent(step, subagentCalls(steps, step.call.ID), colors)
		}
	})
}

func (a *editorApp) agentSubagent(step *agentStep, calls []*agentStep, colors agentPalette) {
	call := step.call
	waiting := call.Status == agent.ToolRunning && a.panel().subagentWaiting(call.ID)
	status, tint := lucide.LoaderCircle(), colors.accent
	switch {
	case call.Status == agent.ToolFailed:
		status, tint = lucide.CircleX(), style.Palette.Danger
	case call.Status == agent.ToolDone:
		status, tint = lucide.Check(), colors.muted
	case waiting:
		status, tint = lucide.CirclePause(), colors.warning
	}
	elapsed := step.took
	if call.Status == agent.ToolRunning {
		elapsed = time.Since(step.started)
	}
	clock := ui.NewSignal(formatClock(elapsed))
	if call.Status == agent.ToolRunning {
		started, c := step.started, ui.Current()
		var cancel func()
		var tick func()
		tick = func() {
			clock.Set(formatClock(time.Since(started)))
			cancel = c.After(time.Second, tick)
		}
		cancel = c.After(time.Second, tick)
		ui.OnCleanup(func() { cancel() })
	}
	latest, latestTint := "Starting…", colors.secondary
	switch {
	case call.Status == agent.ToolFailed && call.Error != "":
		latest, _, _ = strings.Cut(call.Error, "\n")
		latestTint = style.Palette.Danger
	case waiting:
		latest, latestTint = "Waiting for your OK", colors.warning
	case len(calls) > 0:
		latest = calls[len(calls)-1].call.Label()
	}
	steps := fmt.Sprintf("%d steps", len(calls))
	if len(calls) == 1 {
		steps = "1 step"
	}
	ui.Column().Style(style.Width(style.Fill), style.Padding(8, 12), style.Gap(2), style.BorderWidth(1, 0, 0, 0), style.BorderColor(colors.line)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(24), style.Gap(8), style.Align(style.Center)).Children(func() {
			components.Icon(lucide.Bot()).Style(style.Width(14), style.Height(14), style.TextColor(colors.muted))
			components.Text(call.Label()).Style(style.FontSize(13), style.TextColor(colors.text), style.MinWidth(0), style.Shrink(1), style.SingleLine(true))
			ui.Row().Style(style.Grow(1))
			ui.Text(clock.Get).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(colors.muted), style.SingleLine(true))
			components.Icon(status).Style(style.Width(12), style.Height(12), style.TextColor(tint))
		})
		ui.Row().Style(style.Width(style.Fill), style.Padding(0, 0, 0, 22), style.Gap(8), style.Align(style.Center)).Children(func() {
			components.Text(latest).Style(style.FontSize(12), style.TextColor(latestTint), style.MinWidth(0), style.Shrink(1), style.SingleLine(true))
			ui.Row().Style(style.Grow(1))
			components.Text(steps).Style(style.FontSize(12), style.TextColor(colors.muted), style.NoShrink(true), style.SingleLine(true))
		})
	})
}
