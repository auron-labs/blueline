//go:build js

package editor

// In a browser the editor runs on the page blueline-cli serve sends: files
// are read and written on the server's machine through the page's filesystem
// (see internal/webapp), the server locks projects for the tab, and agents'
// tool calls for the projects the tab holds come from the server.

import (
	"blueline/internal/agent"
	"blueline/internal/appdata"
	"blueline/internal/toolhost"
	"blueline/internal/webapp/wire"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"syscall/js"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
)

// relayRetry is how long the relay waits after the server could not be
// reached or refused the request.
const relayRetry = 2 * time.Second

// inBrowser tells that the editor runs in a browser, where it works on the
// projects added in the app: it cannot ask for a folder.
const inBrowser = true

func page() js.Value { return js.Global().Get("blueline") }

// lockProject asks the server for the project at the canonical root.
func lockProject(root string) (release func(), err error) {
	if msg := page().Call("lock", root).String(); msg != "" {
		return nil, errors.New(msg)
	}
	return func() { page().Call("unlock", root) }, nil
}

// startToolHost keeps the tab's own state apart from the app's on the same
// machine, and runs the tool calls the server relays.
func startToolHost(sh *shell) {
	// mygo keeps recovered designs and recent documents here, which an app
	// with its own lock on them would share otherwise.
	if dir, err := appdata.Dir(); err == nil {
		dir = filepath.Join(dir, "web")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "startToolHost", "editor", err)
		}
		mygo.App.SetPath(mygo.PathUserData, dir)
	}
	if dir, err := appdata.CacheDir(); err == nil {
		mygo.App.SetPath(mygo.PathCache, filepath.Join(dir, "web"))
	}
	origin := js.Global().Get("location").Get("origin").String()
	go relayToolCalls(sh.tools, origin, os.Getenv(wire.SessionEnv))
}

type relayedCall struct {
	ID       int64           `json:"id"`
	ClientID string          `json:"clientId"`
	Root     string          `json:"root"`
	CodeRoot string          `json:"codeRoot"`
	Name     string          `json:"name"`
	Payload  json.RawMessage `json:"payload"`
}

// relayToolCalls takes the tool calls the server holds for this tab, one
// request at a time, and runs each as the app runs a call from its socket.
// It stops once the server has ended the tab's session.
func relayToolCalls(tools *toolhost.Host, origin, session string) {
	defer errorreport.RecoverAndRepanicWithTags("relayToolCalls", "editor")
	for {
		req, err := http.NewRequest(http.MethodGet, origin+wire.CallsPath, nil) //nolint:noctx // waits as long as the tab lives
		if err != nil {
			errorreport.Capture(err, "relayToolCalls", "editor")
			return
		}
		req.Header.Set(wire.SessionHeader, session)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "relayToolCalls", "editor", fmt.Errorf("tool calls: %w", err))
			time.Sleep(relayRetry)
			continue
		}
		var c relayedCall
		status := resp.StatusCode
		if status == http.StatusOK {
			err = json.NewDecoder(resp.Body).Decode(&c)
		}
		_ = resp.Body.Close()
		switch {
		case status == http.StatusGone:
			return
		case status == http.StatusNoContent:
			continue
		case status != http.StatusOK:
			slog.Warn("tool calls: unexpected status", "status", status)
			time.Sleep(relayRetry)
			continue
		case err != nil:
			errorreport.Capture(err, "relayToolCalls", "editor")
			continue
		}
		go runRelayedCall(tools, origin, session, c)
	}
}

func runRelayedCall(tools *toolhost.Host, origin, session string, c relayedCall) {
	defer errorreport.RecoverAndRepanicWithTags("runRelayedCall", "editor")
	var reply struct {
		Result json.RawMessage `json:"result,omitempty"`
		Error  string          `json:"error,omitempty"`
	}
	result, err := tools.Serve(c.ClientID, c.Root, c.CodeRoot, c.Name, c.Payload)
	if err != nil {
		reply.Error = err.Error()
	} else {
		reply.Result = result
	}
	body, err := json.Marshal(reply)
	if err != nil {
		errorreport.Capture(err, "runRelayedCall", "editor")
		return
	}
	req, err := http.NewRequest(http.MethodPost, origin+wire.CallResultPath, bytes.NewReader(body)) //nolint:noctx // a reply the agent waits for
	if err != nil {
		errorreport.Capture(err, "runRelayedCall", "editor")
		return
	}
	id, _ := json.Marshal(map[string]int64{"id": c.ID})
	req.Header.Set(wire.SessionHeader, session)
	req.Header.Set(wire.ArgsHeader, url.QueryEscape(string(id)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "runRelayedCall", "editor", fmt.Errorf("tool call %s: reply: %w", c.Name, err))
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		slog.Warn("tool call reply refused", "tool", c.Name, "status", resp.StatusCode)
	}
}

