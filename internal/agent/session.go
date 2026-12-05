package agent

// An ACP agent's process and session can outlive a turn. A conversation that
// names itself in Request.Conversation keeps its session between turns, so the
// agent remembers the work and the next turn sends only the new request. The
// session closes when the conversation does (CloseSession), when the provider,
// model, folder or tool server changes, or after sitting idle. A session that
// is gone, for example after a restart, is resumed from its ID.

import (
	"blueline/internal/applog"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/logging"
	acp "github.com/caelis-labs/acp-go-sdk"
	"github.com/caelis-labs/acp-go-sdk/transport/stdio"
)

// idleTimeout is how long a kept session may wait for its next turn.
var idleTimeout = 10 * time.Minute

// keptSession is what the pool keeps of a session, whatever protocol the agent
// speaks: how to end it, whether it has already ended, and its turn state.
type keptSession struct {
	value       any    // the protocol's own session
	fingerprint string // what the session was started with; a turn that differs starts a new one
	key         string // the conversation it is kept for; empty when it ends with the turn
	stop        func(context.Context, error) error
	gone        func() bool // the agent process has exited
	busy        bool        // a turn is running
	closing     bool        // closed while a turn ran; it ends with the turn
	idle        *time.Timer
}

type acpSession struct {
	*keptSession
	provider   Provider
	process    *stdio.ClientProcess
	processCtx context.Context //nolint:containedctx // the process context lives for the whole agent session, not one request
	client     *agentACPClient
	id         acp.SessionId
	images     bool // the agent accepts reference images
	claude     bool // the agent takes its instructions as a system prompt
	remembers  bool // the session holds the conversation so far
}

var sessions = struct {
	sync.Mutex
	kept map[string]*keptSession
}{kept: map[string]*keptSession{}}

// CloseSession ends the kept session of a conversation, if it has one. A
// running turn finishes first, then its session ends.
func CloseSession(key string) {
	sessions.Lock()
	s := sessions.kept[key]
	if s != nil && s.busy {
		s.closing = true
		s = nil
	} else {
		delete(sessions.kept, key)
	}
	sessions.Unlock()
	if s != nil {
		go func() {
			defer errorreport.RecoverAndRepanicWithTags("CloseSession", "agent")
			_ = s.stop(context.Background(), nil)
		}()
	}
}

// CloseAllSessions ends every kept session, for when the app exits.
func CloseAllSessions() {
	sessions.Lock()
	var idle []*keptSession
	for key, s := range sessions.kept {
		if s.busy {
			s.closing = true
			continue
		}
		idle = append(idle, s)
		delete(sessions.kept, key)
	}
	sessions.Unlock()
	var wg sync.WaitGroup
	for _, s := range idle {
		wg.Go(func() { _ = s.stop(context.Background(), nil) })
	}
	wg.Wait()
}

func runACPAgent(ctx context.Context, provider Provider, req Request) (reply string, err error) {
	if err := ctx.Err(); err != nil {
		return "", err //nolint:wrapcheck // context errors stay unwrapped so callers can match them
	}
	var images []acp.ContentBlock
	for _, image := range req.Images {
		data, format, err := readAgentImage(image)
		if err != nil {
			return "", err
		}
		images = append(images, acp.ImageBlock(base64.StdEncoding.EncodeToString(data), "image/"+format))
	}
	s, err := acquireSession(ctx, provider, req)
	if err != nil {
		return "", err
	}
	reply, keep, err := s.prompt(ctx, req, images)
	if keep && req.OnSession != nil && string(s.id) != req.SessionID {
		req.OnSession(string(s.id))
	}
	if err = s.release(ctx, keep, err); err != nil {
		return "", err
	}
	return reply, nil
}

