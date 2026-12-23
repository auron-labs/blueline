// Package projectlock gives one Blueline session at a time a project folder:
// the desktop app, a browser connected to `blueline-cli serve`, the background
// tool host that runs agents' MCP and CLI tool calls, or `blueline-cli agent`.
//
// A lock is an advisory file lock in Blueline's per-user folder, held until it
// is released or the process exits. The holder describes itself in a file
// beside the lock, which a refused session reads to say who has the project.
// The description cannot live in the lock file: on Windows a locked file
// cannot be read or written through another handle, and flock does not share
// its own.
package projectlock

import (
	"blueline/internal/appdata"
	"blueline/internal/atomicfile"
	"blueline/internal/docpath"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

// The kinds of session that hold a project.
const (
	KindDesktop = "desktop" // the Blueline app
	KindWeb     = "web"     // a browser connected to blueline-cli serve
	KindTools   = "tools"   // the tool host running agents' MCP and CLI calls
	KindAgent   = "agent"   // blueline-cli agent
)

// Holder describes the session holding a project.
type Holder struct {
	Kind  string    `json:"kind"`
	PID   int       `json:"pid"`
	Since time.Time `json:"since"`
	// Where says where a web session can be reached, as http://host:port.
	Where string `json:"where,omitempty"`
}

// Lock is a held project.
type Lock struct {
	root string
	f    *flock.Flock
}

// HeldError refuses a project another session holds.
type HeldError struct {
	Root   string
	Holder Holder // zero when the holder had not described itself yet
}

func (e *HeldError) Error() string {
	name := filepath.Base(e.Root)
	h := e.Holder
	var where string
	switch h.Kind {
	case KindDesktop:
		where = "open in the Blueline app"
	case KindWeb:
		where = "open in Blueline in a browser"
		if h.Where != "" {
			where += " at " + h.Where
		}
	case KindTools:
		where = "in use by an agent's tool calls in the Blueline background process"
	case KindAgent:
		where = "in use by blueline-cli agent"
	default:
		return fmt.Sprintf("The project %s is open in another Blueline session. Close it there, then try again.", name)
	}
	return fmt.Sprintf("The project %s is %s (process %d). Close it there, then try again.", name, where, h.PID)
}

// Root is the canonical folder of the held project.
func (l *Lock) Root() string { return l.root }

// Acquire takes the project at root for h without waiting. It returns a
// *HeldError when another session, in this process or another, holds it.
func Acquire(root string, h Holder) (*Lock, error) {
	return acquire(root, h, (*flock.Flock).TryLock)
}

// Wait takes the project at root for h, waiting while another session holds
// it. When ctx ends first it returns the *HeldError Acquire would.
func Wait(ctx context.Context, root string, h Holder) (*Lock, error) {
	return acquire(root, h, func(f *flock.Flock) (bool, error) {
		held, err := f.TryLockContext(ctx, retryDelay)
		if err != nil && ctx.Err() == nil {
			return false, fmt.Errorf("wait: %w", err)
		}
		return held, nil
	})
}

// retryDelay is how often Wait tries the lock again.
const retryDelay = 25 * time.Millisecond

func acquire(root string, h Holder, lock func(*flock.Flock) (bool, error)) (*Lock, error) {
	root = docpath.Canonical(root)
	path, err := lockPath(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("project lock: %w", err)
	}
	f := flock.New(path)
	held, err := lock(f)
	if err != nil {
		return nil, fmt.Errorf("project lock: %w", err)
	}
	if !held {
		holder, err := readHolder(holderPath(path))
		if err != nil {
			slog.Warn("project lock: holder unknown", "root", root, "error", err)
		}
		return nil, &HeldError{Root: root, Holder: holder}
	}
	if h.PID == 0 {
		h.PID = os.Getpid()
	}
	if h.Since.IsZero() {
		h.Since = time.Now()
	}
	if err := atomicfile.WriteJSON(holderPath(path), h, 0o600); err != nil {
		return nil, errors.Join(fmt.Errorf("project lock: describe the holder: %w", err), f.Unlock())
	}
	return &Lock{root: root, f: f}, nil
}

// Release gives the project up. Releasing a released lock does nothing.
func (l *Lock) Release() error {
	if !l.f.Locked() {
		return nil
	}
	// The description goes first: once unlocked, the next holder writes its own.
	if err := os.Remove(holderPath(l.f.Path())); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("release project lock: %w", err)
	}
	if err := l.f.Unlock(); err != nil {
		return fmt.Errorf("release project lock: %w", err)
	}
	return nil
}

// IsHeld reports whether err refuses a project held by another session.
func IsHeld(err error) bool {
	var held *HeldError
	return errors.As(err, &held)
}

// lockPath is the lock file of the project at the canonical root. The file
// stays after release: removing it would let two sessions lock different
// files of the same name.
func lockPath(root string) (string, error) {
	dir, err := appdata.LocksDir()
	if err != nil {
		return "", fmt.Errorf("project lock: %w", err)
	}
	return filepath.Join(dir, appdata.PathKey(root)+".lock"), nil
}

func holderPath(lockPath string) string {
	return strings.TrimSuffix(lockPath, ".lock") + ".json"
}

// readHolder reads the description the holder wrote, or a zero Holder when it
// has not written one yet.
func readHolder(path string) (Holder, error) {
	var h Holder
	data, err := os.ReadFile(path) //nolint:gosec // the holder file under Blueline's folder
	if errors.Is(err, fs.ErrNotExist) {
		return h, nil
	}
	if err != nil {
		return h, fmt.Errorf("read the project lock's holder: %w", err)
	}
	if err := json.Unmarshal(data, &h); err != nil {
		return Holder{}, fmt.Errorf("read the project lock's holder: %w", err)
	}
	return h, nil
}