// postServer sends a JSON request for the tab to the server that sent the page.
func postServer(ctx context.Context, path string, body any) (*http.Response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("server request: %w", err)
	}
	origin := js.Global().Get("location").Get("origin").String()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("server request: %w", err)
	}
	req.Header.Set(wire.SessionHeader, os.Getenv(wire.SessionEnv))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the computer serving Blueline could not be reached: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(text, &failure) == nil && failure.Error != "" {
			return nil, errors.New(failure.Error)
		}
		return nil, errors.New(string(bytes.TrimSpace(text)))
	}
	return resp, nil
}

// askServer posts body and decodes the reply into out; the server reports
// a failure as {"error": ...}.
func askServer(ctx context.Context, path string, body, out any) error {
	resp, err := postServer(ctx, path, body)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if out == nil {
		return nil
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("server reply: %w", err)
	}
	var failure struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &failure) == nil && failure.Error != "" {
		return errors.New(failure.Error)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("server reply: %w", err)
	}
	return nil
}

// Agents run on the computer serving Blueline, where they are installed.

func detectAgents() ([]agent.Provider, error) {
	var out struct {
		Names []string `json:"names"`
	}
	if err := askServer(context.Background(), "/api/agent/providers", struct{}{}, &out); err != nil {
		return nil, err
	}
	providers := make([]agent.Provider, len(out.Names))
	for i, name := range out.Names {
		providers[i] = agent.Provider{Name: name}
	}
	return providers, nil
}

func agentOptions(ctx context.Context, p agent.Provider, dir string) (agent.Options, error) {
	var out struct {
		Options agent.Options `json:"options"`
	}
	err := askServer(ctx, "/api/agent/options", map[string]string{"provider": p.Name, "dir": dir}, &out)
	return out.Options, err
}

func closeAgentSession(conversation string) {
	inBackground(nil, "closeAgentSession", func() func() {
		if err := askServer(context.Background(), "/api/agent/close", map[string]string{"conversation": conversation}, nil); err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "closeAgentSession", "editor", fmt.Errorf("agent: close session: %w", err))
		}
		return nil
	})
}

// turnMessage is one line of a turn's stream from the server.
type turnMessage struct {
	Event        *agent.Event      `json:"event"`
	Session      string            `json:"session"`
	Permission   *agent.Permission `json:"permission"`
	PermissionID string            `json:"permissionId"`
	Done         bool              `json:"done"`
	Reply        string            `json:"reply"`
	Error        string            `json:"error"`
}

// runAgent runs the turn on the server and plays its stream into req's
// callbacks. Cancelling ctx ends the request, which stops the turn there.
func runAgent(ctx context.Context, p agent.Provider, req agent.Request) (string, error) {
	resp, err := postServer(ctx, "/api/agent/turn", map[string]any{"provider": p.Name, "request": req})
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	// Go's fetch stops honouring ctx once the response starts; closing the
	// body cancels its stream, which ends the request and so the turn.
	defer context.AfterFunc(ctx, func() { _ = resp.Body.Close() })()
	lines := json.NewDecoder(resp.Body)
	for {
		var m turnMessage
		if err := lines.Decode(&m); err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err() //nolint:wrapcheck // the panel tells cancellation by it
			}
			return "", fmt.Errorf("the computer serving Blueline stopped answering: %w", err)
		}
		switch {
		case m.Event != nil:
			if req.OnEvent != nil {
				req.OnEvent(*m.Event)
			}
		case m.Session != "":
			if req.OnSession != nil {
				req.OnSession(m.Session)
			}
		case m.Permission != nil:
			go answerPermission(ctx, req.Permit, m.PermissionID, *m.Permission)
		case m.Done:
			if m.Error != "" {
				return m.Reply, errors.New(m.Error)
			}
			return m.Reply, nil
		}
	}
}

func answerPermission(ctx context.Context, permit agent.Permit, id string, request agent.Permission) {
	defer errorreport.RecoverAndRepanicWithTags("answerPermission", "editor")
	decision := agent.Deny
	if permit != nil {
		if d, err := permit(ctx, request); err == nil {
			decision = d
		}
	}
	if err := askServer(ctx, "/api/agent/permit", map[string]any{"id": id, "decision": decision}, nil); err != nil && ctx.Err() == nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "answerPermission", "editor", fmt.Errorf("agent: answer permission: %w", err))
	}
}

// toolSocket is nothing in a browser: the server relays the tab's tool calls.
type toolSocket struct{}

// takenExtensionPort is "" in a browser: the page has no extension API to bind.
func (*toolSocket) takenExtensionPort() string { return "" }
