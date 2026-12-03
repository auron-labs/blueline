package webapp

// agent.go runs the turns of a tab's agent panel on this machine, where the
// agents are installed. The tab builds the request as the app does; the server
// starts the agent with its MCP server relaying to a socket of its own, whose
// tool calls run in the tab that holds the project. The turn's activity and
// permission requests stream back to the tab as JSON lines.

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/toolbus"
	"blueline/internal/toolhost"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"github.com/auron-labs/mygo-framework/v2/logging"
)

var errNotInBrowser = errors.New("this project is not open in a Blueline browser tab")

// turnMessage is one line of a turn's stream; exactly one part is set.
type turnMessage struct {
	Event        *agent.Event      `json:"event,omitempty"`
	Session      string            `json:"session,omitempty"`
	Permission   *agent.Permission `json:"permission,omitempty"`
	PermissionID string            `json:"permissionId,omitempty"`
	Done         bool              `json:"done,omitempty"`
	Reply        string            `json:"reply,omitempty"`
	Error        string            `json:"error,omitempty"`
}

// agentTools serves the private socket the agents of tabs' turns call tools
// on; the shared socket may be the app's, which would refuse a project a tab
// holds. A call carries its turn's token as the client ID, as in the app, and
// runs in the tab that started the turn.
func (s *Server) agentTools(clientID, projectRoot, name string, payload json.RawMessage) (json.RawMessage, error) {
	s.mu.Lock()
	sess := s.turnTabs[clientID]
	s.mu.Unlock()
	if sess == nil {
		return nil, errNotInBrowser
	}
	return s.relay(sess, &call{ClientID: clientID, Root: projectRoot, Name: name, Payload: payload})
}

// provider finds the installed agent by name, detecting agents again when it
// is not among those found last.
func (s *Server) provider(name string, detect bool) (agent.Provider, error) {
	s.mu.Lock()
	providers := s.providers
	s.mu.Unlock()
	if detect || providers == nil {
		found, err := agent.DetectProviders()
		if err != nil {
			return agent.Provider{}, err
		}
		s.mu.Lock()
		s.providers, providers = found, found
		s.mu.Unlock()
	}
	for _, p := range providers {
		if p.Name == name {
			return p, nil
		}
	}
	if !detect {
		return s.provider(name, true)
	}
	return agent.Provider{}, fmt.Errorf("%s is not installed on the computer serving Blueline", name)
}

func (s *Server) agentProviders(w http.ResponseWriter, _ *http.Request, _ *session) {
	providers, err := agent.DetectProviders()
	if err != nil {
		writeJSON(w, map[string]any{"error": err.Error()})
		return
	}
	s.mu.Lock()
	s.providers = providers
	s.mu.Unlock()
	names := make([]string, len(providers))
	for i, p := range providers {
		names[i] = p.Name
	}
	writeJSON(w, map[string]any{"names": names})
}

