package toolhost

// agent_turn.go groups the tool calls of one in-app agent turn. Calls carry
// the turn's token as their client ID. The first change to each design
// records its BeforeAgent version, and every change to it merges into one
// undo step. A turn is also the scope of its session: it may only reach the
// designs of its own project, and a project runs at most one turn at a time.

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/implementation"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolspec"
	"context"
	"crypto/rand"
	"fmt"
	"log/slog"
	"slices"

	"github.com/auron-labs/mygo/framework/logging"
)

// AgentTurnEnv names the environment variable that carries a turn's token to
// `blueline-cli mcp`, which sends it as the client ID.
const AgentTurnEnv = "BLUELINE_AGENT_TURN"

// ProjectRootEnv carries the turn's project folder to `blueline-cli mcp`, which
// offers the tracking tools only if that project tracks implementation. It is
// set, empty, for a design outside a project.
const ProjectRootEnv = "BLUELINE_PROJECT_ROOT"

// ToolSocketEnv names the tool socket `blueline-cli mcp` relays to, for agents
// started by a headless run, which serves its own rather than the app's.
const ToolSocketEnv = "BLUELINE_TOOL_SOCKET"

// Change is a design an agent turn changed, with the screens in it that the
// turn's execute calls touched.
type Change struct {
	Path    string
	Screens []string // ids of top-level layers, set when the turn ends
	// Before is the design as it was before the turn's first change, and Layers
	// the top-level layers that differ from it, set when the turn ends.
	Before *ble.Document
	Layers []ble.LayerChange
}

type agentTurn struct {
	token   string
	project *projects.Project                              // nil when the design is outside a project
	design  string                                         // the design the turn started from; the whole scope when project is nil
	changed map[*session.Session]*Change                   // changed designs by session
	changes []*Change                                      // the same, in first-change order
	granted []string                                       // files outside the project the turn created and may use (see create_library)
	ask     func(agent.Permission) (agent.Decision, error) // asks the user in the turn's panel
}

// scopeKey identifies what a turn may reach: its project, or for a design
// outside any project, that design alone.
func scopeKey(project *projects.Project, design string) string {
	if project != nil {
		return docpath.Canonical(project.Path)
	}
	return docpath.Canonical(design)
}

func (t *agentTurn) scopeKey() string { return scopeKey(t.project, t.design) }

// grant lets the turn reach path although it is outside its scope.
func (t *agentTurn) grant(path string) {
	t.granted = append(t.granted, docpath.Canonical(path))
}

func (t *agentTurn) allows(path string) bool {
	if slices.Contains(t.granted, docpath.Canonical(path)) {
		return true
	}
	if t.project == nil {
		return docpath.Canonical(path) == docpath.Canonical(t.design)
	}
	return t.project.Contains(path)
}

func (t *agentTurn) scopeName() string {
	if t.project == nil {
		return "the design it was started from (" + t.design + ")"
	}
	return "project " + t.project.Name
}

func (t *agentTurn) scopeError(path string) error {
	return fmt.Errorf("%s is outside this agent's scope: this session may only use designs in %s", path, t.scopeName())
}

