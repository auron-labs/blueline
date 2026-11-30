package editor

// Rendering of what the agent said, thought and did during a turn.

import (
	"blueline/internal/agent"
	"fmt"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// agentSteps lists the agent's messages, thoughts and tool calls in order.
// Consecutive calls stack tightly. Sub-agents show as a group, with the calls
// they made inside it; subagentsOnly leaves everything else out.
func (a *editorApp) agentSteps(c *ui.Context, steps []agentStep, key string, colors agentPalette, md *markdown.Options, subagentsOnly bool) {
	for i := 0; i < len(steps); {
		step, k := &steps[i], c.Key(fmt.Sprintf("%s-step-%d", key, i))
		switch {
		case subagentsOnly && !inSubagentRun(*step), step.call != nil && step.call.Parent != "":
			i++
		case step.thought:
			agentThought(k, step, colors)
			i++
		case step.call == nil:
			text, _ := linkDesigns(step.text, a.nav.designs, false)
			markdown.View(k, text, md).FillWidth()
			i++
		case step.call.Subagent:
			var group []*agentStep
			for ; i < len(steps) && inSubagentRun(steps[i]); i++ {
				if steps[i].call.Subagent {
					group = append(group, &steps[i])
				}
			}
			a.agentSubagents(k, group, steps, colors)
		default:
			calls := i
			for i < len(steps) && steps[i].call != nil && !inSubagentRun(steps[i]) {
				i++
			}
			ui.Column(k).FillWidth().Gap(2).Children(func() {
				for j := range steps[calls:i] {
					agentCall(c.Key(fmt.Sprintf("call-%d", j)), &steps[calls+j], colors)
				}
			})
		}
	}
}

// agentWorking shows the running turn is still going while nothing else on
// screen does: before its first activity and between steps.
func agentWorking(c *ui.Context, colors agentPalette) {
	ui.Row(c).FillWidth().Height(24).Gap(8).AlignItems(ui.Center).Children(func() {
		components.Icon(c, lucide.LoaderCircle()).Size(14, 14).TextColor(colors.accent)
		components.Text(c, "Working…").FontSize(13).TextColor(colors.secondary).SingleLine()
	})
}

// idle reports whether the turn's live steps show nothing in progress: no
// thought arriving and no call running.
func idle(live []agentStep) bool {
	for _, step := range live {
		if step.thinking || step.call != nil && step.call.Status == agent.ToolRunning {
			return false
		}
	}
	return true
}

// agentThought is the agent's reasoning: open while it arrives, then
// collapsed to how long it took.
func agentThought(c *ui.Context, step *agentStep, colors agentPalette) {
	open := step.thinking != step.toggled
	label, tint := "Thinking…", colors.secondary
	if !step.thinking {
		label, tint = "Thought for "+formatTook(step.took), colors.muted
	}
	chevron := lucide.ChevronRight()
	if open {
		chevron = lucide.ChevronDown()
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		components.Button(c.Key("toggle"), "", components.ButtonGhost).Label(label).Height(24).Padding(0, 4, 0, 0).Radius(6).Justify(ui.Start).
			OnClick(func() { step.toggled = !step.toggled }).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.Brain()).Size(14, 14).TextColor(colors.muted)
				components.Text(c, label).FontSize(13).TextColor(tint).SingleLine()
				components.Icon(c, chevron).Size(12, 12).TextColor(colors.muted)
			})
		})
		if !open || strings.TrimSpace(step.text) == "" {
			return
		}
		quiet := &markdown.Options{ShareSelection: true, Theme: &markdown.Theme{FontSize: 13, LineHeight: 1.45, Text: colors.muted}}
		ui.Column(c).FillWidth().Padding(2, 0, 2, 12).Border(1, colors.outline).BorderWidth(0, 0, 0, 1).Children(func() {
			markdown.View(c, strings.TrimSpace(step.text), quiet).FillWidth()
		})
	})
}

