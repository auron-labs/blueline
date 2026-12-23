package daemon

import (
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

// Call runs a tool call on the owner of the shared tool socket, for the
// project at projectRoot ("" when unknown). When nothing listens and
// mayStart is set it starts the daemon, and it follows an owner that asks to
// be found again, all within one budget of a few seconds. A call that was
// sent and got no reply is returned as an error and never sent again.
func Call(ctx context.Context, clientID, projectRoot, name string, args json.RawMessage, mayStart bool) (json.RawMessage, error) {
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		return nil, err
	}
	var result json.RawMessage
	err = find(ctx, sock, mayStart, func(ctx context.Context) error {
		// A caller that may not start a daemon may not replace one either.
		if mayStart {
			if err := replaceStaleDaemon(ctx); err != nil {
				return err
			}
		}
		var err error
		result, err = toolbus.Call(ctx, sock, clientID, projectRoot, name, args)
		return err
	})
	return result, err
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
	for {
		if st, err := Owner(ctx); err == nil && st.URL != "" {
			return st, nil
		}
		select {
		case <-ctx.Done():
			return toolbus.Status{}, fmt.Errorf("the Blueline web UI did not start; see %s", logPath())
		case <-time.After(findPoll):
		}
	}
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
	for toolbus.LockHeld(sock) {
		// A daemon that was still starting may have taken the lock over.
		if cur, err := Owner(ctx); err == nil && cur.PID != st.PID {
			return st, nil
		}
		select {
		case <-ctx.Done():
			return st, fmt.Errorf("wait for the Blueline background process to exit: %w", ctx.Err())
		case <-time.After(findPoll):
		}
	}
	return st, nil
}

// find runs try until it neither fails to dial nor gets a retry. A failed
// dial starts the daemon when mayStart is set and no process holds the lock; a
// retry means the owner is leaving, so the next daemon may be started at once.
func find(ctx context.Context, sock string, mayStart bool, try func(context.Context) error) error {
	deadline := time.Now().Add(findBudget)
	var lastSpawn time.Time
	for {
		err := try(ctx)
		var dial *toolbus.DialError
		switch {
		case errors.As(err, &dial):
			ownerChanged()
			if !mayStart {
				return err
			}
			// A held lock with nothing listening is a daemon that is starting
			// or leaving: starting another would only lose to it.
			if time.Since(lastSpawn) >= respawnAfter && !toolbus.LockHeld(sock) {
				if err := Spawn(); err != nil {
					return err
				}
				lastSpawn = time.Now()
			}
		case errors.Is(err, toolbus.ErrRetry):
			ownerChanged()
			lastSpawn = time.Time{}
		default:
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the Blueline background process did not start; see %s", logPath())
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("find the Blueline tool host: %w", ctx.Err())
		case <-time.After(findPoll):
		}
	}
}

var (
	buildMu sync.Mutex
	// buildChecked is set once a daemon's build was compared with this one's.
	// It is never cleared, so two builds replace each other's daemon once per
	// process rather than on every call.
	buildChecked bool
	// ownerAsked is set while the owner is known not to be a daemon, until a
	// failed dial or a retry says the owner may have changed.
	ownerAsked bool
)

func ownerChanged() {
	buildMu.Lock()
	ownerAsked = false
	buildMu.Unlock()
}

// replaceStaleDaemon runs once per process, on the first call that reaches a
// daemon: when the daemon was built from another executable than this one, it
// asks it to leave so the caller's retry starts this build's. An app is never
// replaced, and a daemon that cannot be asked is used as it is.
func replaceStaleDaemon(ctx context.Context) error {
	buildMu.Lock()
	defer buildMu.Unlock()
	if buildChecked || ownerAsked {
		return nil
	}
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		return err
	}
	st, err := toolbus.QueryStatus(ctx, sock)
	if _, ok := errors.AsType[*toolbus.DialError](err); ok {
		return err
	}
	if err != nil || st.Owner != toolbus.OwnerDaemon {
		ownerAsked = true
		return nil
	}
	buildChecked = true
	self := toolbus.SelfStatus(toolbus.OwnerDaemon)
	if st.Build == self.Build && st.Executable == self.Executable && st.Size == self.Size && st.ModTime.Equal(self.ModTime) {
		return nil
	}
	// A daemon that refuses or does not answer changes nothing: the call goes
	// to whichever owner answers.
	_ = toolbus.Release(ctx, sock)
	return toolbus.ErrRetry
}
