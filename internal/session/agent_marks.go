package session

import (
	"blueline/internal/ble"
	"slices"
	"time"
)

const (
	maxAgentMarks = 48 // a call touching more layers keeps its latest
	// AgentMarkLife is how long a mark stays on the canvas.
	AgentMarkLife = 1600 * time.Millisecond
)

// AgentMark is one layer an agent touched: a document node id or an instance
// path, resolved against the layout only when drawn so deleted layers are skipped.
type AgentMark struct {
	ID    string
	Write bool
	At    time.Time
}

// MarkAgent records that an agent touched the layers with these ids, as a
// read or a write, and redraws their marks.
func (s *Session) MarkAgent(write bool, ids ...string) {
	now := time.Now()
	for _, id := range ids {
		if id == "" {
			continue
		}
		if write && !slices.Contains(s.agentWrites, id) {
			s.agentWrites = append(s.agentWrites, id)
		}
		w := write
		for i, m := range s.agentMarks {
			if m.ID == id {
				w = w || m.Write // a layer read after being changed still reads as changed
				s.agentMarks = append(s.agentMarks[:i], s.agentMarks[i+1:]...)
				break
			}
		}
		s.agentMarks = append(s.agentMarks, AgentMark{id, w, now})
	}
	if over := len(s.agentMarks) - maxAgentMarks; over > 0 {
		s.agentMarks = append(s.agentMarks[:0], s.agentMarks[over:]...)
	}
	s.agentResolved = nil
	if len(s.agentMarks) > 0 {
		s.Redraw()
	}
}

// TakeAgentWrites returns the layers agents changed since the previous call,
// which unlike their marks do not expire.
func (s *Session) TakeAgentWrites() []string {
	ids := s.agentWrites
	s.agentWrites = nil
	return ids
}

// LiveAgentMarks drops expired marks and returns their layers, resolved
// against the current layout. A layer that no longer exists is skipped.
func (s *Session) LiveAgentMarks(now time.Time) (live []AgentMark, layers []*ble.Expanded) {
	kept := s.agentMarks[:0]
	for _, m := range s.agentMarks {
		if now.Sub(m.At) < AgentMarkLife {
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
		laid := s.Layout()
		s.agentResolved = make([]*ble.Expanded, len(kept))
		for i, m := range kept {
			s.agentResolved[i] = laid.Find(m.ID)
		}
		s.agentResolvedGen = s.layoutGen
	}
	return kept, s.agentResolved
}
