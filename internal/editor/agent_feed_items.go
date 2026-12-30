package editor

// Rendering of the feed items that are not calls: the plan, notices, errors
// and answered permission requests.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"fmt"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/components/chat"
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

// planEntryIcon shows a plan entry's status. The one under way turns while the
// turn runs.
func planEntryIcon(status agent.PlanStatus, running bool, size float32, colors agentPalette) {
	icon, tint := lucide.Circle, colors.muted
	switch status {
	case agent.PlanDone:
		icon = lucide.CircleCheck
	case agent.PlanActive:
		if running {
			agentSpinner("In progress", size)
			return
		}
		icon, tint = lucide.CircleDot, colors.secondary
	case agent.PlanPending:
	}
	components.Icon(icon).Style(s.Width(size), s.Height(size), s.NoShrink(true), s.TextColor(tint))
}

// plan is the turn's plan: a card listing its entries, or one line with the
// entry under way.
func (t *transcript) plan(plan []agent.PlanEntry, state *chat.ActivityState, running bool) {
	colors := t.colors
	reached, current, finished := planProgress(plan)
	progress := fmt.Sprintf("%d of %d", reached, len(plan))
	ui.Column().Style(s.Width(s.Fill), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.outline)).Children(func() {
		t.disclosure(state, "plan: "+progress).Style(s.Height(36), s.Padding(0, 12), s.Radius(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				components.Icon(lucide.ListTodo()).Style(s.Width(14), s.Height(14), s.TextColor(colors.secondary))
				components.Text("Plan").Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.SingleLine(true))
				components.Text(progress).Style(style12(colors.muted))
				ui.Show(state.Expanded, nil, func() {
					if finished {
						components.Icon(lucide.Check()).Style(s.Width(12), s.Height(12), s.TextColor(colors.muted))
						components.Text("All done").Style(s.FontSize(13), s.TextColor(colors.muted), s.SingleLine(true))
						return
					}
					planEntryIcon(current.Status, running, 12, colors)
					components.Text(current.Content).Style(s.FontSize(13), s.TextColor(colors.secondary), s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…"))
				})
				ui.Row().Style(s.Grow(1))
				disclosureChevron(state, colors)
			})
		})
		ui.Show(state.Expanded, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(4, 12, 8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(colors.line)).Children(func() {
				for i, e := range plan {
					text := colors.secondary
					switch e.Status {
					case agent.PlanDone:
						text = colors.muted
					case agent.PlanActive:
						text = colors.text
					case agent.PlanPending:
					}
					ui.Row().Key(fmt.Sprintf("entry-%d", i)).Style(s.Width(s.Fill), s.Height(24), s.Gap(8), s.Align(s.Center)).Children(func() {
						planEntryIcon(e.Status, running, 14, colors)
						components.Text(e.Content).Style(s.FontSize(13), s.TextColor(text), s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…"))
					})
				}
			})
		})
	})
}

// disclosure is the button that opens and closes what state keeps, named what.
// The transcript stays where it is as it does.
func (t *transcript) disclosure(state *chat.ActivityState, what string) ui.Element {
	button := components.Button("", components.ButtonGhost).Key("toggle").Expanded(state.Expanded).Style(s.Width(s.Fill), s.Justify(s.Start))
	return button.Label(func() string {
		if state.Expanded() {
			return "Hide " + what
		}
		return "Show " + what
	}).OnClick(func() {
		state.SetExpanded(!state.Expanded())
		t.conversation.chat.Pause()
	})
}

func disclosureChevron(state *chat.ActivityState, colors agentPalette) {
	chevron := func(icon func() *ui.SVG) func() {
		return func() {
			components.Icon(icon).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(colors.muted))
		}
	}
	ui.Show(state.Expanded, chevron(lucide.ChevronDown), chevron(lucide.ChevronRight))
}

// agentNotice is a status line from the agent's runtime.
func agentNotice(notice *agent.Notice, colors agentPalette) {
	icon, tint := lucide.RefreshCw(), colors.muted
	switch notice.Kind {
	case agent.NoticeCompacted:
		agentDivider("Context compacted", colors)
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
func agentPermissionDone(key string, trace *agentchat.PermissionTrace, from string, colors agentPalette) {
	row := chat.Activity{ID: key, Icon: lucide.ShieldCheck, Quiet: true, Status: chat.Completed, Action: decisionLabel(trace.Decision), Detail: firstLine(trace.Detail)}
	if trace.Decision == agent.Deny {
		row.Icon = lucide.ShieldX
	}
	if row.Detail == "" {
		row.Detail = trace.Title
	}
	if trace.Took >= time.Second {
		row.Trailing = func() { components.Text(formatTook(trace.Took)).Style(style12(colors.muted)) }
	}
	shown := chat.ActivityRow(row)
	if from != "" {
		components.Tooltip(shown, from)
	}
}
