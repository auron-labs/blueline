package editor

// The live bar docked above the composer: what the running turn is doing, or
// what it waits on the person for, while its latest step is out of view.

import (
	"blueline/internal/agent"
	"blueline/internal/textfmt"
	"math"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// liveBarSlack is how far back the transcript is scrolled before its latest
// row counts as out of view.
const liveBarSlack = 28

type liveStatus struct {
	blocked        bool // the agent itself waits for an answer
	action, detail string
}

// liveStatus is what the running turn does now, with how its sub-agents stand,
// or the request it is blocked on.
func (p *agentPanel) liveStatus() liveStatus {
	for _, perm := range p.turn.Pending {
		if perm.Request.Parent != "" {
			continue
		}
		asked := perm.Request.Title
		if action := requestedAction(perm.Request); action != "" {
			asked = textfmt.Capitalise(action)
		}
		return liveStatus{blocked: true, action: "Waiting for you", detail: asked}
	}
	running, waiting := 0, 0
	for _, step := range p.turn.Steps {
		if step.Call == nil || !step.Call.Subagent {
			continue
		}
		switch p.laneState(step.Call, true) {
		case laneRunning:
			running++
		case laneWaiting:
			waiting++
		case laneDone, laneFailed, laneStopped:
		}
	}
	return liveStatus{action: p.currentAction(), detail: subagentTally(running, waiting)}
}

// currentAction names the agent's own latest work in progress.
func (p *agentPanel) currentAction() string {
	for i := len(p.turn.Steps) - 1; i >= 0; i-- {
		step := &p.turn.Steps[i]
		if step.Thinking {
			return "Thinking"
		}
		call := step.Call
		if call == nil || call.Status != agent.ToolRunning || call.Parent != "" || call.Subagent || step.Asking {
			continue
		}
		if call.Description != "" {
			return call.Description
		}
		return strings.TrimSpace(callLabel(call) + " " + call.Detail)
	}
	return "Working"
}

// subagentTally is "2 sub-agents running, 1 needs you", or empty when none is
// running or waiting.
func subagentTally(running, waiting int) string {
	agents := func(n int) string { return textfmt.Count(n, "sub-agent", "sub-agents") }
	switch {
	case running > 0 && waiting > 0:
		return agents(running) + " running, " + needsYou(waiting)
	case running > 0:
		return agents(running) + " running"
	case waiting > 0:
		return agents(waiting) + " " + textfmt.Plural(waiting, "needs you", "need you")
	}
	return ""
}

// agentLiveBar shows over the foot of the transcript that scroll tracks.
func (a *editorApp) agentLiveBar(scroll *ui.ScrollState, colors agentPalette) {
	p := a.panel()
	ui.Show(live(func() bool { return p.running && scroll.MaxY()-scroll.Y() > liveBarSlack }), func() {
		clock := turnClock(p.turn.Started)
		// The strip behind the bar keeps the transcript from showing below it.
		dock := ui.Row().Key("live-bar").Style(s.Position(s.Absolute), s.Left(0), s.Right(10), s.Bottom(0), s.Padding(6, 6, 8, 16), s.Background(colors.bg))
		dock.Children(func() { a.liveBar(scroll, clock, colors) })
	})
}

func (a *editorApp) liveBar(scroll *ui.ScrollState, clock *ui.Signal[time.Time], colors agentPalette) {
	p := a.panel()
	ui.Row().Style(s.Width(s.Fill), s.Padding(8, 8, 8, 12), s.Gap(8), s.Align(s.Center), s.Radius(10), s.Background(colors.raised), s.Shadow(s.BoxShadow{Y: 6, Blur: 16, Color: s.RGBA(0, 0, 0, .4)})).Children(func() {
		ui.DynamicOn(live(p.liveStatus), func(status liveStatus) {
			icon, tint := lucide.LoaderCircle(), colors.accent
			if status.blocked {
				icon, tint = lucide.Hand(), colors.warning
			}
			ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Gap(8), s.Align(s.Center)).Children(func() {
				components.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(tint))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					components.Text(status.action).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.SingleLine(true))
					if status.detail != "" {
						components.Text(status.detail).Style(s.FontSize(12), s.TextColor(colors.secondary), s.SingleLine(true))
					}
				})
			})
		})
		ui.Text(runningTime(clock, p.turn.Started)).Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.muted), s.NoShrink(true), s.SingleLine(true))
		outlinedIconButton(appPalette(), lucide.ArrowDown(), "Jump to the latest step").OnClick(func() { scroll.ScrollTo(0, math.MaxFloat32) })
	})
}
