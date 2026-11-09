package editor

// agent_presence.go: the brief canvas highlight on layers an agent tool call
// read or changed. It is session state drawn with the selection chrome, so it
// never reaches the document, undo history, exports or screenshots.

import (
	"time"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

const (
	maxAgentMarks = 48 // a call touching more layers keeps its latest
	agentMarkLife = 1600 * time.Millisecond
)

// agentMark is one layer an agent touched: a document node id or an instance
// path, resolved against the layout only when drawn so deleted layers are skipped.
type agentMark struct {
	id    string
	write bool
	at    time.Time
}

// markAgent highlights ids for a moment. Main thread only, like every tool call.
func (s *session) markAgent(write bool, ids ...string) {
	now := time.Now()
	for _, id := range ids {
		if id == "" {
			continue
		}
		w := write
		for i, m := range s.agentMarks {
			if m.id == id {
				w = w || m.write // a layer read after being changed still reads as changed
				s.agentMarks = append(s.agentMarks[:i], s.agentMarks[i+1:]...)
				break
			}
		}
		s.agentMarks = append(s.agentMarks, agentMark{id, w, now})
	}
	if over := len(s.agentMarks) - maxAgentMarks; over > 0 {
		s.agentMarks = append(s.agentMarks[:0], s.agentMarks[over:]...)
	}
	s.agentResolved = nil
	if s.invalidateFn != nil && len(s.agentMarks) > 0 {
		s.invalidateFn()
	}
}

// liveAgentMarks drops expired marks and returns their layers, resolved
// against the current layout. A layer that no longer exists is skipped.
func (s *session) liveAgentMarks(now time.Time) (live []agentMark, layers []*pen.Expanded) {
	kept := s.agentMarks[:0]
	for _, m := range s.agentMarks {
		if now.Sub(m.at) < agentMarkLife {
			kept = append(kept, m)
		}
	}
	if len(kept) != len(s.agentMarks) {
		s.agentResolved = nil
	}
	s.agentMarks = kept
	if len(kept) == 0 {
		return nil, nil
	}
	if s.agentResolved == nil || s.agentResolvedGen != s.layoutGen {
		idx := newLayoutIndex(s.boxes, s.roots)
		s.agentResolved = make([]*pen.Expanded, len(kept))
		for i, m := range kept {
			s.agentResolved[i] = idx.find(s.doc, m.id)
		}
		s.agentResolvedGen = s.layoutGen
	}
	return kept, s.agentResolved
}

// drawAgentActivity outlines layers the agent just touched, fading out. Reads
// are a thin outline; changes add a tint. It asks for frames only while marks
// are alive.
func (s *session) drawAgentActivity(p *ui.Painter, r ui.Rect) {
	now := p.Now()
	marks, layers := s.liveAgentMarks(now)
	if len(marks) == 0 {
		return
	}
	teal := func(a float32) ui.Color { return ui.RGBA(13, 148, 136, a) }
	for i, m := range marks {
		e := layers[i]
		if e == nil {
			continue
		}
		b, ok := s.boxes[e]
		if !ok {
			continue
		}
		box := s.scrRect(b)
		if box.X >= r.W || box.Y >= r.H || box.X+box.W <= 0 || box.Y+box.H <= 0 {
			continue
		}
		fade := float32(1)
		if !appPrefs.ReduceMotion {
			fade = 1 - float32(max(now.Sub(m.at), 0))/float32(agentMarkLife)
		}
		if m.write {
			if s.xchainOf(e).identity() {
				p.Fill(box, teal(0.12*fade), 0)
			}
			s.outlineNode(p, e, teal(0.9*fade), 2)
		} else {
			s.outlineNode(p, e, teal(0.55*fade), 1)
		}
		// Right-aligned, clear of the frame name the canvas draws at the left.
		chip := ui.Rect{X: box.X + box.W - 38, Y: box.Y - 15, W: 38, H: 14}
		p.Fill(chip, teal(0.9*fade), 3)
		p.RichText(chip.X+6, chip.Y+1, chip.W, ui.Span{Text: "Agent", Size: 10, Font: "Inter", Color: ui.RGBA(255, 255, 255, fade)})
	}
	if appPrefs.ReduceMotion {
		p.After(marks[0].at.Add(agentMarkLife).Sub(now)) // marks are oldest first
		return
	}
	p.AnimationFrameRate(30)
}
