package server

import (
	"blueline/internal/applog"
	"blueline/internal/daemon"
	"blueline/internal/toolbus"
	"context"
	"errors"
	"fmt"
	"time"
)

// takeoverWait bounds how long Run waits for a background process that owns
// the shared socket to save and give it up. A variable so tests can shorten it.
var takeoverWait = 30 * time.Second

// Server is the daemon of `blueline-cli daemon run --serve`: the tool host
// that runs alongside the web server. Unlike the plain daemon it never leaves
// for being idle, and it routes calls for projects a browser holds to that
// browser.
type Server struct {
	d       *service
	apiAddr string
	ready   chan struct{}
}

// New returns a Server that runs the calls for a project route names a
// handler for, and every other call on a headless host. url is where its web
// UI is reached, which `daemon status` reports, and apiAddr where it serves the
// browser extension's API.
func New(route func(root string) toolbus.Handler, url, apiAddr string) *Server {
	d := newService(route)
	d.url = url
	return &Server{d: d, apiAddr: apiAddr, ready: make(chan struct{})}
}

// Ready is closed once the Server owns the shared socket.
func (s *Server) Ready() <-chan struct{} { return s.ready }

// Run takes the shared socket and serves until ctx ends or the Server is
// released, then saves every design with unsaved edits. A background process
// that owns the socket is asked to save and leave first; it fails with
// daemon.ErrAppRunning when the app owns the socket, and when the process does not
// leave within takeoverWait.
func (s *Server) Run(ctx context.Context) error {
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		return err
	}
	claimCtx, cancel := context.WithTimeout(ctx, takeoverWait)
	claim, err := toolbus.Takeover(claimCtx, sock, s.d.handle, s.d.control())
	cancel()
	switch {
	case err == nil:
	case errors.Is(err, toolbus.ErrOwnedByApp):
		return daemon.ErrAppRunning
	case errors.Is(err, toolbus.ErrHeld) && ctx.Err() != nil:
		return nil
	case errors.Is(err, toolbus.ErrHeld):
		return fmt.Errorf("another Blueline background process kept the tool socket for %s; run `blueline-cli daemon stop` and retry", takeoverWait)
	default:
		return fmt.Errorf("tool host: %w", err)
	}
	defer applog.Start(daemon.LogName, false)() //nolint:contextcheck // log redirection is process-wide, not request-scoped
	api := s.d.startAPI(s.apiAddr)
	close(s.ready)
	select {
	case <-s.d.wake:
	case <-ctx.Done():
	}
	s.d.finish(claim, sock, api) //nolint:contextcheck // saving must complete even as serve stops
	return nil
}

// Yield saves and drops the headless host of the project at the canonical
// root, if there is one, so another session can take the project. It
// refuses while an agent's call runs on it.
func (s *Server) Yield(root string) error { return s.d.yield(root) }
