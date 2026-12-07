package editor

// Rendering of what the agent said, thought and did during a turn.

import (
	"blueline/internal/agent"
	"fmt"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/markdown"
)

// agentFeedView draws a turn's activity as agentFeed lays it out.
func (a *editorApp) agentFeedView(c *ui.Context, steps []agentStep, key string, running, folded bool, colors agentPalette, md *markdown.Options) {
	for _, item := range agentFeed(steps, running, folded) {
		k := c.Key(fmt.Sprintf("%s-step-%d", key, item.steps[0]))
		switch item.kind {
		case feedMessage:
			text, _ := linkDesigns(steps[item.steps[0]].text, a.nav.designs, false)
			markdown.View(k, text, md).FillWidth()
		case feedWork:
			agentWork(k, item, steps, colors)
		case feedCall:
			agentCall(k, &steps[item.steps[0]], colors)
		case feedSubagents:
			group := make([]*agentStep, len(item.steps))
			for i, s := range item.steps {
				group[i] = &steps[s]
			}
			a.agentSubagents(k, group, steps, colors)
		case feedPlan:
			agentPlan(k, &steps[item.steps[0]], item.compact, colors)
		case feedNotice:
			agentNotice(k, steps[item.steps[0]].notice, colors)
		case feedPermission:
			trace := steps[item.steps[0]].permission
			agentPermissionDone(k, trace, subagentLabel(steps, trace.Parent), colors)
		}
	}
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

// agentWork is a group of calls and thoughts: one summary line that opens to
// its rows. While the turn works in it, the collapsed group shows its latest
// step beneath the summary.
func agentWork(c *ui.Context, item feedItem, steps []agentStep, colors agentPalette) {
	g, first := item.group, &steps[item.steps[0]]
	if g.calls == 0 && len(item.steps) == 1 {
		agentThought(c, first, colors, false)
		return
	}
	open := first.groupOpen
	label, more := g.summary(true)
	// Two clauses and the "+N more" fit the 360px sidebar's row beside its
	// three icons and gaps up to about 245px.
	shown := label
	if more > 0 {
		shown += fmt.Sprintf(" +%d more", more)
	}
	if w, _ := c.MeasureText(0, ui.Span{Text: shown, Size: 13}); w > 245 {
		label, more = g.summary(false)
	}
	var status *ui.SVG
	statusTint := colors.muted
	switch {
	case g.failed:
		status, statusTint = lucide.CircleX(), c.Theme().Danger
	case g.live && open:
		status, statusTint = lucide.LoaderCircle(), colors.accent
	case !g.live:
		status = lucide.Check()
	}
	chevron, action := lucide.ChevronRight(), "Show steps: "
	if open {
		chevron, action = lucide.ChevronDown(), "Hide steps: "
	}
	labelTint := colors.secondary
	if g.live {
		labelTint = colors.text
	}
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		components.Button(c.Key("toggle"), "", components.ButtonGhost).Label(action + label).FillWidth().Height(24).Padding(0).Radius(6).Justify(ui.Start).
			OnClick(func() { first.groupOpen = !first.groupOpen }).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.SquareStack()).Size(14, 14).TextColor(colors.muted)
				components.Text(c, label).FontSize(13).TextColor(labelTint).MinWidth(0).Shrink(1).SingleLine()
				if more > 0 {
					components.Text(c, fmt.Sprintf("+%d more", more)).FontSize(13).TextColor(colors.muted).Shrink(0).SingleLine()
				}
				components.Icon(c, chevron).Size(12, 12).TextColor(colors.muted)
				ui.Row(c).Grow(1)
				if status != nil {
					components.Icon(c, status).Size(12, 12).TextColor(statusTint)
				}
			})
		})
		if !open && !g.live {
			return
		}
		shown := item.steps
		if !open {
			shown = shown[len(shown)-1:]
		}
		ui.Column(c).FillWidth().Gap(2).Padding(2, 0, 2, 12).Border(1, colors.outline).BorderWidth(0, 0, 0, 1).Children(func() {
			for _, i := range shown {
				k := c.Key(fmt.Sprintf("row-%d", i))
				if steps[i].thought {
					agentThought(k, &steps[i], colors, true)
				} else {
					agentCall(k, &steps[i], colors)
				}
			}
		})
	})
}

