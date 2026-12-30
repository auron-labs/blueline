package editor

// Rendering of what the agent said, thought and did during a turn.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/toolspec"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/components/chat"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// work fills in the step of a group of calls and thoughts: one line that opens
// to its rows, naming the latest action while the turn works in it. A thought
// on its own is a row.
func (t *turnSteps) work(step *chat.Step, item agentchat.FeedItem, ended bool) {
	group, live := item.Group, item.Group.Live
	if group.Calls == 0 && len(item.Steps) == 1 {
		row := t.thoughtRow(item.Steps[0])
		step.Message = func() { chat.ActivityRow(row) }
		return
	}
	step.Group = t.view.group(step.ID, ended && group.Failed)
	step.Activities = make([]chat.Activity, len(item.Steps))
	for i, at := range item.Steps {
		if t.steps[at].Thought {
			step.Activities[i] = t.thoughtRow(at)
		} else {
			step.Activities[i] = t.callRow(at, t.steps[at].Call.Status == agent.ToolFailed)
		}
	}
	if live {
		step.Title = group.RunningSummary()
		icon := step.Activities[len(item.Steps)-1].Icon
		step.Heading = func() {
			workHeading(icon(), t.colors, func() {
				chat.Shimmer(step.Title, 13, t.colors.secondary, t.colors.text).Style(s.Shrink(1), s.MinWidth(0))
			})
		}
		return
	}
	step.Title, _ = group.Summary(true)
	step.Heading = func() { workSummary(group, t.colors) }
}

// workHeading is the line of a group: its icon and what follows it.
func workHeading(icon *ui.SVG, colors agentPalette, label func()) {
	ui.Row().Style(s.MinWidth(0), s.Shrink(1), s.Gap(8), s.Align(s.Center)).Children(func() {
		components.Icon(icon).Style(s.Width(12), s.Height(12), s.NoShrink(true), s.TextColor(colors.muted))
		label()
	})
}

