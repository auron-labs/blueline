package editor

// Rendering of what the agent said, thought and did during a turn.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/toolspec"
	"encoding/binary"
	"fmt"
	"hash/maphash"
	"reflect"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/markdown"
)

// agentFeedView draws a turn's activity as agentchat.Feed lays it out. clock ticks
// while the turn runs and is nil once it has ended.
func (a *editorApp) agentFeedView(steps []agentchat.Step, key string, clock *ui.Signal[time.Time], folded bool, colors agentPalette, md *markdown.Options) {
	for _, item := range agentchat.Feed(steps, clock != nil, folded) {
		a.agentFeedItem(item, steps, key, clock, colors, md)
	}
}

// liveFeedRow is one item of the running turn's feed, as a row of the live
// feed's ui.For: a row is made again only when what it shows changes.
type liveFeedRow struct {
	first int    // the item's first step, which keys the row
	shows uint64 // what the row shows
}

// liveFeedView is agentFeedView for the running turn. Activity streams in
// many times a second, and remaking a long turn's whole feed for each piece
// of it stalls the window, so only the items that changed are made again.
func (a *editorApp) liveFeedView(clock *ui.Signal[time.Time], colors agentPalette, md *markdown.Options) {
	p := a.panel()
	var feed []agentchat.FeedItem
	rows := live(func() []liveFeedRow {
		feed = agentchat.Feed(p.turn.Steps, true, false)
		// The rows' handlers hold pointers into p.live: when it moves, all of
		// them are made again.
		array := reflect.ValueOf(p.turn.Steps).Pointer()
		out := make([]liveFeedRow, len(feed))
		for i, item := range feed {
			f := newFingerprint()
			f.num(int(array), int(item.Kind))
			f.flag(item.Compact)
			if g := item.Group; g != nil {
				f.flag(g.Live)
				f.flag(g.Failed)
			}
			if item.Kind == agentchat.FeedSubagents || item.Kind == agentchat.FeedUnfinished || item.Kind == agentchat.FeedPermission {
				// These show the sub-agents' own calls and requests, which
				// are elsewhere in the turn.
				f.steps(p.turn.Steps)
				f.opened(p.turn.Steps)
				for _, perm := range p.turn.Pending {
					f.str(perm.Request.Parent)
				}
			} else {
				for _, i := range item.Steps {
					step := p.turn.Steps[i : i+1]
					f.num(i)
					f.steps(step)
					f.opened(step)
					// A permission step inserted before this one moves it
					// without moving the array, so the text itself tells
					// apart two that are the same length.
					f.str(step[0].Text)
				}
				a.designNames(f)
			}
			out[i] = liveFeedRow{first: item.Steps[0], shows: f.Sum64()}
		}
		return out
	})
	ui.For(rows, func(r liveFeedRow) int { return r.first }, func(r liveFeedRow) {
		for _, item := range feed {
			if item.Steps[0] == r.first {
				a.agentFeedItem(item, p.turn.Steps, "live", clock, colors, md)
				return
			}
		}
	})
}

// agentFeedItem draws one item of a turn's feed.
func (a *editorApp) agentFeedItem(item agentchat.FeedItem, steps []agentchat.Step, key string, clock *ui.Signal[time.Time], colors agentPalette, md *markdown.Options) {
	switch item.Kind {
	case agentchat.FeedMessage:
		text, _ := linkDesigns(steps[item.Steps[0]].Text, a.nav.designs, false)
		markdown.View(text, md).Key(fmt.Sprintf("%s-step-%d", key, item.Steps[0])).Style(style.Width(style.Fill))
	case agentchat.FeedWork:
		agentWork(item, steps, clock, colors)
	case agentchat.FeedCall:
		agentLoneCall(&steps[item.Steps[0]], clock, colors)
	case agentchat.FeedSubagents:
		group := make([]*agentchat.Step, len(item.Steps))
		for i, s := range item.Steps {
			group[i] = &steps[s]
		}
		a.agentSubagents(group, steps, clock, colors)
	case agentchat.FeedUnfinished:
		step := &steps[item.Steps[0]]
		agentUnfinished(step, subagentCalls(steps, step.Call.ID), colors)
	case agentchat.FeedPlan:
		agentPlan(&steps[item.Steps[0]], item.Compact, colors)
	case agentchat.FeedNotice:
		agentNotice(steps[item.Steps[0]].Notice, colors)
	case agentchat.FeedPermission:
		trace := steps[item.Steps[0]].Permission
		agentPermissionDone(trace, subagentLabel(steps, trace.Parent), colors)
	}
}

// idle reports whether the turn's live steps show nothing in progress: no
// thought arriving and no call running.
func idle(live []agentchat.Step) bool {
	for _, step := range live {
		if step.Thinking || step.Call != nil && step.Call.Status == agent.ToolRunning {
			return false
		}
	}
	return true
}