// acquireSession is the conversation's live session when it has one that
// matches the request, else a new or resumed one.
func acquireSession(ctx context.Context, provider Provider, req Request) (*acpSession, error) {
	fingerprint := sessionFingerprint(provider, req)
	if req.Conversation != "" {
		k, err := takeSession(ctx, req.Conversation, fingerprint)
		if err != nil {
			return nil, err
		}
		if k != nil {
			return k.value.(*acpSession), nil
		}
	}
	client := &agentACPClient{}
	process, processCtx, stop, err := startACP(ctx, client, provider, req.Dir)
	if err != nil {
		return nil, err
	}
	s := &acpSession{provider: provider, process: process, processCtx: processCtx, client: client}
	s.keptSession = &keptSession{
		value: s, fingerprint: fingerprint, key: req.Conversation, stop: stop,
		gone: func() bool {
			select {
			case <-process.Connection.Done():
				return true
			default:
				return false
			}
		},
	}
	if err := s.open(ctx, req); err != nil {
		return nil, stop(ctx, err)
	}
	s.keep()
	return s, nil
}

// keep registers a session that has opened for its conversation, running its first turn.
func (k *keptSession) keep() {
	if k.key == "" {
		return
	}
	k.busy = true
	sessions.Lock()
	sessions.kept[k.key] = k
	sessions.Unlock()
}

// takeSession marks the kept session of key as running a turn. A session that
// no longer matches the request, or whose process has gone, is ended instead.
func takeSession(ctx context.Context, key, fingerprint string) (*keptSession, error) {
	sessions.Lock()
	s := sessions.kept[key]
	if s == nil {
		sessions.Unlock()
		return nil, nil //nolint:nilnil // a nil session with no error means the conversation has no live session
	}
	if s.busy {
		sessions.Unlock()
		return nil, errors.New("this conversation already has a turn running")
	}
	if s.idle != nil {
		s.idle.Stop()
	}
	if !s.gone() && s.fingerprint == fingerprint {
		s.busy = true
		sessions.Unlock()
		return s, nil
	}
	delete(sessions.kept, key)
	sessions.Unlock()
	_ = s.stop(context.WithoutCancel(ctx), nil)
	return nil, nil //nolint:nilnil // a nil session with no error means the conversation has no live session
}

func sessionFingerprint(provider Provider, req Request) string {
	env := make([]string, 0, len(req.Tools.Env))
	for _, key := range slices.Sorted(maps.Keys(req.Tools.Env)) {
		env = append(env, key+"="+req.Tools.Env[key])
	}
	return strings.Join(append([]string{
		provider.Name, provider.executable, strings.Join(provider.args, " "), req.Dir, req.Model, req.Effort,
		req.Tools.Command, strings.Join(req.Tools.Args, " "), strings.Join(req.Tools.Tools, " "),
	}, env...), "\x00")
}