// agentThought is the agent's reasoning: open while it arrives, then
// collapsed to how long it took. Inside a group its text sits under the row
// without a rail of its own.
func agentThought(c *ui.Context, step *agentStep, colors agentPalette, nested bool) {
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
		body := ui.Column(c).FillWidth().Padding(2, 0, 2, 12)
		if !nested {
			body.Border(1, colors.outline).BorderWidth(0, 0, 0, 1)
		}
		body.Children(func() {
			markdown.View(c, strings.TrimSpace(step.text), quiet).FillWidth()
		})
	})
}

// agentCall is one tool call on a row: what it does, what it acts on and how
// it stands. A row with something to show opens to it; a failed call starts
// open on its error.
func agentCall(c *ui.Context, step *agentStep, colors agentPalette) {
	call := step.call
	failed := call.Status == agent.ToolFailed
	canOpen := failed || call.Output != "" || call.Diff != "" || call.Input != ""
	open := canOpen && step.toggled != failed
	label, labelTint := callLabel(call), colors.text
	status, tint := lucide.LoaderCircle(), colors.accent
	switch call.Status {
	case agent.ToolDone:
		status, tint, labelTint = lucide.Check(), colors.muted, colors.secondary
	case agent.ToolFailed:
		status, tint, labelTint = lucide.CircleX(), c.Theme().Danger, colors.secondary
	case agent.ToolRunning:
	}
	row := func(status *ui.SVG, tint ui.Color) {
		ui.Row(c).FillWidth().Height(24).Gap(8).AlignItems(ui.Center).Children(func() {
			components.Icon(c, toolIcon(call)).Size(14, 14).TextColor(colors.muted)
			components.Text(c, label).FontSize(13).TextColor(labelTint).Shrink(0).SingleLine()
			if call.Detail != "" {
				components.Text(c, call.Detail).Font(monoFont).FontSize(12).TextColor(colors.muted).MinWidth(0).Shrink(1).SingleLine()
			}
			ui.Row(c).Grow(1)
			if call.Kind == agent.KindEdit {
				if call.Added > 0 {
					components.Text(c, fmt.Sprintf("+%d", call.Added)).Font(monoFont).FontSize(12).TextColor(c.Theme().Success).Shrink(0).SingleLine()
				}
				if call.Removed > 0 {
					components.Text(c, fmt.Sprintf("\u2212%d", call.Removed)).Font(monoFont).FontSize(12).TextColor(c.Theme().Danger).Shrink(0).SingleLine()
				}
			}
			components.Icon(c, status).Size(12, 12).TextColor(tint)
		})
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		if !canOpen {
			row(status, tint)
			return
		}
		action := "Show details of "
		if open {
			action = "Hide details of "
		}
		toggle := components.Button(c.Key("toggle"), "", components.ButtonGhost).Label(action + label).FillWidth().Height(24).Padding(0).Radius(6).Justify(ui.Start).
			OnClick(func() { step.toggled = !step.toggled })
		switch {
		case open:
			status, tint = lucide.ChevronDown(), colors.muted
		case toggle.Hovered():
			status, tint = lucide.ChevronRight(), colors.muted
		}
		toggle.Children(func() { row(status, tint) })
		if open {
			callDetails(c, call, colors)
		}
	})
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
		if call.Name == "WebFetch" {
			return verb("Fetching", "Fetched")
		}
		return verb("Searching the web", "Searched the web")
	case agent.KindEdit:
		if createsFile(call) {
			return verb("Creating", "Created")
		}
		return verb("Editing", "Edited")
	case agent.KindSkill:
		return verb("Using skill", "Used skill")
	case agent.KindMCP:
		return call.Server + " \u00b7 " + strings.TrimPrefix(call.Name, "mcp__"+call.Server+"__")
	case agent.KindDesign:
		return call.Label()
	}
	return verb("Using tool", "Used tool")
}

// createsFile reports whether an edit writes a new file: the Write tool,
// which changed no existing line.
func createsFile(call *agent.Call) bool { return call.Name == "Write" && call.Removed == 0 }

