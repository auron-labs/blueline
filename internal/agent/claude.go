package agent

// Claude Code runs natively as a long-lived `claude -p` process per
// conversation, speaking stream-json on stdin and stdout. Nothing of the
// person's own Claude settings applies: the permission mode, tools, MCP server
// and setting sources are all set on the command line. In print mode a
// permission request nobody can answer is denied, which keeps the agent
// read-only apart from Blueline's own tools.

import (
	"blueline/internal/hideconsole"
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/auron-labs/mygo/framework/logging"
)

const claudeProviderName = "Claude Code · CLI"

// claudeInterruptWait is how long an interrupted turn may take to end before
// the process is killed instead.
var claudeInterruptWait = 3 * time.Second

type claudeSession struct {
	*keptSession
	provider  Provider
	id        string // the Claude session; replaced by the ID the CLI reports
	remembers bool   // the session holds the conversation so far
	resumed   bool   // started from a saved session ID
	reported  bool   // the CLI answered the latest turn at all
	stdin     io.WriteCloser
	writeMu   sync.Mutex
	lines     chan []byte // output lines; closed when the process's output ends
	quit      chan struct{}
	done      chan struct{} // closed once the process has been waited for
	exitErr   error         // valid after done
	cost      float64       // the CLI's running cost total after the latest result
	stderr    *cappedAgentLog
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// claudeCLITools adds Claude Code's sub-agent tool to the read-only set. Sub-agents
// run in this process, so they use the same MCP server, and --tools also caps
// theirs: they cannot run commands or write files. "Task" is the name every
// version accepts; newer ones list it as "Agent".
var claudeCLITools = append(slices.Clone(claudeReadTools), "Task")

// claudeArgs is the command line of a conversation's process. It resumes the
// saved session when resume is set, else creates one under sessionID.
func claudeArgs(req Request, sessionID string, resume bool) ([]string, error) {
	config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{toolServerName: map[string]any{
		"type": "stdio", "command": req.Tools.Command, "args": append([]string{}, req.Tools.Args...), "env": req.Tools.Env,
	}}})
	if err != nil {
		return nil, fmt.Errorf("encode tool server: %w", err)
	}
	args := []string{
		"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--permission-mode", "manual",
		// Nobody answers permission prompts: anything that would prompt is denied instead of waiting on us.
		"--permission-prompts", "none",
		// No settings file applies: not the person's allow rules, default mode or hooks, nor the project's.
		"--setting-sources", "",
		"--tools", strings.Join(claudeCLITools, ","),
		"--mcp-config", string(config), "--strict-mcp-config",
	}
	if allowed := req.Tools.allowedTools(toolServerName); len(allowed) > 0 {
		args = append(args, "--allowedTools", strings.Join(allowed, ","))
	}
	if req.Instructions != "" {
		args = append(args, "--append-system-prompt", req.Instructions)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "--effort", req.Effort)
	}
	if resume {
		return append(args, "--resume", sessionID), nil
	}
	return append(args, "--session-id", sessionID), nil
}

func runClaudeAgent(ctx context.Context, provider Provider, req Request) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err //nolint:wrapcheck // context errors stay unwrapped so callers can match them
	}
	var images []map[string]any
	for _, image := range req.Images {
		data, format, err := readAgentImage(image)
		if err != nil {
			return "", err
		}
		images = append(images, map[string]any{"type": "image", "source": map[string]string{
			"type": "base64", "media_type": "image/" + format, "data": base64.StdEncoding.EncodeToString(data),
		}})
	}
	s, err := acquireClaude(ctx, provider, req)
	if err != nil {
		return "", err
	}
	reply, keep, err := s.turn(ctx, req, images)
	if err != nil && s.resumed && !s.reported && ctx.Err() == nil {
		// The saved session is gone; the conversation carries on in a new one that is told what was said.
		logging.ReportUnexpected(ctx, slog.Default(), "runClaudeAgent", "agent", fmt.Errorf("agent: resuming %s session: %w", provider.Name, err))
		_ = s.release(ctx, false, nil)
		req.SessionID = ""
		return runClaudeAgent(ctx, provider, req)
	}
	if keep && req.OnSession != nil && s.id != "" && s.id != req.SessionID {
		req.OnSession(s.id)
	}
	if err = s.release(ctx, keep, err); err != nil {
		return "", err
	}
	return reply, nil
}