// agentWork is a group of calls and thoughts: one summary line that opens to
// its rows. The group the turn is working in, and one holding a failed call,
// start open.
func agentWork(item agentchat.FeedItem, steps []agentchat.Step, clock *ui.Signal[time.Time], colors agentPalette) {
	g, first := item.Group, &steps[item.Steps[0]]
	if g.Calls == 0 && len(item.Steps) == 1 {
		agentThought(first, colors, false)
		return
	}
	open := first.GroupOpen || (g.Live || g.Failed) && !first.GroupClosed
	icon, iconTint, labelTint := groupIcon(g), colors.muted, colors.secondary
	var label string
	var more int
	var elapsed func() string
	if g.Live {
		label, icon, iconTint = g.RunningSummary(), lucide.LoaderCircle(), colors.accent
		elapsed = runningTime(clock, first.Started)
	} else {
		label, more = g.Summary(true)
		// Two clauses and the "+N more" fit the 360px sidebar's row beside its
		// icons, gaps and time up to about 230px.
		shown := label
		if more > 0 {
			shown += fmt.Sprintf(" +%d more", more)
		}
		if ui.ShapeText(shown, style.Of(style.FontSize(13), style.Font("Inter")), 0).Width > 230 {
			label, more = g.Summary(false)
		}
		elapsed = fixedTime(stepsSpan(steps, item.Steps))
	}
	chevron, action := lucide.ChevronRight(), "Show steps: "
	if open {
		chevron, action, labelTint = lucide.ChevronDown(), "Hide steps: ", colors.text
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(2)).Children(func() {
		timelineToggle(action+label, func() { first.GroupOpen, first.GroupClosed = !open, open }).Children(func() {
			timelineRow(colors, icon, iconTint, label, labelTint, chevron, elapsed, func() {
				if more > 0 {
					components.Text(fmt.Sprintf("+%d more", more)).Style(style.FontSize(13), style.TextColor(colors.muted), style.NoShrink(true), style.SingleLine(true))
				}
			})
		})
		if !open {
			return
		}
		timelineGuide(colors, 2, func() {
			for _, i := range item.Steps {
				if steps[i].Thought {
					agentThought(&steps[i], colors, true)
				} else {
					agentCall(&steps[i], colors)
				}
			}
		})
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

// agentThought is the agent's reasoning: open while it arrives, then
// collapsed to how long it took. Inside a group its text sits under the row
// without a rail of its own.
func agentThought(step *agentchat.Step, colors agentPalette, nested bool) {
	open := step.Thinking != step.Toggled
	label, tint := "Thinking…", colors.secondary
	if !step.Thinking {
		label, tint = "Thought for "+formatTook(step.Took), colors.muted
	}
	chevron := lucide.ChevronRight()
	if open {
		chevron = lucide.ChevronDown()
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		components.Button("", components.ButtonGhost).Key("toggle").Label(label).Style(style.Height(24), style.Padding(0, 4, 0, 0), style.Radius(6), style.Justify(style.Start)).
			OnClick(func() { step.Toggled = !step.Toggled }).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.Icon(lucide.Brain()).Style(style.Width(14), style.Height(14), style.TextColor(colors.muted))
				components.Text(label).Style(style.FontSize(13), style.TextColor(tint), style.SingleLine(true))
				components.Icon(chevron).Style(style.Width(12), style.Height(12), style.TextColor(colors.muted))
			})
		})
		if !open || strings.TrimSpace(step.Text) == "" {
			return
		}
		quiet := &markdown.Options{ShareSelection: true, Theme: &markdown.Theme{FontSize: 13, LineHeight: 1.45, Text: colors.muted}}
		body := style.Of(style.Width(style.Fill), style.Padding(2, 0, 2, 12))
		if !nested {
			body = style.Of(body, style.BorderWidth(0, 0, 0, 1), style.BorderColor(colors.outline))
		}
		ui.Column().Style(body).Children(func() {
			markdown.View(strings.TrimSpace(step.Text), quiet).Style(style.Width(style.Fill))
		})
	})
}

// callOpen reports whether a call has details to show and whether they show. A
// failed call starts open on its error.
func callOpen(step *agentchat.Step) (canOpen, open bool) {
	call := step.Call
	failed := call.Status == agent.ToolFailed
	canOpen = failed || call.Output != "" || call.Diff != "" || call.Input != ""
	return canOpen, canOpen && step.Toggled != failed
}

// callTarget is what a call acts on and, for an edit, the lines it changed.
func callTarget(call *agent.Call, colors agentPalette) {
	if call.Detail != "" {
		components.Text(call.Detail).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(colors.muted), style.MinWidth(0), style.Shrink(1), style.SingleLine(true))
	}
	if call.Kind != agent.KindEdit {
		return
	}
	if call.Added > 0 {
		components.Text(fmt.Sprintf("+%d", call.Added)).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(style.Palette.Success), style.NoShrink(true), style.SingleLine(true))
	}
	if call.Removed > 0 {
		components.Text(fmt.Sprintf("\u2212%d", call.Removed)).Style(style.Font(monoFont), style.FontSize(12), style.TextColor(style.Palette.Danger), style.NoShrink(true), style.SingleLine(true))
	}
}