// workSummary is the line of a finished group.
func workSummary(group *agentchat.FeedGroup, colors agentPalette) {
	label, more := group.Summary(true)
	// Two clauses and the "+N more" fit the 360px sidebar's row beside its
	// icons and gaps up to about 230px.
	shown := label
	if more > 0 {
		shown += fmt.Sprintf(" +%d more", more)
	}
	if ui.ShapeText(shown, s.Of(s.FontSize(13), s.Font("Inter")), 0).Width > 230 {
		label, more = group.Summary(false)
	}
	workHeading(groupIcon(group), colors, func() {
		components.Text(label).Style(s.FontSize(13), s.TextColor(colors.secondary), s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…"))
		if more > 0 {
			components.Text(fmt.Sprintf("+%d more", more)).Style(s.FontSize(13), s.TextColor(colors.muted), s.NoShrink(true), s.SingleLine(true))
		}
		if group.Failed {
			components.Icon(lucide.X()).Style(s.Width(10), s.Height(10), s.NoShrink(true), s.TextColor(s.Palette.Danger))
		}
	})
}

// groupIcon shows what most of a group's work was.
func groupIcon(g *agentchat.FeedGroup) *ui.SVG {
	if len(g.Clauses) == 0 {
		if g.Calls == 0 {
			return lucide.Brain()
		}
		return lucide.Wrench()
	}
	switch g.Clauses[0].Bucket {
	case agentchat.BucketCommand:
		return lucide.Terminal()
	case agentchat.BucketEdit:
		return lucide.FileCode()
	case agentchat.BucketDesignEdit:
		return lucide.PencilRuler()
	case agentchat.BucketSystemEdit:
		return lucide.Palette()
	case agentchat.BucketRead:
		return lucide.BookOpen()
	case agentchat.BucketSearch:
		return lucide.Search()
	case agentchat.BucketWeb:
		return lucide.Globe()
	}
	return lucide.Wrench()
}

// thoughtRow is the agent's reasoning at index i, opening to its text.
func (t *turnSteps) thoughtRow(i int) chat.Activity {
	step := t.steps[i]
	row := chat.Activity{ID: t.keys[i], Icon: lucide.Brain, Quiet: true, Action: "Thought for " + formatTook(step.Took), Status: chat.Completed, Version: t.version([]int{i})}
	if step.Thinking && t.running() {
		row.Action, row.Status = "Thinking", chat.Running
	}
	if row.Status == chat.Running || strings.TrimSpace(step.Text) != "" {
		row.State, row.Content = t.view.activity(t.keys[i], false), t.reasoning(i)
	}
	return row
}

// callRow is the tool call at index i: what it does, what it acts on and, for
// an edit, the lines it changed. One with something to show opens to it.
func (t *turnSteps) callRow(i int, open bool) chat.Activity {
	call := t.steps[i].Call
	row := chat.Activity{ID: t.keys[i], Icon: func() *ui.SVG { return toolIcon(call) }, Quiet: true, Action: callLabel(call), Detail: firstLine(call.Detail), Version: t.version([]int{i})}
	switch {
	case call.Status == agent.ToolDone:
		row.Status = chat.Completed
	case call.Status == agent.ToolFailed:
		row.Status = chat.Failed
	case !t.running():
		row.Status = chat.Cancelled
	}
	if call.Kind == agent.KindEdit && call.Added+call.Removed > 0 {
		row.Trailing = func() {
			if call.Added > 0 {
				components.Text(fmt.Sprintf("+%d", call.Added)).Style(style12(s.Palette.Success))
			}
			if call.Removed > 0 {
				components.Text(fmt.Sprintf("\u2212%d", call.Removed)).Style(style12(s.Palette.Danger))
			}
		}
	}
	if call.Status == agent.ToolFailed || call.Output != "" || call.Diff != "" || call.Input != "" {
		row.State, row.Content = t.view.activity(t.keys[i], open), func() { callDetails(call, t.colors) }
	}
	return row
}

// callLabel is what the call is doing, in the tense of its status. Blueline's
// own tools keep the label the agent gave them.
func callLabel(call *agent.Call) string {
	running := call.Status == agent.ToolRunning
	verb := func(now, done string) string {
		if running {
			return now
		}
		return done
	}
	switch call.Kind {
	case agent.KindCommand:
		return verb("Running", "Ran")
	case agent.KindRead:
		return verb("Reading", "Read")
	case agent.KindSearch:
		return verb("Searching", "Searched")
	case agent.KindWeb:
		return verb("Searching the web", "Searched the web")
	case agent.KindFetch:
		return verb("Fetching", "Fetched")
	case agent.KindEdit:
		if createsFile(call) {
			return verb("Creating", "Created")
		}
		return verb("Editing", "Edited")
	case agent.KindSkill:
		return verb("Using skill", "Used skill")
	case agent.KindMCP:
		// Claude reports the qualified name; Codex reports the bare tool.
		tool := call.Name
		if _, name, ok := toolspec.SplitQualifiedName(call.Name); ok {
			tool = name
		}
		return call.Server + " \u00b7 " + tool
	case agent.KindDesign:
		return call.Label()
	}
	return verb("Using tool", "Used tool")
}

// createsFile reports whether an edit writes a new file: a whole-file write
// that changed no existing line.
func createsFile(call *agent.Call) bool { return call.Writes && call.Removed == 0 }

// callDetails is what an opened call shows: its error, its change, its output
// or its input and result.
func callDetails(call *agent.Call, colors agentPalette) {
	box := func(children func()) {
		ui.Column().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(6), s.Radius(6), s.Background(colors.raised)).Children(children)
	}
	mono := func(text string, tint s.Color) {
		components.Text(text).Style(s.Font(monoFont), s.FontSize(12), s.LineHeight(1.2), s.TextColor(tint), s.MinWidth(0))
	}
	caption := func(text string, tint s.Color) {
		components.Text(text).Style(s.FontSize(12), s.TextColor(tint), s.SingleLine(true))
	}
	switch {
	case call.Error != "" || call.Status == agent.ToolFailed && call.Output == "" && call.Diff == "" && call.Input == "":
		details := call.Error
		if details == "" {
			details = "The tool call failed."
		}
		ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Gap(8), s.Radius(6), s.Background(colors.raised)).Children(func() {
			components.Icon(lucide.CircleX()).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Danger))
			components.Text(details).Style(s.Font(monoFont), s.FontSize(12), s.LineHeight(1.5), s.TextColor(colors.secondary), s.Grow(1), s.MinWidth(0))
		})
	case call.Diff != "":
		lines, more := limitLines(call.Diff, callDiffLines)
		box(func() {
			for line := range strings.SplitSeq(lines, "\n") {
				tint := colors.secondary
				switch {
				case strings.HasPrefix(line, "@@"):
					tint = colors.muted
				case strings.HasPrefix(line, "+"):
					tint = s.Palette.Success
				case strings.HasPrefix(line, "-"):
					tint = s.Palette.Danger
				}
				components.Text(line).Style(s.Font(monoFont), s.FontSize(12), s.LineHeight(1.2), s.TextColor(tint), s.MinWidth(0), s.SingleLine(true))
			}
			if more > 0 {
				caption(fmt.Sprintf("+%d lines", more), colors.muted)
			}
		})
	case call.Kind == agent.KindCommand && call.Output != "":
		lines, more := limitLines(call.Output, callOutputLines)
		box(func() {
			mono(lines, colors.text)
			failedExit := call.ExitCode != nil && *call.ExitCode != 0
			if more == 0 && !failedExit {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				if more > 0 {
					caption(fmt.Sprintf("+%d lines", more), colors.muted)
				}
				ui.Row().Style(s.Grow(1))
				if failedExit {
					caption(fmt.Sprintf("Exit code %d", *call.ExitCode), s.Palette.Danger)
				}
			})
		})
	default:
		box(func() {
			for i, part := range []struct{ title, text string }{{"Input", call.Input}, {"Result", call.Output}} {
				if part.text == "" {
					continue
				}
				if i > 0 && call.Input != "" {
					ui.Row().Style(s.Width(s.Fill), s.Height(1), s.Background(colors.line))
				}
				lines, more := limitLines(part.text, callOutputLines)
				caption(part.title, colors.muted)
				mono(lines, colors.text)
				if more > 0 {
					caption(fmt.Sprintf("+%d lines", more), colors.muted)
				}
			}
		})
	}
}

