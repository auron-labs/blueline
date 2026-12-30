package editor

// The one line that says how the running turn stands, and the clock its times
// read.

import (
	"blueline/internal/agent"
	"blueline/internal/textfmt"
	"fmt"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/components/chat"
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
	return func() string { return formatTook(clock.Get().Sub(started)) }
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

// status is the line under the running turn's latest step: how long the agent
// has worked, or that it waits for the person, and how its sub-agents stand.
func (t *transcript) status(clock *ui.Signal[time.Time]) {
	progress := ui.NewMemo(func() turnProgress {
		t.activity.Get()
		return t.p.turnProgress()
	})
	started := t.p.turn.Started
	ui.DynamicOn(progress.Get, func(progress turnProgress) {
		ui.Row().Key("status").Style(s.Width(s.Fill), s.Height(24), s.Gap(8), s.Align(s.Center)).Children(func() {
			label := style12(t.colors.muted)
			switch {
			case progress.stopping:
				chat.WorkingDots()
				components.Text("Stopping…").Style(s.FontSize(13), s.TextColor(t.colors.secondary), s.SingleLine(true))
			case progress.asked:
				components.Icon(lucide.Hand()).Style(s.Width(14), s.Height(14), s.TextColor(t.colors.warning))
				components.Text("Waiting for you").Style(s.FontSize(13), s.FontWeight(500), s.TextColor(t.colors.text), s.SingleLine(true))
			default:
				chat.WorkingDots()
				elapsed := runningTime(clock, started)
				ui.Text(func() string { return "Working for " + elapsed() }).Style(s.FontSize(13), s.TextColor(t.colors.secondary), s.SingleLine(true))
				if progress.waiting > 0 {
					components.Text(needsYou(progress.waiting)).Style(label, s.TextColor(t.colors.warning))
				}
			}
			if progress.background > 0 {
				components.Text(fmt.Sprintf("%d in background", progress.background)).Style(label)
			}
		})
	})
}

// turnProgress is what the running turn's status line shows: whether it is
// being stopped, whether the agent asked the person something, how many sub-agents wait on them and how many
// calls run in the background.
type turnProgress struct {
	stopping            bool
	asked               bool
	waiting, background int
}

func (p *agentPanel) turnProgress() turnProgress {
	progress := turnProgress{stopping: p.stopping}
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
		if step.Call != nil && step.Call.Background && step.Call.Status == agent.ToolRunning {
			progress.background++
		}
	}
	return progress
}

// needsYou is "1 needs you" or "2 need you".
func needsYou(n int) string { return textfmt.Count(n, "needs you", "need you") }

// style12 is a short label's 12pt text in tint, on one line.
func style12(tint s.Color) s.Attr {
	return s.Of(s.FontSize(12), s.TextColor(tint), s.NoShrink(true), s.SingleLine(true))
}

// agentSpinner is the turning ring beside something in progress.
func agentSpinner(label string, size float32) {
	components.Spinner(components.SpinnerRing).Label(label).Style(s.Width(size), s.Height(size))
}
