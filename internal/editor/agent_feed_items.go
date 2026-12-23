package editor

// Rendering of the feed items that are not calls: the plan, notices, errors
// and answered permission requests.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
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
func planEntryIcon(status agent.PlanStatus, colors agentPalette) (*ui.SVG, s.Color) {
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
func agentPlan(step *agentchat.Step, compact bool, colors agentPalette) {
	compact = compact != step.Toggled
	reached, current, finished := planProgress(step.Plan)
	progress := fmt.Sprintf("%d of %d", reached, len(step.Plan))
	chevron, action := lucide.ChevronDown(), "Hide plan"
	if compact {
		chevron, action = lucide.ChevronRight(), "Show plan"
	}
	ui.Column().Style(s.Width(s.Fill), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.outline)).Children(func() {
		components.Button("", components.ButtonGhost).Key("toggle").Label(action+": "+progress).Style(s.Width(s.Fill), s.Height(36), s.Padding(0, 12), s.Radius(10), s.Justify(s.Start)).
			OnClick(func() { step.Toggled = !step.Toggled }).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				components.Icon(lucide.ListTodo()).Style(s.Width(14), s.Height(14), s.TextColor(colors.secondary))
				components.Text("Plan").Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.SingleLine(true))
				components.Text(progress).Style(s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true))
				if compact {
					if finished {
						components.Icon(lucide.Check()).Style(s.Width(12), s.Height(12), s.TextColor(colors.muted))
						components.Text("All done").Style(s.FontSize(13), s.TextColor(colors.muted), s.SingleLine(true))
					} else {
						icon, tint := planEntryIcon(current.Status, colors)
						components.Icon(icon).Style(s.Width(12), s.Height(12), s.TextColor(tint))
						components.Text(current.Content).Style(s.FontSize(13), s.TextColor(colors.secondary), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
					}
				}
				ui.Row().Style(s.Grow(1))
				components.Icon(chevron).Style(s.Width(12), s.Height(12), s.TextColor(colors.muted))
			})
		})
		if compact {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(4, 12, 8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colors.line)).Children(func() {
			for i, e := range step.Plan {
				icon, tint := planEntryIcon(e.Status, colors)
				text := colors.secondary
				switch e.Status {
				case agent.PlanDone:
					text = colors.muted
				case agent.PlanActive:
					text = colors.text
				case agent.PlanPending:
				}
				ui.Row().Key(fmt.Sprintf("entry-%d", i)).Style(s.Width(s.Fill), s.Height(24), s.Gap(8), s.Align(s.Center)).Children(func() {
					components.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(tint))
					components.Text(e.Content).Style(s.FontSize(13), s.TextColor(text), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
				})
			}
		})
	})
}

// agentNotice is a status line from the agent's runtime.
func agentNotice(notice *agent.Notice, colors agentPalette) {
	icon, tint := lucide.RefreshCw(), colors.muted
	switch notice.Kind {
	case agent.NoticeCompacted:
		agentDivider("Context compacted", nil, colors)
		return
	case agent.NoticeError:
		agentError(notice.Text, ": ", colors)
		return
	case agent.NoticeRetry:
		icon, tint = lucide.Timer(), colors.warning
	case agent.NoticeWarning:
		icon, tint = lucide.TriangleAlert(), colors.warning
	case agent.NoticeInfo:
	}
	ui.Row().Style(s.Width(s.Fill), s.Padding(4, 0), s.Gap(8), s.Align(s.Start)).Children(func() {
		components.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(tint))
		components.Text(notice.Text).Style(s.FontSize(13), s.TextColor(colors.secondary), s.Grow(1), s.MinWidth(0))
	})
}

// agentError is an error: what went wrong, and the details after the first
// sep when the text has them.
func agentError(text, sep string, colors agentPalette) {
	title, detail, _ := strings.Cut(text, sep)
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Radius(6), s.Background(colors.raised)).Children(func() {
		components.Icon(lucide.CircleX()).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Danger))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			components.Text(title).Style(s.FontSize(13), s.TextColor(colors.text))
			if detail != "" {
				components.Text(detail).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.secondary))
			}
		})
	})
}

// decisionLabel is how an answered request reads in the feed.
func decisionLabel(d agent.Decision) string {
	switch d {
	case agent.AllowOnce:
		return "Allowed"
	case agent.AllowTurn:
		return "Allowed for this turn"
	case agent.Deny:
	}
	return "Denied"
}

// agentPermissionDone is a permission request the person answered: what was
// asked for and how long it waited. from names the sub-agent that asked, if one
// did, and shows on hover.
func agentPermissionDone(trace *agentchat.PermissionTrace, from string, colors agentPalette) {
	icon := lucide.ShieldCheck()
	if trace.Decision == agent.Deny {
		icon = lucide.ShieldX()
	}
	detail := firstLine(trace.Detail)
	if detail == "" {
		detail = trace.Title
	}
	row := ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Gap(8), s.Align(s.Center))
	if from != "" {
		row.Tooltip(from)
	}
	row.Children(func() {
		components.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
		components.Text(decisionLabel(trace.Decision)).Style(s.FontSize(13), s.TextColor(colors.secondary), s.NoShrink(true), s.SingleLine(true))
		components.Text(detail).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.muted), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
		if waited := fixedTime(trace.Took); waited != nil {
			ui.Text(waited).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.muted), s.NoShrink(true), s.SingleLine(true))
		}
	})
}
