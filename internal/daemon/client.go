// Package daemon reaches the owner of the shared tool socket: the Blueline
// app when it runs, otherwise the background process for users without the
// app, which it starts when nothing runs. The background process itself is
// daemon/server.
package daemon

import (
	"blueline/internal/applog"
	"blueline/internal/poll"
	"blueline/internal/toolbus"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"
)

const (
	// findBudget bounds finding the owner: starting the daemon, waiting for
	// its socket and following retries. A running call is not bounded by it.
	findBudget = 5 * time.Second
	// respawnAfter is the least time between daemon starts by one caller, so a
	// daemon that cannot start is not retried in a tight loop.
	respawnAfter = 500 * time.Millisecond
	findPoll     = 25 * time.Millisecond
)

// LogName names the background process's log in the app's log folder.
const LogName = "daemon"

// ErrAppRunning refuses to serve the web UI while the Blueline app owns the
// shared socket.
var ErrAppRunning = errors.New("the Blueline app is running and owns the tool socket; close it to use the web UI")

// Client sends one caller's tool calls to the owner of the shared tool
// socket. The first of its calls that reaches a daemon built from another
// executable asks that daemon to leave, so the caller's retry starts its own
// build's; it does so once, so two builds replace each other's daemon once
// per client rather than on every call.
type Client struct {
	ID string // names the caller to the tool host
	// MayStart lets the client start the daemon when nothing runs, and
	// replace one from another build.
	MayStart bool

	mu           sync.Mutex
	buildChecked bool
	// ownerAsked is set while the owner is known not to be a daemon, until a
	// failed dial or a retry says the owner may have changed.
	ownerAsked bool
}

// Call runs a tool call on the owner of the shared tool socket, for the
// project at projectRoot with its code in codeRoot ("" when unknown). It starts the daemon when nothing
// listens and MayStart is set, and it follows an owner that asks to be found
// again, all within one budget of a few seconds. A call that was sent and got
// no reply is returned as an error and never sent again.
func (c *Client) Call(ctx context.Context, projectRoot, codeRoot, name string, args json.RawMessage) (json.RawMessage, error) {
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = find(ctx, sock, c.MayStart, func(ctx context.Context) error {
		if c.MayStart {
			if err := c.replaceStaleDaemon(ctx, sock); err != nil {
				return err
			}
		}
		var err error
		result, err = toolbus.Call(ctx, sock, c.ID, projectRoot, codeRoot, name, args)
		var dial *toolbus.DialError
		if errors.As(err, &dial) || errors.Is(err, toolbus.ErrRetry) {
			c.ownerChanged()
		}
		return err
	})
	return result, err
}

func (c *Client) ownerChanged() {
	c.mu.Lock()
	c.ownerAsked = false
	c.mu.Unlock()
}

// replaceStaleDaemon runs on the first call that reaches a daemon: when the
// daemon was built from another executable than this one, it asks it to leave
// so the caller's retry starts this build's. An app is never replaced, and a
// daemon that cannot be asked is used as it is.
func (c *Client) replaceStaleDaemon(ctx context.Context, sock string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.buildChecked || c.ownerAsked {
		return nil
	}
	st, err := toolbus.QueryStatus(ctx, sock)
	if _, ok := errors.AsType[*toolbus.DialError](err); ok {
		return err
	}
	if err != nil || st.Owner != toolbus.OwnerDaemon {
		c.ownerAsked = true
		return nil
	}
	c.buildChecked = true
	if st.SameBuild(toolbus.SelfStatus(toolbus.OwnerDaemon)) {
		return nil
	}
	// A daemon that refuses or does not answer changes nothing: the call goes
	// to whichever owner answers.
	_ = toolbus.Release(ctx, sock)
	return toolbus.ErrRetry
}

