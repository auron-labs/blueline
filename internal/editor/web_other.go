//go:build !js

// web_other.go and web_js.go each define what differs between the desktop app
// and the editor in a browser tab: inBrowser, lockProject, startToolHost,
// toolSocket and its takenExtensionPort, detectAgents, agentOptions, runAgent
// and closeAgentSession.

package editor

import (
	"blueline/internal/agent"
	"blueline/internal/docpath"
	"blueline/internal/extapi"
	"blueline/internal/projectlock"
	"blueline/internal/toolbus"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
)

const inBrowser = false

// lockProject takes the project at the canonical root for the app.
func lockProject(root string) (release func(), err error) {
	l, err := projectlock.Acquire(root, projectlock.Holder{Kind: projectlock.KindDesktop})
	if err != nil {
		return nil, err
	}
	return func() {
		if err := l.Release(); err != nil {
			errorreport.Capture(err, "lockProject", "editor")
		}
	}, nil
}

// The app runs agents on this computer.

func detectAgents() ([]agent.Provider, error) { return agent.DetectProviders() }

func agentOptions(ctx context.Context, p agent.Provider, dir string) (agent.Options, error) {
	return p.Options(ctx, dir)
}

func runAgent(ctx context.Context, p agent.Provider, req agent.Request) (string, error) {
	return p.Run(ctx, req)
}

func closeAgentSession(conversation string) { agent.CloseSession(conversation) }

// startToolHost serves agents' tool calls on the shared tool socket.
func startToolHost(sh *shell) { sh.socket.serve(sh.toolsHandler) }

// toolsHandler runs a call in the app unless it names a project another
// session holds. A free project is not taken: an agent reading a project
// leaves it free for others until a design of it opens here.
func (sh *shell) toolsHandler(clientID, root, name string, payload json.RawMessage) (json.RawMessage, error) {
	if root != "" && !sh.holdsProject(docpath.Canonical(root)) {
		l, err := projectlock.Acquire(root, projectlock.Holder{Kind: projectlock.KindDesktop})
		if err != nil {
			return nil, err
		}
		if err := l.Release(); err != nil {
			return nil, err
		}
	}
	return sh.tools.Serve(clientID, root, name, payload)
}

// toolSocket is the app's place on the shared tool socket.
type toolSocket struct {
	// claim keeps the app's claim on the socket for the life of the process;
	// the lock lives only as long as the claim does.
	claim atomic.Pointer[toolbus.Claim]
	// api is the browser extension's API, which the app serves while it owns
	// the socket; nil when another program holds its port.
	api atomic.Pointer[extapi.Server]
}

// serve serves every open document's session on the shared tool
// socket, keyed by filePath. A background daemon holding it is asked to save
// and leave first. The window waits for that at most toolSocketWait; after
// that the claim is retried in the background, with calls still reaching the
// daemon meanwhile, until the app owns the socket or another app does.
func (t *toolSocket) serve(handler toolbus.Handler) {
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "toolSocket.serve", "editor", err)
		return
	}
	ctl := toolbus.Control{Owner: toolbus.OwnerApp}
	claim := func(wait time.Duration) (done bool) {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		c, err := toolbus.Takeover(ctx, sock, handler, ctl)
		switch {
		case err == nil:
			// The socket matters more than the extension: a taken port is
			// shown in Settings, and the claim stands.
			if api, err := extapi.Start(extapi.DefaultAddr, toolbus.OwnerApp, handler); err != nil {
				slog.Warn("browser extension API did not start", "error", err)
			} else {
				t.api.Store(api)
			}
			t.claim.Store(c)
			return true
		case errors.Is(err, toolbus.ErrHeld):
			return false
		case errors.Is(err, toolbus.ErrOwnedByApp):
			return true
		}
		errorreport.Capture(err, "toolSocket.serve", "editor")
		return true
	}
	if claim(toolSocketWait) {
		return
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("toolSocket.serve", "editor")
		for {
			if claim(toolSocketWait) {
				return
			}
		}
	}()
}

// takenExtensionPort is the browser extension's port when the app owns the
// tool socket but another program holds that port, and "" otherwise.
func (t *toolSocket) takenExtensionPort() string {
	if t.claim.Load() == nil || t.api.Load() != nil {
		return ""
	}
	_, port, _ := net.SplitHostPort(extapi.DefaultAddr)
	return port
}

const toolSocketWait = 3 * time.Second