func (s *Server) agentOptions(w http.ResponseWriter, r *http.Request, _ *session) {
	var in struct {
		Provider string `json:"provider"`
		Dir      string `json:"dir"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	provider, err := s.provider(in.Provider, false)
	if err == nil {
		var options agent.Options
		options, err = provider.Options(r.Context(), in.Dir)
		if err == nil {
			writeJSON(w, map[string]any{"options": options}) //nolint:contextcheck // writeJSON only writes the response
			return
		}
	}
	writeJSON(w, map[string]any{"error": err.Error()}) //nolint:contextcheck // writeJSON only writes the response
}

func (s *Server) closeAgentSession(w http.ResponseWriter, r *http.Request, _ *session) {
	var in struct {
		Conversation string `json:"conversation"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	agent.CloseSession(in.Conversation)
	w.WriteHeader(http.StatusNoContent)
}

// agentTurn runs one turn for the tab and streams it back. The turn stops
// when the tab cancels the request or its session ends.
func (s *Server) agentTurn(w http.ResponseWriter, r *http.Request, sess *session) {
	var in struct {
		Provider string        `json:"provider"`
		Request  agent.Request `json:"request"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil { //nolint:musttag // agent.Request's field names are the wire format; both ends are this code
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req := in.Request
	token := req.Tools.Env[toolhost.AgentTurnEnv]
	if token == "" {
		http.Error(w, "the turn has no token", http.StatusBadRequest)
		return
	}
	root := ble.CanonicalDocumentPath(req.Tools.Env[toolhost.ProjectRootEnv])
	s.mu.Lock()
	held := sess.locks[root] != nil
	s.mu.Unlock()
	if !held {
		http.Error(w, errNotInBrowser.Error(), http.StatusForbidden)
		return
	}
	for _, image := range req.Images {
		if !s.files.allows(image) {
			http.Error(w, "an attachment is outside your Blueline projects", http.StatusForbidden)
			return
		}
	}
	provider, err := s.provider(in.Provider, false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	command, err := toolhost.CLIPath()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	req.Tools.Command, req.Tools.Args = command, []string{"mcp"}
	req.Tools.Env = map[string]string{
		toolhost.AgentTurnEnv:   token,
		toolhost.ProjectRootEnv: root,
		toolhost.ToolSocketEnv:  s.toolSock,
	}

	// A conversation keeps its token, and an agent kept between turns keeps
	// its MCP server, so the token stays the tab's after the turn; the tab
	// refuses calls between turns.
	s.mu.Lock()
	s.turnTabs[token] = sess
	s.mu.Unlock()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		select {
		case <-sess.closed:
			cancel()
		case <-ctx.Done():
		}
	}()
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	var writeMu sync.Mutex
	send := func(m turnMessage) {
		writeMu.Lock()
		defer writeMu.Unlock()
		if err := json.NewEncoder(w).Encode(m); err != nil { //nolint:musttag // agent.Event's field names are the wire format; both ends are this code
			return // the tab went away; ctx ends the turn
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
	req.OnEvent = func(e agent.Event) { send(turnMessage{Event: &e}) }
	req.OnSession = func(id string) { send(turnMessage{Session: id}) }
	req.Permit = func(ctx context.Context, p agent.Permission) (agent.Decision, error) {
		return s.askTab(ctx, send, p)
	}
	reply, err := provider.Run(ctx, req)
	done := turnMessage{Done: true, Reply: reply}
	if err != nil {
		shown := err
		if diagnostic := (*agent.DiagnosticError)(nil); errors.As(err, &diagnostic) {
			logging.ReportUnexpected(ctx, slog.Default(), "Server.agentTurn", "webapp", fmt.Errorf("serve: agent turn: %w", err))
			shown = diagnostic.Err
		}
		done.Error = shown.Error()
	}
	send(done)
}

// askTab sends a permission request down the turn's stream and waits for the
// tab's decision.
func (s *Server) askTab(ctx context.Context, send func(turnMessage), p agent.Permission) (agent.Decision, error) {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	id := hex.EncodeToString(raw[:])
	reply := make(chan agent.Decision, 1)
	s.mu.Lock()
	s.permits[id] = reply
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.permits, id)
		s.mu.Unlock()
	}()
	send(turnMessage{Permission: &p, PermissionID: id})
	select {
	case d := <-reply:
		return d, nil
	case <-ctx.Done():
		return agent.Deny, ctx.Err() //nolint:wrapcheck // the turn's own cancellation
	}
}

func (s *Server) agentPermit(w http.ResponseWriter, r *http.Request, _ *session) {
	var in struct {
		ID       string         `json:"id"`
		Decision agent.Decision `json:"decision"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	reply := s.permits[in.ID]
	s.mu.Unlock()
	if reply != nil {
		select {
		case reply <- in.Decision:
		default:
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// serveAgentTools starts the socket the agents of tabs' turns call tools on.
func (s *Server) serveAgentTools(sock string) error {
	ln, err := toolbus.ServeSocket(s.agentTools, sock)
	if err != nil {
		return err
	}
	s.toolSock, s.stopTools = sock, func() {
		if err := ln.Close(); err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "Server.serveAgentTools", "webapp", err)
		}
	}
	return nil
}