func acquireClaude(ctx context.Context, provider Provider, req Request) (*claudeSession, error) {
	fingerprint := sessionFingerprint(provider, req)
	if req.Conversation != "" {
		k, err := takeSession(ctx, req.Conversation, fingerprint)
		if err != nil {
			return nil, err
		}
		if k != nil {
			return k.value.(*claudeSession), nil
		}
	}
	resume := req.Conversation != "" && req.SessionID != ""
	id := req.SessionID
	if !resume {
		id = newUUID()
	}
	s, err := startClaude(ctx, provider, req, id, resume)
	if err != nil {
		return nil, err
	}
	s.fingerprint, s.key = fingerprint, req.Conversation
	s.keep()
	return s, nil
}

// claudeEnv is the environment the CLI runs in: the parent's, plus settings
// Blueline needs for its read-only, tool-driven sessions.
func claudeEnv() []string {
	env := os.Environ()
	// Design conversations accumulate screenshots and tool results. A model with a
	// 1M-token window would otherwise never compact, and every request would re-read
	// the whole history. The person's own value wins.
	if _, set := os.LookupEnv("CLAUDE_CODE_AUTO_COMPACT_WINDOW"); !set {
		env = append(env, "CLAUDE_CODE_AUTO_COMPACT_WINDOW=200000")
	}
	// The CLI's memory instructions have the agent save notes with Write, which
	// Blueline's sessions do not have.
	return append(env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1")
}

func startClaude(ctx context.Context, provider Provider, req Request, id string, resume bool) (*claudeSession, error) {
	args, err := claudeArgs(req, id, resume)
	if err != nil {
		return nil, err
	}
	// The process outlives the turn that started it; stop ends it.
	processCtx, stopProcess := context.WithCancel(context.WithoutCancel(ctx))
	cmd := hideconsole.CommandContext(processCtx, provider.executable, args...)
	cmd.Dir = req.Dir
	cmd.Env = claudeEnv()
	isolateAgentProcess(cmd)
	s := &claudeSession{
		provider: provider, id: id, resumed: resume, remembers: resume,
		lines: make(chan []byte, 256), quit: make(chan struct{}), done: make(chan struct{}), stderr: &cappedAgentLog{},
	}
	cmd.Stderr = s.stderr
	out, err := cmd.StdoutPipe()
	if err == nil {
		s.stdin, err = cmd.StdinPipe()
	}
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		stopProcess()
		return nil, fmt.Errorf("start %s: %w", provider.Name, err)
	}
	go s.readLines(out, cmd)
	s.keptSession = &keptSession{
		value: s,
		gone: func() bool {
			select {
			case <-s.done:
				return true
			default:
				return false
			}
		},
		stop: func(ctx context.Context, err error) error { return s.shutdown(ctx, err, stopProcess) },
	}
	return s, nil
}

// readLines forwards the process's output until it ends, then waits for the process.
func (s *claudeSession) readLines(out io.Reader, cmd *exec.Cmd) {
	defer close(s.done)
	defer func() {
		s.exitErr = cmd.Wait()
		if s.exitErr != nil {
			slog.Warn("agent process exited", "provider", s.provider.Name, "error", s.exitErr, "stderr", s.stderr.String())
		}
	}()
	defer close(s.lines)
	reader := bufio.NewReaderSize(out, 64<<10)
	for {
		line, err := readLine(reader, Limit)
		if len(line) > 0 {
			slog.Debug("agent received", "provider", s.provider.Name, "line", string(line))
			select {
			case s.lines <- line:
			case <-s.quit:
			}
		}
		if err != nil {
			return
		}
	}
}

