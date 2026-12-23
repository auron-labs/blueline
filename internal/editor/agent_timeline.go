package editor

// The shape of a turn's timeline in the Agent panel: the header above the
// turn's activity, the rows that activity is laid out on and their clocks.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/textfmt"
	"fmt"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// turnClock ticks on each whole second of a turn running since started. Every
// time in the live feed reads it, so they redraw together and only then.
func turnClock(started time.Time) *ui.Signal[time.Time] {
	clock, c := ui.NewSignal(time.Now()), ui.Current()
	var cancel func()
	var tick func()
	schedule := func() { cancel = c.After(time.Second-time.Since(started)%time.Second, tick) }
	tick = func() {
		clock.Set(time.Now())
		schedule()
	}
	schedule()
	ui.OnCleanup(func() { cancel() })
	return clock
}

// runningTime is the time since started, as clock reads it.
func runningTime(clock *ui.Signal[time.Time], started time.Time) func() string {
	return func() string { return formatClock(clock.Get().Sub(started)) }
}

// fixedTime is the time something took, or nil when it was under a second or
// not measured.
func fixedTime(took time.Duration) func() string {
	if took < time.Second {
		return nil
	}
	return func() string { return formatClock(took) }
}

// formatClock is a duration as "0:48", or "1:02:03" past an hour.
func formatClock(d time.Duration) string {
	s := int(d / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// stepsSpan is the time from the first of a finished group's steps starting to
// the last finishing, zero when a step was not timed.
func stepsSpan(steps []agentchat.Step, group []int) time.Duration {
	var first, last time.Time
	for _, i := range group {
		started := steps[i].Started
		if started.IsZero() {
			return 0
		}
		if first.IsZero() || started.Before(first) {
			first = started
		}
		if ended := started.Add(steps[i].Took); ended.After(last) {
			last = ended
		}
	}
	return last.Sub(first)
}

// turnHeader is the ruled line that heads a turn's activity.
func turnHeader(colors agentPalette, children func()) {
	ui.Row().Style(s.Width(s.Fill), s.Height(32), s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colors.line)).Children(children)
}

// liveTurnHeader heads the running turn: what it is doing, for how long, and
// how many steps it has taken or what waits on the person.
func (a *editorApp) liveTurnHeader(clock *ui.Signal[time.Time], colors agentPalette) {
	p := a.panel()
	ui.DynamicOn(live(p.turnProgress), func(progress turnProgress) {
		icon, tint, label := lucide.LoaderCircle(), colors.accent, "Working"
		if progress.asked {
			icon, tint, label = lucide.Hand(), colors.warning, "Waiting for you"
		}
		turnHeader(colors, func() {
			components.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(tint))
			components.Text(label).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.SingleLine(true))
			ui.Text(runningTime(clock, p.turn.Started)).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.secondary), s.SingleLine(true))
			ui.Row().Style(s.Grow(1))
			switch {
			case !progress.asked && progress.waiting > 0:
				components.Text(needsYou(progress.waiting)).Style(s.FontSize(12), s.TextColor(colors.warning), s.SingleLine(true))
			case progress.background > 0:
				components.Text(fmt.Sprintf("%d in background", progress.background)).Style(s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true))
			case progress.steps > 0:
				components.Text(fmt.Sprintf("Step %d", progress.steps)).Style(s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true))
			}
		})
	})
}

// turnProgress is what the running turn's header shows: whether the agent
// asked the person something, how many sub-agents wait on them, how many
// calls run in the background and how many calls the agent made.
type turnProgress struct {
	asked                      bool
	waiting, background, steps int
}

func (p *agentPanel) turnProgress() turnProgress {
	var progress turnProgress
	waiting := map[string]bool{}
	for _, perm := range p.turn.Pending {
		if perm.Request.Parent == "" {
			progress.asked = true
		} else {
			waiting[perm.Request.Parent] = true
		}
	}
	progress.waiting = len(waiting)
	for _, step := range p.turn.Steps {
		if step.Call == nil {
			continue
		}
		if step.Call.Parent == "" {
			progress.steps++
		}
		if step.Call.Background && step.Call.Status == agent.ToolRunning {
			progress.background++
		}
	}
	return progress
}

// needsYou is "1 needs you" or "2 need you".
func needsYou(n int) string { return textfmt.Count(n, "needs you", "need you") }

// agentWorked heads a finished turn: how long the agent worked and when it
// finished, opening the steps it took.
func agentWorked(message *agentchat.Message, colors agentPalette) {
	label := "Steps"
	if message.Took > 0 {
		label = "Worked for " + formatTook(message.Took)
	}
	header := func(chevron *ui.SVG) {
		turnHeader(colors, func() {
			components.Text(label).Style(s.FontSize(13), s.TextColor(colors.secondary), s.SingleLine(true))
			if chevron != nil {
				components.Icon(chevron).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
			}
			ui.Row().Style(s.Grow(1))
			if !message.At.IsZero() {
				components.Text(message.At.Local().Format("15:04")).Style(s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true))
			}
		})
	}
	if len(message.Steps) == 0 {
		header(nil)
		return
	}
	chevron, action := lucide.ChevronRight(), "Show steps: "
	if message.Open {
		chevron, action = lucide.ChevronDown(), "Hide steps: "
	}
	components.Button("", components.ButtonGhost).Key("worked").Label(action+label).Style(s.Width(s.Fill), s.Height(32), s.Padding(0), s.Radius(0), s.Justify(s.Start)).
		OnClick(func() { message.Open = !message.Open }).Children(func() { header(chevron) })
}

// timelineToggle is the button around a timeline row that opens to more.
func timelineToggle(label string, toggle func()) ui.Element {
	return components.Button("", components.ButtonGhost).Key("toggle").Label(label).Style(s.Width(s.Fill), s.Height(28), s.Padding(0), s.Radius(6), s.Justify(s.Start)).OnClick(toggle)
}

// timelineRow is the line of a group, of a call on its own or of a sub-agent
// that did not finish: what it was, the chevron that opens it, if it does, and
// how long it took, if known. after follows the label.
func timelineRow(colors agentPalette, icon *ui.SVG, iconTint s.Color, label string, labelTint s.Color, chevron *ui.SVG, elapsed func() string, after func()) {
	ui.Row().Style(s.Width(s.Fill), s.Height(28), s.Gap(8), s.Align(s.Center)).Children(func() {
		components.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(iconTint))
		components.Text(label).Style(s.FontSize(13), s.TextColor(labelTint), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(after)
		if chevron != nil {
			components.Icon(chevron).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
		}
		ui.Row().Style(s.Grow(1))
		if elapsed != nil {
			ui.Text(elapsed).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.muted), s.NoShrink(true), s.SingleLine(true))
		}
	})
}

// timelineGuide sets what a group or sub-agent holds beside a rule under its
// icon.
func timelineGuide(colors agentPalette, gap float32, children func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 6)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(0, 0, 0, 15), s.Gap(gap), s.BorderWidth(0, 0, 0, 1), s.BorderColor(colors.line)).Children(children)
	})
}
