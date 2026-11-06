package editor

// agent_turn.go groups the tool calls of one in-app agent turn. Calls carry
// the turn's token as their client ID. The first change to each design
// records its BeforeAgent version, and every change to it merges into one
// undo step.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"penpoc/internal/history"
	"penpoc/internal/pen"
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

// createDesign adds a design to the turn's project and opens it, so that
// the agent can edit it and the user can see and undo the edits.
func (h *toolHost) createDesign(turn *agentTurn, payload json.RawMessage) (any, error) {
	if turn == nil || turn.project == nil {
		return nil, errors.New("create_design is available to the Agent panel for designs in a Penpoc project")
	}
	if h.openDesign == nil {
		return nil, errors.New("create_design needs the Penpoc editor")
	}
	var p struct {
		Name         string `json:"name"`
		DesignSystem string `json:"designSystem"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || strings.TrimSpace(p.Name) == "" {
		return nil, errors.New("create_design: name required")
	}
	name := strings.TrimSpace(p.Name)
	var path string
	var err error
	if p.DesignSystem == "" {
		path, err = projects.CreateNamedDesign(*turn.project, name)
	} else {
		path, err = createDesignUsingSystem(*turn.project, name, p.DesignSystem)
	}
	if err != nil {
		return nil, err
	}
	opened, err := h.openDesign(path)
	if err != nil {
		return nil, fmt.Errorf("created %s but could not open it: %w", path, err)
	}
	return map[string]any{"ok": true, "filePath": opened}, nil
}

func createDesignUsingSystem(project projects.Project, name, system string) (string, error) {
	designs, err := projects.DiscoverDesigns(project)
	if err != nil {
		return "", err
	}
	var available []string
	for _, design := range designs {
		if !design.System || design.Err != nil {
			continue
		}
		base := strings.TrimSuffix(filepath.Base(design.Path), ".pen")
		base = strings.TrimSuffix(base, ".lib")
		if strings.EqualFold(system, design.Name) || strings.EqualFold(system, base) || strings.EqualFold(system, filepath.Base(design.Path)) {
			source, err := pen.ReadDesignSystem(design.Path)
			if err != nil {
				return "", err
			}
			return projects.CreateNamedDesignUsingSystem(project, name, design.Path, projects.DefaultModes(source))
		}
		available = append(available, design.Name)
	}
	return "", fmt.Errorf("design system %q not found in this project; available: %s", system, strings.Join(available, ", "))
}
