package editor

// agent_presence.go: the brief canvas highlight on layers an agent tool call
// read or changed. It is session state drawn with the selection chrome, so it
// never reaches the document, undo history, exports or screenshots.

import (
	"blueline/internal/session"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// drawAgentActivity outlines layers the agent just touched, fading out. Reads
// are a thin outline; changes add a tint. It asks for frames only while marks
// are alive.
func (cv *canvas) drawAgentActivity(p *ui.Painter, r ui.Rect) {
	now := p.Now()
	marks, layers := cv.LiveAgentMarks(now)
	if len(marks) == 0 {
		return
	}
	teal := func(a float32) s.Color { return s.RGBA(13, 148, 136, a) }
	for i, m := range marks {
		e := layers[i]
		if e == nil {
			continue
		}
		b, ok := cv.layout().Boxes.Get(e)
		if !ok {
			continue
		}
		box := cv.scrRect(b)
		if box.X >= r.W || box.Y >= r.H || box.X+box.W <= 0 || box.Y+box.H <= 0 {
			continue
		}
		fade := float32(1)
		if !cv.sh.prefs.ReduceMotion {
			fade = 1 - float32(max(now.Sub(m.At), 0))/float32(session.AgentMarkLife)
		}
		if m.Write {
			if cv.chainOf(e).Identity() {
				p.Fill(box, teal(0.12*fade), 0)
			}
			cv.outlineNode(p, e, teal(0.9*fade), 2)
		} else {
			cv.outlineNode(p, e, teal(0.55*fade), 1)
		}
		// Right-aligned, clear of the frame name the canvas draws at the left.
		chip := ui.Rect{X: box.X + box.W - 38, Y: box.Y - 15, W: 38, H: 14}
		p.Fill(chip, teal(0.9*fade), 3)
		p.RichText(chip.X+6, chip.Y+1, chip.W, ui.Span{Text: "Agent", Style: s.Of(s.FontSize(10), s.Font("Inter"), s.TextColor(s.RGBA(255, 255, 255, fade)))})
	}
	if cv.sh.prefs.ReduceMotion {
		p.RepaintAfter(marks[0].At.Add(session.AgentMarkLife).Sub(now))
		return
	}
	p.AnimationFrameRate(30)
}