// Lines of a call's output and diff that show before "+N lines".
const (
	callOutputLines = 4
	callDiffLines   = 8
)

// limitLines keeps the first limit lines of text and counts the rest.
func limitLines(text string, limit int) (kept string, more int) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) <= limit {
		return strings.Join(lines, "\n"), 0
	}
	return strings.Join(lines[:limit], "\n"), len(lines) - limit
}

// toolIcon shows what kind of tool a call is.
func toolIcon(call *agent.Call) *ui.SVG {
	switch call.Kind {
	case agent.KindCommand:
		return lucide.Terminal()
	case agent.KindRead:
		return lucide.FileText()
	case agent.KindSearch:
		return lucide.Search()
	case agent.KindWeb:
		return lucide.Globe()
	case agent.KindFetch:
		return lucide.Link()
	case agent.KindEdit:
		if createsFile(call) {
			return lucide.FilePlus()
		}
		return lucide.FilePenLine()
	case agent.KindMCP:
		return lucide.Plug()
	case agent.KindSkill:
		return lucide.WandSparkles()
	case agent.KindDesign:
	}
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

// agentDivider is a centred label between two rules: the line that closes a
// turn or marks where its context changed.
func agentDivider(label string, colors agentPalette) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.Grow(1), s.Height(1), s.Background(colors.line))
		components.Text(label).Style(style12(colors.muted))
		ui.Row().Style(s.Grow(1), s.Height(1), s.Background(colors.line))
	})
}

// agentOutcome closes a turn that did not finish: a failed turn shows its
// error above the divider.
func agentOutcome(message agentchat.Message, colors agentPalette) {
	switch message.Ended {
	case agentchat.Stopped:
		label := "You stopped the agent"
		if message.Took > 0 {
			label = "You stopped after " + formatTook(message.Took)
		}
		agentDivider(label, colors)
	case agentchat.Failed:
		agentError(message.Error, "\n", colors)
		agentDivider("The agent stopped", colors)
	}
}
