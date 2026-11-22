package daemon

import (
	"blueline/internal/toolbus"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// reclaimEvery is how often a Server without the shared socket tries to claim
// it again. A variable so tests can shorten it.
var reclaimEvery = 2 * time.Second

// Server is the tool host of `blueline-cli serve`, which runs for as long as
// the web server does. It owns the shared tool socket whenever the Blueline app
// does not: it gives the socket up, saving first, when the app asks, and claims
// it again once the socket is free.
type Server struct {
	route func(root string) toolbus.Handler

	mu  sync.Mutex
	cur *daemon // nil while another process owns the socket
}

// NewServer returns a Server that runs the calls for a project route names a
// handler for there, and every other call on a headless host.
func NewServer(route func(root string) toolbus.Handler) *Server {
	return &Server{route: route}
}

// Run serves until ctx ends, then saves every design with unsaved edits. It
// first asks a background daemon that owns the socket to leave; after that it
// only claims the socket when it is free, so two servers do not take it from
// each other in turn.
func (s *Server) Run(ctx context.Context) error {
	sock := toolbus.AppSocketPath()
	first := true
	for {
		d := newDaemon(s.route)
		var claim *toolbus.Claim
		var err error
		if first {
			claim, err = toolbus.Takeover(ctx, sock, d.handle, d.control())
			first = false
		} else {
			claim, err = toolbus.TryClaim(sock, d.handle, d.control())
		}
		switch {
		case err == nil:
			s.serve(ctx, d, claim, sock)
		case errors.Is(err, toolbus.ErrHeld), errors.Is(err, toolbus.ErrOwnedByApp):
		default:
			return fmt.Errorf("tool host: %w", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(reclaimEvery):
		}
	}
}

func (s *Server) serve(ctx context.Context, d *daemon, claim *toolbus.Claim, sock string) {
	s.mu.Lock()
	s.cur = d
	s.mu.Unlock()
	select {
	case <-d.wake:
	case <-ctx.Done():
	}
	s.mu.Lock()
	s.cur = nil
	s.mu.Unlock()
	d.finish(claim, sock)
}

// Yield saves and drops the headless host of the project at the canonical
// root, if there is one, so another session can take the project. It
// refuses while an agent's call runs on it.
func (s *Server) Yield(root string) error {
	s.mu.Lock()
	d := s.cur
	s.mu.Unlock()
	if d == nil {
		return nil
	}
	return d.yield(root)
}