// open starts the session: the conversation's earlier one when the agent can
// resume it, else a new one, then makes it read-only and applies the model.
func (s *acpSession) open(ctx context.Context, req Request) error {
	connectCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	conn := s.process.Connection
	initialized, err := initializeACP(connectCtx, conn)
	if err != nil {
		return err
	}
	s.images = initialized.AgentCapabilities.PromptCapabilities.Image
	s.claude = initialized.AgentInfo != nil && strings.Contains(strings.ToLower(initialized.AgentInfo.Name), "claude")
	meta, err := sessionMeta(req, s.claude)
	if err != nil {
		return err
	}
	servers := []acp.McpServer{req.Tools.acpServer(toolServerName)}
	var modes *acp.SessionModeState
	var configs []acp.SessionConfigOption
	if req.SessionID != "" && initialized.AgentCapabilities.SessionCapabilities.Resume != nil {
		id := acp.SessionId(req.SessionID)
		s.client.setSession(id)
		resumed, err := conn.ResumeSession(connectCtx, acp.ResumeSessionRequest{Cwd: req.Dir, McpServers: servers, SessionId: id, Meta: meta})
		if err == nil {
			s.id, s.remembers, modes, configs = id, true, resumed.Modes, resumed.ConfigOptions
		} else {
			// The conversation carries on in a new session that is told what was said.
			logging.ReportUnexpected(ctx, slog.Default(), "acpSession.open", "agent", fmt.Errorf("agent: resuming %s session: %w", s.provider.Name, err))
			s.client.setSession("")
		}
	}
	if s.id == "" {
		created, err := conn.NewSessionWithResponseHook(connectCtx, acp.NewSessionRequest{Cwd: req.Dir, McpServers: servers, Meta: meta},
			func(_ context.Context, response acp.NewSessionResponse) error {
				if response.SessionId == "" {
					return errors.New("agent returned an empty session ID")
				}
				s.client.setSession(response.SessionId)
				return nil
			})
		if err != nil {
			return fmt.Errorf("create ACP session: %w", err)
		}
		s.id, modes, configs = created.SessionId, created.Modes, created.ConfigOptions
	}
	if mode, ok := restrictedMode(modes); ok {
		if _, err := conn.SetSessionMode(connectCtx, acp.SetSessionModeRequest{SessionId: s.id, ModeId: mode}); err != nil {
			return fmt.Errorf("set ACP mode: %w", err)
		}
	}
	return applyACPSelection(connectCtx, conn, s.id, configs, req)
}

// restrictedMode picks the mode in which the agent asks before acting: a
// read-only one if the agent offers it, else its default. It never inherits
// the mode the person's own agent settings choose, such as auto-approval.
func restrictedMode(modes *acp.SessionModeState) (acp.SessionModeId, bool) {
	if modes == nil {
		return "", false
	}
	for _, want := range []string{"read-only", "default"} {
		for _, mode := range modes.AvailableModes {
			if string(mode.Id) == want {
				return mode.Id, true
			}
		}
	}
	return "", false
}

// claudeReadTools are the built-in tools Claude Code keeps: reading the
// project's files. ToolSearch is how it reaches tools that are not loaded up
// front, which may include Blueline's.
var claudeReadTools = []string{"Read", "Grep", "Glob", "ToolSearch"}

// sessionMeta is the session's extension data. Claude Code's adapter takes its
// built-in tools and pre-approved tools from it: reading files only, and every
// Blueline tool named, so that no tool depends on the person's own settings.
// Its instructions go in the system prompt; other agents ignore these keys.
func sessionMeta(req Request, claude bool) (map[string]json.RawMessage, error) {
	options := map[string]any{"tools": claudeReadTools}
	if allowed := req.Tools.allowedTools(toolServerName); len(allowed) > 0 {
		options["allowedTools"] = allowed
	}
	meta := map[string]any{"claudeCode": map[string]any{"options": options}}
	if claude && req.Instructions != "" {
		meta["systemPrompt"] = map[string]string{"append": req.Instructions}
	}
	out := make(map[string]json.RawMessage, len(meta))
	for key, value := range meta {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("encode session metadata: %w", err)
		}
		out[key] = raw
	}
	return out, nil
}

// allowedTools names the server's tools the way Claude Code does.
func (s ToolServer) allowedTools(name string) []string {
	allowed := make([]string, len(s.Tools))
	for i, tool := range s.Tools {
		allowed[i] = "mcp__" + name + "__" + tool
	}
	return allowed
}

// text is the prompt a turn sends. A session that holds the conversation gets
// only the new request; one that does not is also told the instructions, when
// it cannot take them as a system prompt, and what was said before.
func (r Request) text(remembers, instructionsInPrompt bool) string {
	if remembers {
		return r.Prompt
	}
	var b strings.Builder
	if instructionsInPrompt && r.Instructions != "" {
		b.WriteString(r.Instructions + "\n\n")
	}
	return b.String() + r.History + r.Prompt
}

