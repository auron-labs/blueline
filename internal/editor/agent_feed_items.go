package editor

// Rendering of the feed items that are not calls: the plan, notices, errors
// and answered permission requests.

import (
	"blueline/internal/agent"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/ui"
)

// planProgress is how far the plan has come: the entries done plus the one
// under way, of all of them, and the entry to show on the plan's one line.
func planProgress(plan []agent.PlanEntry) (reached int, current agent.PlanEntry, finished bool) {
	finished = true
	for _, e := range plan {
		if e.Status == agent.PlanDone || e.Status == agent.PlanActive {
			reached++
		}
		if e.Status != agent.PlanDone && finished {
			current, finished = e, false
		}
	}
	return reached, current, finished
}

// planEntryIcon is the icon and tint of a plan entry's status.
func planEntryIcon(status agent.PlanStatus, colors agentPalette) (*ui.SVG, ui.Color) {
	switch status {
	case agent.PlanDone:
		return lucide.CircleCheck(), colors.muted
	case agent.PlanActive:
		return lucide.LoaderCircle(), colors.accent
	case agent.PlanPending:
	}
	return lucide.Circle(), colors.muted
}

// agentPlan is the turn's plan: a card listing its entries, or its one-line
// form with the entry under way. The person can flip either way.
func agentPlan(c *ui.Context, step *agentStep, compact bool, colors agentPalette) {
	compact = compact != step.toggled
	reached, current, finished := planProgress(step.plan)
	progress := fmt.Sprintf("%d of %d", reached, len(step.plan))
	chevron, action := lucide.ChevronDown(), "Hide plan"
	if compact {
		chevron, action = lucide.ChevronRight(), "Show plan"
	}
	ui.Column(c).FillWidth().Radius(10).Border(1, colors.outline).Children(func() {
		components.Button(c.Key("toggle"), "", components.ButtonGhost).Label(action+": "+progress).FillWidth().Height(36).Padding(0, 12).Radius(10).Justify(ui.Start).
			OnClick(func() { step.toggled = !step.toggled }).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.ListTodo()).Size(14, 14).TextColor(colors.secondary)
				components.Text(c, "Plan").FontSize(13).FontWeight(500).TextColor(colors.text).SingleLine()
				components.Text(c, progress).FontSize(12).TextColor(colors.muted).SingleLine()
				if compact {
					if finished {
						components.Icon(c, lucide.Check()).Size(12, 12).TextColor(colors.muted)
						components.Text(c, "All done").FontSize(13).TextColor(colors.muted).SingleLine()
					} else {
						icon, tint := planEntryIcon(current.Status, colors)
						components.Icon(c, icon).Size(12, 12).TextColor(tint)
						components.Text(c, current.Content).FontSize(13).TextColor(colors.secondary).MinWidth(0).Shrink(1).SingleLine()
					}
				}
				ui.Row(c).Grow(1)
				components.Icon(c, chevron).Size(12, 12).TextColor(colors.muted)
			})
		})
		if compact {
			return
		}
		ui.Column(c).FillWidth().Gap(2).Padding(4, 12, 8).Border(1, colors.line).BorderWidth(1, 0, 0, 0).Children(func() {
			for i, e := range step.plan {
				icon, tint := planEntryIcon(e.Status, colors)
				text := colors.secondary
				switch e.Status {
				case agent.PlanDone:
					text = colors.muted
				case agent.PlanActive:
					text = colors.text
				case agent.PlanPending:
				}
				ui.Row(c.Key(fmt.Sprintf("entry-%d", i))).FillWidth().Height(24).Gap(8).AlignItems(ui.Center).Children(func() {
					components.Icon(c, icon).Size(14, 14).TextColor(tint)
					components.Text(c, e.Content).FontSize(13).TextColor(text).MinWidth(0).Shrink(1).SingleLine()
				})
			}
		})
	})
}

// agentNotice is a status line from the agent's runtime.
func agentNotice(c *ui.Context, notice *agent.Notice, colors agentPalette) {
	icon, tint := lucide.RefreshCw(), colors.muted
	switch notice.Kind {
	case agent.NoticeCompacted:
		agentDivider(c, "Context compacted", nil, colors)
		return
	case agent.NoticeError:
		agentError(c, notice.Text, ": ", colors)
		return
	case agent.NoticeRetry:
		icon, tint = lucide.Timer(), colors.warning
	case agent.NoticeWarning:
		icon, tint = lucide.TriangleAlert(), colors.warning
	case agent.NoticeInfo:
	}
	ui.Row(c).FillWidth().Padding(4, 0).Gap(8).AlignItems(ui.Start).Children(func() {
		components.Icon(c, icon).Size(14, 14).TextColor(tint)
		components.Text(c, notice.Text).FontSize(13).TextColor(colors.secondary).Grow(1).MinWidth(0).Wrap()
	})
}

// agentError is an error: what went wrong, and the details after the first
// sep when the text has them.
func agentError(c *ui.Context, text, sep string, colors agentPalette) {
	title, detail, _ := strings.Cut(text, sep)
	ui.Row(c).FillWidth().Padding(8, 12).Gap(8).Radius(6).Background(colors.raised).Children(func() {
		components.Icon(c, lucide.CircleX()).Size(14, 14).TextColor(c.Theme().Danger)
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			components.Text(c, title).FontSize(13).TextColor(colors.text).Wrap()
			if detail != "" {
				components.Text(c, detail).Font(monoFont).FontSize(12).TextColor(colors.secondary).Wrap()
			}
		})
	})
}

// decisionLabel is how an answered request reads in the feed.
func decisionLabel(d agent.Decision) string {
	switch d {
	case agent.AllowOnce:
		return "Allowed once"
	case agent.AllowAlways:
		return "Always allowed"
	case agent.Deny:
	}
	return "Denied"
}

// agentPermissionDone is a permission request the person answered. from names
// the sub-agent that asked, if one did.
func agentPermissionDone(c *ui.Context, trace *agentPermissionTrace, from string, colors agentPalette) {
	icon := lucide.ShieldCheck()
	if trace.Decision == agent.Deny {
		icon = lucide.ShieldX()
	}
	ui.Row(c).FillWidth().Height(24).Gap(8).AlignItems(ui.Center).Children(func() {
		components.Icon(c, icon).Size(14, 14).TextColor(colors.muted)
		components.Text(c, decisionLabel(trace.Decision)+" · "+trace.Title).FontSize(13).TextColor(colors.secondary).Shrink(0).SingleLine()
		if trace.Detail != "" {
			components.Text(c, trace.Detail).Font(monoFont).FontSize(12).TextColor(colors.muted).MinWidth(0).Shrink(1).SingleLine()
		}
		ui.Row(c).Grow(1)
		if from != "" {
			components.Icon(c, lucide.Bot()).Size(12, 12).TextColor(colors.muted)
			components.Text(c, from).FontSize(12).TextColor(colors.muted).MinWidth(0).Shrink(1).SingleLine()
		}
	})
}
