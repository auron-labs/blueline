package editor

// agent_turn.go groups the tool calls of one in-app agent turn. Calls carry
// the turn's token as their client ID. The first change to each design
// records its BeforeAgent version, and every change to it merges into one
// undo step.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"

	"penpoc/internal/history"
	"penpoc/internal/projects"
)

// agentTurnEnv names the environment variable that carries a turn's token to
// `penpoc mcp`, which sends it as the client ID.
const agentTurnEnv = "PENPOC_AGENT_TURN"

type agentTurn struct {
	token   string
	project *projects.Project // nil when the design is outside a project
	changed map[*session]bool
	paths   []string // changed designs in first-change order
}

func (h *toolHost) beginTurn(project *projects.Project) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])
	if h.turns == nil {
		h.turns = map[string]*agentTurn{}
	}
	h.turns[token] = &agentTurn{token: token, project: project, changed: map[*session]bool{}}
	return token
}

// endTurn forgets the turn and returns the designs it changed.
func (h *toolHost) endTurn(token string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	turn := h.turns[token]
	delete(h.turns, token)
	if turn == nil {
		return nil
	}
	return turn.paths
}

// executeInTurn runs execute for an agent turn.
func (h *toolHost) executeInTurn(turn *agentTurn, path string, s *session, payload json.RawMessage) (any, error) {
	var before []byte
	if !turn.changed[s] {
		var err error
		if before, err = s.doc.Bytes(); err != nil {
			return nil, err
		}
	}
	s.ws.Coalesce("agent:" + turn.token)
	defer s.ws.Coalesce("")
	result, err := s.executeTool(payload, "Agent changes")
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
