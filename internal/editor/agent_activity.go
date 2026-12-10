package editor

// Rendering of what the agent said, thought and did during a turn.

import (
	"blueline/internal/agent"
	"encoding/binary"
	"fmt"
	"hash/maphash"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/markdown"
)

// agentFeedView draws a turn's activity as agentFeed lays it out.
func (a *editorApp) agentFeedView(steps []agentStep, key string, running, folded bool, colors agentPalette, md *markdown.Options) {
	for _, item := range agentFeed(steps, running, folded) {
		switch item.kind {
		case feedMessage:
			text, _ := linkDesigns(steps[item.steps[0]].text, a.nav.designs, false)
			markdown.View(text, md).Key(fmt.Sprintf("%s-step-%d", key, item.steps[0])).Style(style.Width(style.Fill))
		case feedWork:
			agentWork(item, steps, colors)
		case feedCall:
			agentCall(&steps[item.steps[0]], colors)
		case feedSubagents:
			group := make([]*agentStep, len(item.steps))
			for i, s := range item.steps {
				group[i] = &steps[s]
			}
			a.agentSubagents(group, steps, colors)
		case feedPlan:
			agentPlan(&steps[item.steps[0]], item.compact, colors)
		case feedNotice:
			agentNotice(steps[item.steps[0]].notice, colors)
		case feedPermission:
			trace := steps[item.steps[0]].permission
			agentPermissionDone(trace, subagentLabel(steps, trace.Parent), colors)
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
func agentWork(item feedItem, steps []agentStep, colors agentPalette) {
	g, first := item.group, &steps[item.steps[0]]
	if g.calls == 0 && len(item.steps) == 1 {
		agentThought(first, colors, false)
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
	if ui.ShapeText(shown, style.Of(style.FontSize(13), style.Font("Inter")), 0).Width > 245 {
		label, more = g.summary(false)
	}
	var status *ui.SVG
	statusTint := colors.muted
	switch {
	case g.failed:
		status, statusTint = lucide.CircleX(), style.Palette.Danger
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
	ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
		components.Button("", components.ButtonGhost).Key("toggle").Label(action+label).Style(style.Width(style.Fill), style.Height(24), style.Padding(0), style.Radius(6), style.Justify(style.Start)).
			OnClick(func() { first.groupOpen = !first.groupOpen }).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon(lucide.SquareStack()).Style(style.Width(14), style.Height(14), style.TextColor(colors.muted))
				components.Text(label).Style(style.FontSize(13), style.TextColor(labelTint), style.MinWidth(0), style.Shrink(1), style.SingleLine(true))
				if more > 0 {
					components.Text(fmt.Sprintf("+%d more", more)).Style(style.FontSize(13), style.TextColor(colors.muted), style.NoShrink(true), style.SingleLine(true))
				}
				components.Icon(chevron).Style(style.Width(12), style.Height(12), style.TextColor(colors.muted))
				ui.Row().Style(style.Grow(1))
				if status != nil {
					components.Icon(status).Style(style.Width(12), style.Height(12), style.TextColor(statusTint))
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
		ui.Column().Style(style.Width(style.Fill), style.Gap(2), style.Padding(2, 0, 2, 12), style.BorderWidth(0, 0, 0, 1), style.BorderColor(colors.outline)).Children(func() {
			for _, i := range shown {
				if steps[i].thought {
					agentThought(&steps[i], colors, true)
				} else {
					agentCall(&steps[i], colors)
				}
			}
		})
	})
}

// agentThought is the agent's reasoning: open while it arrives, then
// collapsed to how long it took. Inside a group its text sits under the row
// without a rail of its own.
func agentThought(step *agentStep, colors agentPalette, nested bool) {
	open := step.thinking != step.toggled
	label, tint := "Thinking…", colors.secondary
	if !step.thinking {
		label, tint = "Thought for "+formatTook(step.took), colors.muted
	}
	chevron := lucide.ChevronRight()
	if open {
		chevron = lucide.ChevronDown()
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		components.Button("", components.ButtonGhost).Key("toggle").Label(label).Style(style.Height(24), style.Padding(0, 4, 0, 0), style.Radius(6), style.Justify(style.Start)).
			OnClick(func() { step.toggled = !step.toggled }).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.Icon(lucide.Brain()).Style(style.Width(14), style.Height(14), style.TextColor(colors.muted))
				components.Text(label).Style(style.FontSize(13), style.TextColor(tint), style.SingleLine(true))
				components.Icon(chevron).Style(style.Width(12), style.Height(12), style.TextColor(colors.muted))
			})
		})
		if !open || strings.TrimSpace(step.text) == "" {
			return
		}
		quiet := &markdown.Options{ShareSelection: true, Theme: &markdown.Theme{FontSize: 13, LineHeight: 1.45, Text: colors.muted}}
		body := style.Of(style.Width(style.Fill), style.Padding(2, 0, 2, 12))
		if !nested {
			body = style.Of(body, style.BorderWidth(0, 0, 0, 1), style.BorderColor(colors.outline))
		}
		ui.Column().Style(body).Children(func() {
			markdown.View(strings.TrimSpace(step.text), quiet).Style(style.Width(style.Fill))
		})
	})
}