// Owner asks the owner of the shared tool socket who it is. A
// *toolbus.DialError means nobody owns it.
func Owner(ctx context.Context) (toolbus.Status, error) {
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		return toolbus.Status{}, err
	}
	return toolbus.QueryStatus(ctx, sock)
}

// EnsureStarted makes sure an owner is running, starting the daemon if not,
// and returns it.
func EnsureStarted(ctx context.Context) (toolbus.Status, error) {
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		return toolbus.Status{}, err
	}
	var st toolbus.Status
	err = find(ctx, sock, true, func(ctx context.Context) error {
		var err error
		st, err = toolbus.QueryStatus(ctx, sock)
		return err
	})
	return st, err
}

// StartServing starts a detached daemon that serves the web UI at host:port,
// taking over a running background process, and returns its status once it
// answers with the address it serves at. A daemon already serving is returned
// as it is.
func StartServing(ctx context.Context, host string, port int) (toolbus.Status, error) {
	if st, err := Owner(ctx); err == nil {
		switch {
		case st.URL != "":
			return st, nil
		case st.Owner == toolbus.OwnerApp:
			return st, ErrAppRunning
		}
	}
	if err := spawnDaemon("--serve", "--host", host, "--port", strconv.Itoa(port)); err != nil { //nolint:contextcheck // the daemon detaches from this call
		return toolbus.Status{}, err
	}
	var st toolbus.Status
	if poll.Until(ctx, findPoll, func() bool {
		var err error
		st, err = Owner(ctx)
		return err == nil && st.URL != ""
	}) != nil {
		return toolbus.Status{}, fmt.Errorf("the Blueline web UI did not start; see %s", applog.Path(LogName))
	}
	return st, nil
}

// Stop asks a running daemon to save and exit, and returns once it has left.
// It returns the owner it found, and a *toolbus.DialError when nobody runs.
// Nothing happens when the app owns the tool host. A save error from the
// daemon is returned.
func Stop(ctx context.Context) (toolbus.Status, error) {
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		return toolbus.Status{}, err
	}
	st, err := Owner(ctx)
	if err != nil || st.Owner != toolbus.OwnerDaemon {
		return st, err
	}
	if err := toolbus.Release(ctx, sock); err != nil {
		return st, err
	}
	err = poll.Until(ctx, findPoll, func() bool {
		if !toolbus.LockHeld(sock) {
			return true
		}
		// A daemon that was still starting may have taken the lock over.
		cur, err := Owner(ctx)
		return err == nil && cur.PID != st.PID
	})
	if err != nil {
		return st, fmt.Errorf("wait for the Blueline background process to exit: %w", err)
	}
	return st, nil
}

// find runs try until it neither fails to dial nor gets a retry. A failed
// dial starts the daemon when mayStart is set and no process holds the lock; a
// retry means the owner is leaving, so the next daemon may be started at once.
func find(ctx context.Context, sock string, mayStart bool, try func(context.Context) error) error {
	budget, cancel := context.WithTimeout(ctx, findBudget)
	defer cancel()
	var lastSpawn time.Time
	var err error
	waitErr := poll.Until(budget, findPoll, func() bool {
		err = try(ctx)
		var dial *toolbus.DialError
		switch {
		case errors.As(err, &dial):
			if !mayStart {
				return true
			}
			// A held lock with nothing listening is a daemon that is starting
			// or leaving: starting another would only lose to it.
			if time.Since(lastSpawn) >= respawnAfter && !toolbus.LockHeld(sock) {
				if err = Spawn(); err != nil {
					return true
				}
				lastSpawn = time.Now()
			}
			return false
		case errors.Is(err, toolbus.ErrRetry):
			lastSpawn = time.Time{}
			return false
		}
		return true
	})
	switch {
	case waitErr == nil:
		return err
	case ctx.Err() != nil:
		return fmt.Errorf("find the Blueline tool host: %w", ctx.Err())
	}
	return fmt.Errorf("the Blueline background process did not start; see %s", applog.Path(LogName))
}