// agentCall is one tool call: what it does, what it acts on, and how it
// stands. A failed call shows its error until the person collapses it.
func agentCall(c *ui.Context, step *agentStep, colors agentPalette) {
	call := step.call
	failed := call.Status == agent.ToolFailed
	open := failed && !step.toggled
	status, tint, label := lucide.LoaderCircle(), colors.accent, colors.text
	switch {
	case open:
		status, tint = lucide.ChevronDown(), colors.muted
	case failed:
		status, tint, label = lucide.CircleX(), c.Theme().Danger, colors.secondary
	case call.Status == agent.ToolDone:
		status, tint, label = lucide.Check(), colors.muted, colors.secondary
	}
	content := func() {
		ui.Row(c).FillWidth().Height(24).Gap(8).AlignItems(ui.Center).Children(func() {
			components.Icon(c, toolIcon(call)).Size(14, 14).TextColor(colors.muted)
			components.Text(c, call.Label()).FontSize(13).TextColor(label).MinWidth(0).Shrink(1).SingleLine()
			if call.Detail != "" {
				components.Text(c, call.Detail).Font(monoFont).FontSize(12).TextColor(colors.muted).MinWidth(0).Shrink(1).SingleLine()
			}
			ui.Row(c).Grow(1)
			components.Icon(c, status).Size(12, 12).TextColor(tint)
		})
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		if !failed {
			content()
			return
		}
		action := "Hide error of "
		if !open {
			action = "Show error of "
		}
		components.Button(c.Key("toggle"), "", components.ButtonGhost).Label(action + call.Label()).FillWidth().Height(24).Padding(0).Radius(6).Justify(ui.Start).
			OnClick(func() { step.toggled = !step.toggled }).Children(content)
		if !open {
			return
		}
		details := call.Error
		if details == "" {
			details = "The tool call failed."
		}
		ui.Row(c).FillWidth().Padding(8, 12).Gap(8).Radius(6).Background(colors.raised).Children(func() {
			components.Icon(c, lucide.CircleX()).Size(14, 14).TextColor(c.Theme().Danger)
			components.Text(c, details).Font(monoFont).FontSize(12).LineHeight(1.5).TextColor(colors.secondary).Grow(1).MinWidth(0).Wrap()
		})
	})
}

// toolIcon shows what kind of tool a call is.
func toolIcon(call *agent.Call) *ui.SVG {
	switch strings.ToLower(call.Tool()) {
	case "execute":
		return lucide.PencilRuler()
	case "read_skill":
		return lucide.BookOpen()
	case "get_style":
		return lucide.Palette()
	case "get_screenshot":
		return lucide.ScanEye()
	case "check_design":
		return lucide.ListChecks()
	case "save":
		return lucide.Save()
	case "grep", "glob", "read", "search":
		return lucide.Search()
	}
	return lucide.Wrench()
}

// agentWorked is the divider above a finished turn's reply: how long the
// agent worked and how many tools it used, opening the steps it took.
func agentWorked(c *ui.Context, message *agentMessage, colors agentPalette) {
	tools := 0
	for _, step := range message.Steps {
		if step.call != nil && !inSubagentRun(step) {
			tools++
		}
	}
	var parts []string
	if message.took > 0 {
		parts = append(parts, "Worked for "+formatTook(message.took))
	}
	switch {
	case tools == 1:
		parts = append(parts, "1 tool")
	case tools > 1:
		parts = append(parts, fmt.Sprintf("%d tools", tools))
	}
	if len(parts) == 0 {
		parts = append(parts, "Steps")
	}
	label := strings.Join(parts, " · ")
	row := func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).Height(1).Background(colors.line)
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				components.Text(c, label).FontSize(12).TextColor(colors.muted).SingleLine()
				if len(message.Steps) > 0 {
					chevron := lucide.ChevronRight()
					if message.open {
						chevron = lucide.ChevronDown()
					}
					components.Icon(c, chevron).Size(12, 12).TextColor(colors.muted)
				}
			})
			ui.Row(c).Grow(1).Height(1).Background(colors.line)
		})
	}
	if len(message.Steps) == 0 {
		row()
		return
	}
	action := "Show steps: "
	if message.open {
		action = "Hide steps: "
	}
	components.Button(c.Key("worked"), "", components.ButtonGhost).Label(action + label).FillWidth().Height(24).Padding(0).
		OnClick(func() { message.open = !message.open }).Children(row)
}

// formatTook is a duration to the second, as "6s", "1m 12s" or "1h 4m";
// anything shorter than a second shows as a second.
func formatTook(d time.Duration) string {
	s := max(int(d.Round(time.Second)/time.Second), 1)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600 && s%60 == 0:
		return fmt.Sprintf("%dm", s/60)
	case s < 3600:
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	case s%3600 < 60:
		return fmt.Sprintf("%dh", s/3600)
	}
	return fmt.Sprintf("%dh %dm", s/3600, s%3600/60)
}