// agentCall is one tool call on a row: what it does, what it acts on and how
// it stands. A row with something to show opens to it; a failed call starts
// open on its error.
func agentCall(step *agentStep, colors agentPalette) {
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
		status, tint, labelTint = lucide.CircleX(), style.Palette.Danger, colors.secondary
	case agent.ToolRunning:
	}
	row := func(trailing func()) {
		ui.Row().Style(style.Width(style.Fill), style.Height(24), style.Gap(8), style.Align(style.Center)).Children(func() {
			components.Icon(toolIcon(call)).Style(style.Width(14), style.Height(14), style.TextColor(colors.muted))
			components.Text(label).Style(style.FontSize(13), style.TextColor(labelTint), style.NoShrink(true), style.SingleLine(true))
			if call.Detail != "" {
				components.Text(call.Detail).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(colors.muted), style.MinWidth(0), style.Shrink(1), style.SingleLine(true))
			}
			ui.Row().Style(style.Grow(1))
			if call.Kind == agent.KindEdit {
				if call.Added > 0 {
					components.Text(fmt.Sprintf("+%d", call.Added)).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(style.Palette.Success), style.NoShrink(true), style.SingleLine(true))
				}
				if call.Removed > 0 {
					components.Text(fmt.Sprintf("\u2212%d", call.Removed)).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(style.Palette.Danger), style.NoShrink(true), style.SingleLine(true))
				}
			}
			trailing()
		})
	}
	icon := func(svg *ui.SVG, tint style.Color) func() {
		return func() { components.Icon(svg).Style(style.Width(12), style.Height(12), style.TextColor(tint)) }
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		if !canOpen {
			row(icon(status, tint))
			return
		}
		action := "Show details of "
		if open {
			action = "Hide details of "
		}
		hovered := ui.NewSignal(false)
		toggle := components.Button("", components.ButtonGhost).Key("toggle").Label(action+label).Style(style.Width(style.Fill), style.Height(24), style.Padding(0), style.Radius(6), style.Justify(style.Start)).
			OnClick(func() { step.toggled = !step.toggled }).OnHover(hovered.Set)
		toggle.Children(func() {
			switch {
			case open:
				row(icon(lucide.ChevronDown(), colors.muted))
			default:
				row(func() { ui.Show(hovered.Get, icon(lucide.ChevronRight(), colors.muted), icon(status, tint)) })
			}
		})
		if open {
			callDetails(call, colors)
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
func callDetails(call *agent.Call, colors agentPalette) {
	box := func(children func()) {
		ui.Column().Style(style.Width(style.Fill), style.Padding(8, 12), style.Gap(6), style.Radius(6), style.Background(colors.raised)).Children(children)
	}
	mono := func(text string, tint style.Color) {
		components.Text(text).Style(style.Font(monoFont), style.FontSize(12), style.LineHeight(1.2), style.TextColor(tint), style.MinWidth(0))
	}
	caption := func(text string, tint style.Color) {
		components.Text(text).Style(style.FontSize(12), style.TextColor(tint), style.SingleLine(true))
	}
	switch {
	case call.Error != "" || call.Status == agent.ToolFailed && call.Output == "" && call.Diff == "" && call.Input == "":
		details := call.Error
		if details == "" {
			details = "The tool call failed."
		}
		ui.Row().Style(style.Width(style.Fill), style.Padding(8, 12), style.Gap(8), style.Radius(6), style.Background(colors.raised)).Children(func() {
			components.Icon(lucide.CircleX()).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Danger))
			components.Text(details).Style(style.Font(monoFont), style.FontSize(12), style.LineHeight(1.5), style.TextColor(colors.secondary), style.Grow(1), style.MinWidth(0))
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
					tint = style.Palette.Success
				case strings.HasPrefix(line, "-"):
					tint = style.Palette.Danger
				}
				components.Text(line).Style(style.Font(monoFont), style.FontSize(12), style.LineHeight(1.2), style.TextColor(tint), style.MinWidth(0), style.SingleLine(true))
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
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				if more > 0 {
					caption(fmt.Sprintf("+%d lines", more), colors.muted)
				}
				ui.Row().Style(style.Grow(1))
				if failedExit {
					caption(fmt.Sprintf("Exit code %d", *call.ExitCode), style.Palette.Danger)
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
					ui.Row().Style(style.Width(style.Fill), style.Height(1), style.Background(colors.line))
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
func agentWorked(message *agentMessage, colors agentPalette) {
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
		agentDivider(label, chevron, colors)
	}
	if len(message.Steps) == 0 {
		row()
		return
	}
	action := "Show steps: "
	if message.open {
		action = "Hide steps: "
	}
	components.Button("", components.ButtonGhost).Key("worked").Label(action+label).Style(style.Width(style.Fill), style.Height(24), style.Padding(0)).
		OnClick(func() { message.open = !message.open }).Children(row)
}

// agentDivider is a centred label between two rules, with an optional chevron
// after it: the line that closes a turn or marks where its context changed.
func agentDivider(label string, chevron *ui.SVG, colors agentPalette) {
	ui.Row().Style(style.Width(style.Fill), style.Gap(12), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Grow(1), style.Height(1), style.Background(colors.line))
		ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			components.Text(label).Style(style.FontSize(12), style.TextColor(colors.muted), style.SingleLine(true))
			if chevron != nil {
				components.Icon(chevron).Style(style.Width(12), style.Height(12), style.TextColor(colors.muted))
			}
		})
		ui.Row().Style(style.Grow(1), style.Height(1), style.Background(colors.line))
	})
}

