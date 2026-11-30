package editor

// The sub-agents the agent started during a turn, shown together where it
// started them: each with its task, latest step and elapsed time, and opening
// to its brief and its own tool calls.

import (
	"blueline/internal/agent"
	"fmt"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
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

// subagentLabel is the task of the sub-agent call id in the running turn.
func (p *agentPanel) subagentLabel(id string) string {
	for _, s := range p.live {
		if s.call != nil && s.call.ID == id {
			return s.call.Label()
		}
	}
	return ""
}

// otherSubagentsRunning reports whether a sub-agent besides id is still working.
func (p *agentPanel) otherSubagentsRunning(id string) bool {
	for _, s := range p.live {
		if s.call != nil && s.call.Subagent && s.call.ID != id && s.call.Status == agent.ToolRunning {
			return true
		}
	}
	return false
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

func (a *editorApp) agentSubagents(c *ui.Context, group []*agentStep, steps []agentStep, colors agentPalette) {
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
	ui.Column(c).FillWidth().Radius(10).Border(1, colors.outline).Children(func() {
		ui.Row(c).FillWidth().Height(36).Padding(0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			components.Icon(c, lucide.Split()).Size(14, 14).TextColor(colors.secondary)
			components.Text(c, title).FontSize(13).FontWeight(500).TextColor(colors.text).Shrink(0).SingleLine()
			ui.Row(c).Grow(1)
			components.Text(c, strings.Join(summary, " · ")).FontSize(12).TextColor(colors.muted).MinWidth(0).Shrink(1).SingleLine()
		})
		for i, step := range group {
			a.agentSubagent(c.Key(fmt.Sprintf("subagent-%d", i)), step, subagentCalls(steps, step.call.ID), colors)
		}
	})
}

func (a *editorApp) agentSubagent(c *ui.Context, step *agentStep, calls []*agentStep, colors agentPalette) {
	call := step.call
	waiting := call.Status == agent.ToolRunning && a.panel().subagentWaiting(call.ID)
	status, tint := lucide.LoaderCircle(), colors.accent
	switch {
	case call.Status == agent.ToolFailed:
		status, tint = lucide.CircleX(), c.Theme().Danger
	case call.Status == agent.ToolDone:
		status, tint = lucide.Check(), colors.muted
	case waiting:
		status, tint = lucide.CirclePause(), colors.warning
	}
	elapsed := step.took
	if call.Status == agent.ToolRunning {
		elapsed = time.Since(step.started)
	}
	latest, latestTint := "Starting…", colors.secondary
	switch {
	case call.Status == agent.ToolFailed && call.Error != "":
		latest, _, _ = strings.Cut(call.Error, "\n")
	case waiting:
		latest, latestTint = "Waiting for your OK", colors.warning
	case len(calls) > 0:
		latest = calls[len(calls)-1].call.Label()
	}
	steps := fmt.Sprintf("%d steps", len(calls))
	if len(calls) == 1 {
		steps = "1 step"
	}
	open := step.toggled
	chevron, action := lucide.ChevronRight(), "Show sub-agent: "
	if open {
		chevron, action = lucide.ChevronDown(), "Hide sub-agent: "
	}
	ui.Column(c).FillWidth().Padding(8, 12).Gap(2).Border(1, colors.line).BorderWidth(1, 0, 0, 0).Children(func() {
		components.Button(c.Key("toggle"), "", components.ButtonGhost).Label(action + call.Label()).FillWidth().Height(24).Padding(0).Radius(6).Justify(ui.Start).
			OnClick(func() { step.toggled = !step.toggled }).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.Bot()).Size(14, 14).TextColor(colors.muted)
				components.Text(c, call.Label()).FontSize(13).TextColor(colors.text).MinWidth(0).Shrink(1).SingleLine()
				components.Icon(c, chevron).Size(12, 12).TextColor(colors.muted)
				ui.Row(c).Grow(1)
				components.Text(c, formatClock(elapsed)).Font(monoFont).FontSize(12).TextColor(colors.muted).SingleLine()
				components.Icon(c, status).Size(12, 12).TextColor(tint)
			})
		})
		if !open {
			ui.Row(c).FillWidth().Padding(0, 0, 0, 22).Gap(8).AlignItems(ui.Center).Children(func() {
				components.Text(c, latest).FontSize(12).TextColor(latestTint).MinWidth(0).Shrink(1).SingleLine()
				ui.Row(c).Grow(1)
				components.Text(c, steps).FontSize(12).TextColor(colors.muted).Shrink(0).SingleLine()
			})
			return
		}
		ui.Column(c).FillWidth().Padding(0, 0, 0, 7).Children(func() {
			ui.Column(c).FillWidth().Padding(0, 0, 0, 14).Gap(8).Border(1, colors.outline).BorderWidth(0, 0, 0, 1).Children(func() {
				if call.Prompt != "" {
					components.Text(c, call.Prompt).FontSize(12).TextColor(colors.secondary).Wrap()
				}
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					for i, inner := range calls {
						agentCall(c.Key(fmt.Sprintf("call-%d", i)), inner, colors)
					}
				})
			})
		})
	})
}