// agentCall is one tool call inside a group or a sub-agent: what it does, what
// it acts on and how it stands. A row with something to show opens to it.
func agentCall(step *agentchat.Step, colors agentPalette) {
	call := step.Call
	canOpen, open := callOpen(step)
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
			ui.Row().Style(style.Gap(8), style.Align(style.Center), style.MinWidth(0), style.Shrink(1)).Children(func() { callTarget(call, colors) })
			ui.Row().Style(style.Grow(1))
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
			OnClick(func() { step.Toggled = !step.Toggled }).OnHover(hovered.Set)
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

// agentLoneCall is a call that is in no group, on a line like a group's.
func agentLoneCall(step *agentchat.Step, clock *ui.Signal[time.Time], colors agentPalette) {
	call := step.Call
	canOpen, open := callOpen(step)
	label := callLabel(call)
	icon, iconTint, elapsed := toolIcon(call), colors.muted, fixedTime(step.Took)
	if call.Status == agent.ToolRunning && clock != nil {
		icon, iconTint, elapsed = lucide.LoaderCircle(), colors.accent, runningTime(clock, step.Started)
	}
	var chevron *ui.SVG
	action := "Show details of "
	switch {
	case open:
		chevron, action = lucide.ChevronDown(), "Hide details of "
	case canOpen:
		chevron = lucide.ChevronRight()
	}
	row := func() {
		timelineRow(colors, icon, iconTint, label, colors.secondary, chevron, elapsed, func() { callTarget(call, colors) })
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		if !canOpen {
			row()
			return
		}
		timelineToggle(action+label, func() { step.Toggled = !step.Toggled }).Children(row)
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
			for line := range strings.SplitSeq(lines, "\n") {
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
func agentOutcome(message *agentchat.Message, colors agentPalette) {
	switch message.Ended {
	case agentchat.Stopped:
		label := "You stopped the agent"
		if message.Took > 0 {
			label = "You stopped after " + formatTook(message.Took)
		}
		agentDivider(label, nil, colors)
	case agentchat.Failed:
		agentError(message.Error, "\n", colors)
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

func (f *fingerprint) steps(steps []agentchat.Step) {
	for i := range steps {
		step := &steps[i]
		f.num(len(step.Text), int(step.Took))
		f.flag(step.Thought)
		f.flag(step.Thinking)
		f.flag(step.Asking)
		if call := step.Call; call != nil {
			f.str(call.ID)
			f.str(string(call.Status))
			f.num(len(call.Name), len(call.Description), len(call.Detail), len(call.Error), len(call.Input), len(call.Output), len(call.Diff), call.Added, call.Removed)
			// Merge can reclassify a call or place it under a sub-agent without
			// changing any length above.
			f.str(string(call.Kind))
			f.str(call.Server)
			f.str(call.Parent)
			f.flag(call.Subagent)
			f.flag(call.Background)
			f.flag(call.Writes)
			f.num(len(call.Prompt))
			if call.ExitCode != nil {
				f.num(*call.ExitCode)
			}
		}
		for _, entry := range step.Plan {
			f.str(string(entry.Status))
			f.num(len(entry.Content))
		}
		if step.Notice != nil {
			f.str(string(step.Notice.Kind))
			f.num(len(step.Notice.Text))
		}
		if step.Permission != nil {
			f.num(int(step.Permission.Decision), len(step.Permission.Title), len(step.Permission.Detail))
		}
	}
}

// opened is which steps and groups the person has opened or closed.
func (f *fingerprint) opened(steps []agentchat.Step) {
	for i := range steps {
		f.flag(steps[i].Toggled)
		f.flag(steps[i].GroupOpen)
		f.flag(steps[i].GroupClosed)
	}
}

// designNames is what link rendering depends on besides the text.
func (a *editorApp) designNames(f *fingerprint) {
	for _, d := range a.nav.designs {
		f.str(d.Path)
	}
}

// messageKey changes when the message shows something else.
func (a *editorApp) messageKey(m *agentchat.Message) uint64 {
	f := newFingerprint()
	f.str(m.Role)
	f.str(string(m.Ended))
	f.num(len(m.Text), len(m.Error), int(m.Took), len(m.Changed), int(m.At.UnixNano()))
	f.flag(m.Open)
	f.flag(time.Since(m.Copied) < copiedFor)
	f.steps(m.Steps)
	f.opened(m.Steps)
	a.designNames(f)
	return f.Sum64()
}

// liveContentKey changes with what the running turn reports, and not when the
// person opens or closes part of it.
func (a *editorApp) liveContentKey() uint64 { return a.liveContent().Sum64() }

func (a *editorApp) liveContent() *fingerprint {
	p := a.panel()
	f := newFingerprint()
	f.steps(p.turn.Steps)
	for _, perm := range p.turn.Pending {
		f.str(perm.Request.Parent)
	}
	a.designNames(f)
	return f
}