// agentOutcome closes a turn that did not finish: a failed turn shows its
// error above the divider.
func agentOutcome(message *agentMessage, colors agentPalette) {
	switch message.ended {
	case endStopped:
		label := "You stopped the agent"
		if message.took > 0 {
			label = "You stopped after " + formatTook(message.took)
		}
		agentDivider(label, nil, colors)
	case endFailed:
		agentError(message.endErr, "\n", colors)
		agentDivider("The agent stopped", nil, colors)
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

// fingerprint summarises what the transcript shows of messages and steps, as
// flags, lengths and statuses, so that a view bound to it is made again when
// something changes and not otherwise. The text of a step only ever grows.
type fingerprint struct{ maphash.Hash }

var fingerprintSeed = maphash.MakeSeed()

func newFingerprint() *fingerprint {
	f := &fingerprint{}
	f.SetSeed(fingerprintSeed)
	return f
}

func (f *fingerprint) num(values ...int) {
	var b [binary.MaxVarintLen64]byte
	for _, v := range values {
		_, _ = f.Write(binary.AppendVarint(b[:0], int64(v)))
	}
}

func (f *fingerprint) flag(on bool) {
	if on {
		_ = f.WriteByte(1)
	} else {
		_ = f.WriteByte(0)
	}
}

func (f *fingerprint) str(s string) {
	_, _ = f.WriteString(s)
	_ = f.WriteByte(0)
}

func (f *fingerprint) steps(steps []agentStep) {
	for i := range steps {
		step := &steps[i]
		f.num(len(step.text), int(step.took))
		f.flag(step.thought)
		f.flag(step.thinking)
		f.flag(step.toggled)
		f.flag(step.groupOpen)
		if call := step.call; call != nil {
			f.str(call.ID)
			f.str(string(call.Status))
			f.num(len(call.Name), len(call.Description), len(call.Detail), len(call.Error), len(call.Input), len(call.Output), len(call.Diff), call.Added, call.Removed)
			if call.ExitCode != nil {
				f.num(*call.ExitCode)
			}
		}
		for _, entry := range step.plan {
			f.str(string(entry.Status))
			f.num(len(entry.Content))
		}
		if step.notice != nil {
			f.str(string(step.notice.Kind))
			f.num(len(step.notice.Text))
		}
		if step.permission != nil {
			f.num(int(step.permission.Decision), len(step.permission.Title), len(step.permission.Detail))
		}
	}
}

// designNames is what link rendering depends on besides the text.
func (a *editorApp) designNames(f *fingerprint) {
	for _, d := range a.nav.designs {
		f.str(d.Path)
	}
}

// messageKey changes when the message shows something else.
func (a *editorApp) messageKey(m *agentMessage) uint64 {
	f := newFingerprint()
	f.str(m.Role)
	f.str(string(m.ended))
	f.num(len(m.Text), len(m.endErr), int(m.took), len(m.Changed), int(m.at.UnixNano()))
	f.flag(m.open)
	f.flag(time.Since(m.copied) < copiedFor)
	f.steps(m.Steps)
	a.designNames(f)
	return f.Sum64()
}

// liveKey changes when the running turn's activity shows something else.
func (a *editorApp) liveKey() uint64 {
	p := a.panel()
	f := newFingerprint()
	f.steps(p.live)
	for _, perm := range p.pending {
		f.str(perm.request.Parent)
	}
	a.designNames(f)
	return f.Sum64()
}
