// Package projectlock gives one Blueline session at a time a project folder:
// the desktop app, a browser connected to `blueline-cli serve`, the background
// tool host that runs agents' MCP and CLI tool calls, or `blueline-cli agent`.
//
// A lock is an advisory file lock in Blueline's per-user folder, held until it
// is released or the process exits. The holder describes itself in the file so
// a refused session can say who has the project.
package projectlock

import (
	"blueline/internal/appdata"
	"blueline/internal/ble"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
	root = ble.CanonicalDocumentPath(root)
	path, err := lockPath(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("project lock: %w", err)
	}
	f := flock.New(path)
	held, err := f.TryLock()
	if err != nil {
		return nil, fmt.Errorf("project lock: %w", err)
	}
	if !held {
		return nil, &HeldError{Root: root, Holder: readHolder(path)}
	}
	if h.PID == 0 {
		h.PID = os.Getpid()
	}
	if h.Since.IsZero() {
		h.Since = time.Now()
	}
	// The description is best effort: the lock is what excludes others.
	if data, err := json.Marshal(h); err == nil {
		_ = os.WriteFile(path, data, 0o600)
	}
	return &Lock{root: root, f: f}, nil
}

// Release gives the project up. Releasing a released lock does nothing.
func (l *Lock) Release() error {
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
	dir, err := appdata.Dir()
	if err != nil {
		return "", fmt.Errorf("project lock: %w", err)
	}
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(dir, "locks", hex.EncodeToString(sum[:12])+".lock"), nil
}

func readHolder(path string) Holder {
	var h Holder
	if data, err := os.ReadFile(path); err == nil { //nolint:gosec // the lock file under Blueline's folder
		_ = json.Unmarshal(data, &h)
	}
	return h
}