// ProjectBusy reports whether an agent turn is running in the scope of
// project (or of design, when it is outside a project).
func (h *Host) ProjectBusy(project *projects.Project, design string) bool {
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

// InvalidateSessions redraws every open design, so windows waiting on a turn
// notice that it ended.
func (h *Host) InvalidateSessions() {
	for _, s := range h.sessions {
		s.Redraw()
	}
}

// TurnStart is what differs between the panel and the CLI when they start a turn.
type TurnStart struct {
	Project *projects.Project
	Design  string
	System  *ble.DesignSystemContext
	// Libraries are the component libraries the design imports.
	Libraries []ble.LibraryContext
	WorkDir   string
	Messages  []Message
	Request   string
	// Selection, Skill and Designs are the panel's; the CLI has none. Designs
	// are the ones the request references.
	Selection []Layer
	Skill     *Skill
	Designs   []string
	Images    []string
	Model     string
	Effort    string
	// Conversation keeps the agent's session alive between turns under this
	// key, with SessionID the one to resume (see agent.Request). Token is the
	// conversation's, the same on every turn: a kept agent launches its MCP
	// server once, so the turn's token cannot change under it. Calls carrying
	// it are refused between turns.
	Conversation string
	SessionID    string
	Token        string
	OnSession    func(id string)
	// Socket is the tool socket the agent's MCP server relays to; empty for
	// the running app's.
	Socket  string
	Permit  agent.Permit
	OnEvent func(agent.Event)
}

// StartTurn registers a turn and builds the provider request for it. It fails
// before registering anything, so an error leaves no turn behind; after it
// succeeds the caller must run the request and call EndTurn on the token.
// ctx scopes the turn's permission prompts.
func (h *Host) StartTurn(ctx context.Context, t TurnStart) (string, agent.Request, error) {
	prepared, err := PrepareTurn(t) //nolint:contextcheck // prompt building does bounded file IO without a request context
	if err != nil {
		return "", agent.Request{}, err
	}
	return h.BeginTurn(ctx, prepared)
}

// PreparedTurn is a turn that is ready to begin.
type PreparedTurn struct {
	start   TurnStart
	request agent.Request // but for the environment, which carries the turn's token
}

// PrepareTurn does the file IO of StartTurn, off the thread that owns the
// host's turns. BeginTurn does the rest on it.
func PrepareTurn(t TurnStart) (PreparedTurn, error) {
	executable, err := CLIPath()
	if err != nil {
		return PreparedTurn{}, err
	}
	prompt, history, err := buildAgentPrompt(t)
	if err != nil {
		return PreparedTurn{}, err
	}
	tracking := t.Project != nil && implementation.Enabled(t.Project.Path)
	return PreparedTurn{start: t, request: agent.Request{
		Prompt: prompt, Images: t.Images, Dir: t.WorkDir, Model: t.Model, Effort: t.Effort,
		Instructions: toolspec.AgentInstructions, History: history,
		Conversation: t.Conversation, SessionID: t.SessionID, OnSession: t.OnSession,
		Tools:   agent.ToolServer{Command: executable, Args: []string{"mcp"}, Tools: toolNames(tracking)},
		Permit:  t.Permit,
		OnEvent: t.OnEvent,
	}}, nil
}

// BeginTurn registers a prepared turn, as StartTurn does.
func (h *Host) BeginTurn(ctx context.Context, p PreparedTurn) (string, agent.Request, error) {
	t := p.start
	token, err := h.beginTurnAs(t.Token, t.Project, t.Design)
	if err != nil {
		return "", agent.Request{}, err
	}
	h.askInTurn(token, func(request agent.Permission) (agent.Decision, error) { return t.Permit(ctx, request) })
	env := map[string]string{AgentTurnEnv: token, ProjectRootEnv: ""}
	if t.Project != nil {
		env[ProjectRootEnv] = t.Project.Path
	}
	if t.Socket != "" {
		env[ToolSocketEnv] = t.Socket
	}
	request := p.request
	request.Tools.Env = env
	return token, request, nil
}

// beginTurnAs begins a turn under token, a conversation's, or under a new one
// when token is empty. A token returns to use when its next turn begins.
func (h *Host) beginTurnAs(token string, project *projects.Project, design string) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := scopeKey(project, design)
	for _, turn := range h.turns {
		if turn.scopeKey() == key {
			return "", fmt.Errorf("An agent is already working in %s. Wait for it to finish or stop it first.", (&agentTurn{project: project, design: design}).scopeName()) //nolint:revive,staticcheck // shown as is in the agent panel
		}
	}
	if token == "" {
		token = rand.Text()
	}
	delete(h.endedTurns, token)
	if h.turns == nil {
		h.turns = map[string]*agentTurn{}
	}
	h.turns[token] = &agentTurn{token: token, project: project, design: design, changed: map[*session.Session]*Change{}}
	return token, nil
}

func (h *Host) askInTurn(token string, ask func(agent.Permission) (agent.Decision, error)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if turn := h.turns[token]; turn != nil {
		turn.ask = ask
	}
}

// EndTurn ends the turn with token and returns the designs it changed, in
// first-change order. Later calls carrying the token are refused.
func (h *Host) EndTurn(token string) []Change {
	h.mu.Lock()
	defer h.mu.Unlock()
	turn := h.turns[token]
	delete(h.turns, token)
	if h.endedTurns == nil {
		h.endedTurns = map[string]bool{}
	}
	h.endedTurns[token] = true
	delete(h.helpers, token)
	if turn == nil {
		return nil
	}
	for s, change := range turn.changed {
		change.Screens = screensAmong(s, change.Screens)
		layers, err := ble.ChangedLayers(change.Before, s.Doc)
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "Host.EndTurn", "toolhost", fmt.Errorf("list the changes to %s: %w", change.Path, err))
		}
		change.Layers = layers
	}
	var changes []Change
	for _, change := range turn.changes {
		changes = append(changes, *change)
	}
	return changes
}

// screensAmong keeps the ids that are screens the canvas still shows.
func screensAmong(s *session.Session, ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	laid := s.Layout()
	return slices.DeleteFunc(ids, func(id string) bool {
		e := laid.Find(id)
		if e == nil || !e.Screen() {
			return true
		}
		_, shown := laid.Boxes.Get(e)
		return !shown
	})
}