// shutdown ends the process: it exits by itself when its input closes, else
// it is killed. err, if any, is annotated with the provider and its diagnostics.
func (s *claudeSession) shutdown(ctx context.Context, err error, stopProcess func()) error {
	defer stopProcess()
	close(s.quit)
	_ = s.stdin.Close()
	grace := 2 * time.Second
	if ctx.Err() != nil {
		grace = 0 // a stopped turn that was not acknowledged leaves nothing to wait for
	}
	select {
	case <-s.done:
	case <-time.After(grace):
		stopProcess()
		<-s.done
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if err != nil {
		err = fmt.Errorf("%s: %w", s.provider.Name, err)
		if text := strings.TrimSpace(s.stderr.String()); text != "" {
			err = &DiagnosticError{Err: err, Diagnostics: text}
		}
	}
	return err
}

func (s *claudeSession) send(message any) error {
	line, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("marshal agent message: %w", err)
	}
	slog.Debug("agent sent", "provider", s.provider.Name, "line", string(line))
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if _, err = s.stdin.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("write agent message: %w", err)
	}
	return nil
}

// turn runs one request. keep reports whether the process is fit for another.
func (s *claudeSession) turn(ctx context.Context, req Request, images []map[string]any) (reply string, keep bool, err error) {
	content := append([]map[string]any{{"type": "text", "text": req.text(s.remembers, false)}}, images...)
	s.remembers = true
	t := &claudeTurn{emit: req.OnEvent, refuse: s.refuse, priorCost: s.cost}
	defer func() { s.reported = t.started }()
	sent := make(chan error, 1)
	go func() {
		sent <- s.send(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": content}})
	}()
	for {
		select {
		case err := <-sent:
			if err != nil {
				return "", false, fmt.Errorf("send request: %w", errors.Join(err, s.exitReason()))
			}
			sent = nil
		case line, ok := <-s.lines:
			if !ok {
				return "", false, fmt.Errorf("process ended before finishing the turn: %w", s.exitReason())
			}
			if t.handle(line) {
				s.adopt(t)
				if t.failure != nil {
					return "", false, t.failure
				}
				return t.reply, true, nil
			}
		case <-ctx.Done():
			return "", s.interrupt(t), context.Cause(ctx)
		}
	}
}

// refuse answers a control request of the CLI's with an error, so that nothing
// it asks of us can block a turn. The write is off the read loop in case the CLI
// is not reading its input.
func (s *claudeSession) refuse(requestID string) {
	go func() {
		_ = s.send(map[string]any{"type": "control_response", "response": map[string]any{
			"subtype": "error", "request_id": requestID, "error": "not supported by this host",
		}})
	}()
}

// adopt takes the session ID the CLI reported.
func (s *claudeSession) adopt(t *claudeTurn) {
	if t.totalCost != 0 {
		s.cost = t.totalCost
	}
	if t.sessionID != "" {
		s.id = t.sessionID
	}
}

// exitReason waits briefly for the process to end and says how it did.
func (s *claudeSession) exitReason() error {
	select {
	case <-s.done:
		return s.exitErr
	case <-time.After(time.Second):
		return nil
	}
}

// interrupt asks the CLI to stop the running turn and reports whether it
// acknowledged by ending the turn, leaving the process usable. If it does not
// in time, the caller ends the process; the next turn resumes by session ID.
// An interrupt leaves background tasks running, so a turn that has any ends
// the process at once, and its tasks with it.
func (s *claudeSession) interrupt(t *claudeTurn) bool {
	if t.running > 0 {
		return false
	}
	go func() {
		_ = s.send(map[string]any{"type": "control_request", "request_id": newUUID(), "request": map[string]any{"subtype": "interrupt"}})
	}()
	timeout := time.NewTimer(claudeInterruptWait)
	defer timeout.Stop()
	for {
		select {
		case line, ok := <-s.lines:
			if !ok {
				return false
			}
			if t.handle(line) {
				s.adopt(t)
				return true
			}
		case <-timeout.C:
			return false
		}
	}
}