// prompt runs one turn. keep reports whether the session is fit for another.
func (s *acpSession) prompt(ctx context.Context, req Request, images []acp.ContentBlock) (reply string, keep bool, err error) {
	if len(images) > 0 && !s.images {
		return "", false, errors.New("this agent does not support reference images; remove the attachment and retry")
	}
	blocks := append([]acp.ContentBlock{acp.TextBlock(req.text(s.remembers, !s.claude))}, images...)
	slog.Debug("agent sent", "prompt", applog.JSON{V: blocks})
	promptCtx, cancelPrompt := context.WithCancelCause(ctx)
	defer cancelPrompt(nil)
	s.client.begin(promptCtx, cancelPrompt, req)
	defer s.client.pause()
	s.remembers = true

	conn := s.process.Connection
	promptDone, cancelDone := make(chan struct{}), make(chan struct{})
	var cancelErr error
	go func() { //nolint:gosec // G118: the cancel notification must be sent even after the turn's contexts are done
		defer errorreport.RecoverAndRepanicWithTags("acpSession.prompt", "agent")
		defer close(cancelDone)
		select {
		case <-promptDone:
			return
		case <-promptCtx.Done():
		}
		// Drain the original prompt response; canceling its RPC context sends a different notification.
		cancelCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		cancelErr = conn.Cancel(cancelCtx, acp.CancelNotification{SessionId: s.id}) //nolint:contextcheck // the cancel must reach the agent even after the turn's context is done
		if cancelErr == nil {
			select {
			case <-promptDone:
				return
			case <-cancelCtx.Done():
			}
		}
		cancelErr = errors.Join(cancelErr, conn.Close())
	}()
	response, err := conn.Prompt(s.processCtx, acp.PromptRequest{SessionId: s.id, Prompt: blocks}) //nolint:contextcheck // the process context governs the connection; promptCtx drives cancellation separately
	close(promptDone)
	<-cancelDone
	if promptCtx.Err() != nil {
		// A stopped turn leaves the session usable if the agent acknowledged the cancel.
		return "", ctx.Err() != nil && cancelErr == nil, errors.Join(context.Cause(promptCtx), cancelErr)
	}
	if err != nil {
		return "", false, fmt.Errorf("ACP prompt: %w", err)
	}
	if response.StopReason != acp.StopReasonEndTurn {
		return "", false, fmt.Errorf("agent stopped with %q", response.StopReason)
	}
	s.client.mu.Lock()
	text := s.client.text.String()
	s.client.mu.Unlock()
	return strings.TrimSpace(text), true, nil
}

// release ends a turn. A session that can take another is kept for its
// conversation until it has been idle too long; any other ends with the turn,
// and err is annotated with the provider and its diagnostics.
func (k *keptSession) release(ctx context.Context, keep bool, err error) error {
	if k.key != "" {
		sessions.Lock()
		keep = keep && !k.closing
		k.busy = false
		if keep {
			k.idle = time.AfterFunc(idleTimeout, func() { k.expire() }) //nolint:contextcheck // the idle timer outlives the turn'k context
		} else if sessions.kept[k.key] == k {
			delete(sessions.kept, k.key)
		}
		sessions.Unlock()
	} else {
		keep = false
	}
	if keep {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return err //nolint:wrapcheck // context errors stay unwrapped so callers can match them
	}
	return k.stop(ctx, err)
}

// expire ends the session if it is still waiting for a turn.
func (k *keptSession) expire() {
	sessions.Lock()
	if k.busy || sessions.kept[k.key] != k {
		sessions.Unlock()
		return
	}
	delete(sessions.kept, k.key)
	sessions.Unlock()
	_ = k.stop(context.Background(), nil)
}

// WorkDir is where agents run for a project folder: the git repository that
// holds it, so the agent sees the same project files and guidance the
// repository'k own tools do, or the folder itself when there is none.
func WorkDir(dir string) string {
	if dir == "" {
		return dir
	}
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return dir
		}
		d = parent
	}
}