// callDetails is what an opened call shows: its error, its change, its output
// or its input and result.
func callDetails(c *ui.Context, call *agent.Call, colors agentPalette) {
	box := func(children func()) {
		ui.Column(c).FillWidth().Padding(8, 12).Gap(6).Radius(6).Background(colors.raised).Children(children)
	}
	mono := func(text string, tint ui.Color) {
		components.Text(c, text).Font(monoFont).FontSize(12).LineHeight(1.2).TextColor(tint).MinWidth(0).Wrap()
	}
	caption := func(text string, tint ui.Color) {
		components.Text(c, text).FontSize(12).TextColor(tint).SingleLine()
	}
	switch {
	case call.Error != "" || call.Status == agent.ToolFailed && call.Output == "" && call.Diff == "" && call.Input == "":
		details := call.Error
		if details == "" {
			details = "The tool call failed."
		}
		ui.Row(c).FillWidth().Padding(8, 12).Gap(8).Radius(6).Background(colors.raised).Children(func() {
			components.Icon(c, lucide.CircleX()).Size(14, 14).TextColor(c.Theme().Danger)
			components.Text(c, details).Font(monoFont).FontSize(12).LineHeight(1.5).TextColor(colors.secondary).Grow(1).MinWidth(0).Wrap()
		})
	case call.Diff != "":
		lines, more := limitLines(call.Diff, callDiffLines)
		box(func() {
			for _, line := range strings.Split(lines, "\n") {
				tint := colors.secondary
				switch {
				case strings.HasPrefix(line, "@@"):
					tint = colors.muted
				case strings.HasPrefix(line, "+"):
					tint = c.Theme().Success
				case strings.HasPrefix(line, "-"):
					tint = c.Theme().Danger
				}
				components.Text(c, line).Font(monoFont).FontSize(12).LineHeight(1.2).TextColor(tint).MinWidth(0).SingleLine()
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
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				if more > 0 {
					caption(fmt.Sprintf("+%d lines", more), colors.muted)
				}
				ui.Row(c).Grow(1)
				if failedExit {
					caption(fmt.Sprintf("Exit code %d", *call.ExitCode), c.Theme().Danger)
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
					ui.Row(c).FillWidth().Height(1).Background(colors.line)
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
		if call.Name == "WebFetch" {
			return lucide.Link()
		}
		return lucide.Globe()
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

// agentWorked is the divider above a finished turn's reply: how long the
// agent worked and how many tools it used, opening the steps it took.
func agentWorked(c *ui.Context, message *agentMessage, colors agentPalette) {
	label := "Steps"
	if message.took > 0 {
		label = "Worked for " + formatTook(message.took)
	}
	row := func() {
		var chevron *ui.SVG
		if len(message.Steps) > 0 {
			chevron = lucide.ChevronRight()
			if message.open {
				chevron = lucide.ChevronDown()
			}
		}
		agentDivider(c, label, chevron, colors)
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

// agentDivider is a centred label between two rules, with an optional chevron
// after it: the line that closes a turn or marks where its context changed.
func agentDivider(c *ui.Context, label string, chevron *ui.SVG, colors agentPalette) {
	ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Row(c).Grow(1).Height(1).Background(colors.line)
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			components.Text(c, label).FontSize(12).TextColor(colors.muted).SingleLine()
			if chevron != nil {
				components.Icon(c, chevron).Size(12, 12).TextColor(colors.muted)
			}
		})
		ui.Row(c).Grow(1).Height(1).Background(colors.line)
	})
}

// agentOutcome closes a turn that did not finish: a failed turn shows its
// error above the divider.
func agentOutcome(c *ui.Context, message *agentMessage, colors agentPalette) {
	switch message.ended {
	case endStopped:
		label := "You stopped the agent"
		if message.took > 0 {
			label = "You stopped after " + formatTook(message.took)
		}
		agentDivider(c, label, nil, colors)
	case endFailed:
		agentError(c, message.endErr, "\n", colors)
		agentDivider(c, "The agent stopped", nil, colors)
	}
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
