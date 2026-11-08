package editor

// agent_turn.go groups the tool calls of one in-app agent turn. Calls carry
// the turn's token as their client ID. The first change to each design
// records its BeforeAgent version, and every change to it merges into one
// undo step. A turn is also the scope of its session: it may only reach the
// designs of its own project, and a project runs at most one turn at a time.

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"

	"penpoc/internal/agent"
	"penpoc/internal/history"
	"penpoc/internal/projects"
)

// agentTurnEnv names the environment variable that carries a turn's token to
// `penpoc mcp`, which sends it as the client ID.
const agentTurnEnv = "PENPOC_AGENT_TURN"

type agentTurn struct {
	token   string
	project *projects.Project // nil when the design is outside a project
	design  string            // the design the turn started from; the whole scope when project is nil
	changed map[*session]bool
	paths   []string                                       // changed designs in first-change order
	ask     func(agent.Permission) (agent.Decision, error) // asks the user in the turn's panel
}

// scopeKey identifies what a turn may reach: its project, or for a design
// outside any project, that design alone.
func scopeKey(project *projects.Project, design string) string {
	if project != nil {
		return canonicalDocumentPath(project.Path)
	}
	return canonicalDocumentPath(design)
}

func (t *agentTurn) scopeKey() string { return scopeKey(t.project, t.design) }

// allows reports whether path is a design this turn may use.
func (t *agentTurn) allows(path string) bool {
	if t.project == nil {
		return canonicalDocumentPath(path) == canonicalDocumentPath(t.design)
	}
	return pathInProject(*t.project, path)
}

// scopeName describes the turn's scope in errors.
func (t *agentTurn) scopeName() string {
	if t.project == nil {
		return "the design it was started from (" + t.design + ")"
	}
	return "project " + t.project.Name
}

// scopeError rejects a path outside the turn's scope.
func (t *agentTurn) scopeError(path string) error {
	return fmt.Errorf("%s is outside this agent's scope: this session may only use designs in %s", path, t.scopeName())
}

// projectBusy reports whether an agent turn is running in the scope of
// project (or of design, when it is outside a project).
func (h *toolHost) projectBusy(project *projects.Project, design string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := scopeKey(project, design)
	for _, turn := range h.turns {
		if turn.scopeKey() == key {
			return true
		}
	}
	return false
}

// invalidateSessions redraws every open design's window. Main thread only.
func (h *toolHost) invalidateSessions() {
	for _, s := range h.sessions {
		if s.invalidateFn != nil {
			s.invalidateFn()
		}
	}
}

// beginTurn starts an agent turn, refusing when its project already has one.
func (h *toolHost) beginTurn(project *projects.Project, design string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := scopeKey(project, design)
	for _, turn := range h.turns {
		if turn.scopeKey() == key {
			return "", fmt.Errorf("An agent is already working in %s. Wait for it to finish or stop it first.", (&agentTurn{project: project, design: design}).scopeName())
		}
	}
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])
	if h.turns == nil {
		h.turns = map[string]*agentTurn{}
	}
	h.turns[token] = &agentTurn{token: token, project: project, design: design, changed: map[*session]bool{}}
	return token, nil
}

// askInTurn lets the turn ask the user for a decision through its panel.
func (h *toolHost) askInTurn(token string, ask func(agent.Permission) (agent.Decision, error)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if turn := h.turns[token]; turn != nil {
		turn.ask = ask
	}
}

// endTurn forgets the turn and returns the designs it changed.
func (h *toolHost) endTurn(token string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	turn := h.turns[token]
	delete(h.turns, token)
	if h.endedTurns == nil {
		h.endedTurns = map[string]bool{}
	}
	h.endedTurns[token] = true
	if turn == nil {
		return nil
	}
	return turn.paths
}

// editInTurn runs an editing tool for an agent turn: all the turn's edits to a
// design are one undo step, and the design's state before the turn is kept.
func (h *toolHost) editInTurn(turn *agentTurn, path string, s *session, edit func() (any, error)) (any, error) {
	var before []byte
	if !turn.changed[s] {
		var err error
		if before, err = s.doc.Bytes(); err != nil {
			return nil, err
		}
	}
	s.ws.Coalesce("agent:" + turn.token)
	defer s.ws.Coalesce("")
	result, err := edit()
	if err != nil || before == nil {
		return result, err
	}
	after, afterErr := s.doc.Bytes()
	if afterErr != nil || string(after) == string(before) {
		return result, afterErr
	}
	turn.changed[s] = true
	turn.paths = append(turn.paths, path)
	if h.recordVersion != nil {
		h.recordVersion(path, before, history.BeforeAgent)
	}
	return result, nil
}
