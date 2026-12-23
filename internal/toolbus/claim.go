package toolbus

import (
	"blueline/internal/poll"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

var (
	// ErrHeld means another process holds the tool socket's lock.
	ErrHeld = errors.New("another process owns the tool socket")
	// ErrOwnedByApp means a Blueline app owns the tool socket and will not
	// give it up.
	ErrOwnedByApp = errors.New("the Blueline app owns the tool socket")
)

const takeoverPoll = 50 * time.Millisecond

// Claim is ownership of the shared tool socket: the lock beside it, held until
// Close or the process exits, and a listener serving the socket. Only the lock
// holder unlinks or listens on the socket path.
type Claim struct {
	lock *flock.Flock
	ln   *net.UnixListener
	path string
	file os.FileInfo
}

// lockPath is the lock beside the socket at sockPath.
func lockPath(sockPath string) string { return strings.TrimSuffix(sockPath, ".sock") + ".lock" }

// TryClaim takes the lock beside sockPath without waiting, removes a stale
// socket file, and serves h on a fresh socket. It returns ErrHeld, touching
// nothing, when another process holds the lock.
func TryClaim(sockPath string, h Handler, ctl Control) (*Claim, error) {
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o700); err != nil {
		return nil, fmt.Errorf("tool socket: %w", err)
	}
	lock := flock.New(lockPath(sockPath))
	held, err := lock.TryLock()
	if err != nil {
		return nil, fmt.Errorf("tool socket lock: %w", err)
	}
	if !held {
		return nil, ErrHeld
	}
	claim, err := listenClaimed(lock, sockPath, h, ctl)
	if err != nil {
		_ = lock.Unlock()
		return nil, err
	}
	return claim, nil
}

func listenClaimed(lock *flock.Flock, sockPath string, h Handler, ctl Control) (*Claim, error) {
	if err := os.Remove(sockPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("tool socket: clear stale socket: %w", err)
	}
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: sockPath, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("tool socket: %w", err)
	}
	file, err := os.Lstat(sockPath)
	if err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("tool socket: %w", err)
	}
	st := SelfStatus(ctl.Owner)
	st.URL = ctl.URL
	serve(ln, h, &owner{Control: ctl, status: st})
	return &Claim{lock: lock, ln: ln, path: sockPath, file: file}, nil
}

// StopServing stops accepting connections on the socket and reports whether
// another process has put its own socket at the path since, which is then
// left in place: that process's files are newer than this one's copies. The
// lock stays held until Close.
func (c *Claim) StopServing() (replaced bool, err error) {
	cur, err := os.Lstat(c.path)
	replaced = !errors.Is(err, fs.ErrNotExist) && (err != nil || !os.SameFile(cur, c.file))
	if replaced {
		c.ln.SetUnlinkOnClose(false)
	}
	if err := c.ln.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		return replaced, fmt.Errorf("close tool socket: %w", err)
	}
	return replaced, nil
}

// Close stops serving and releases the lock.
func (c *Claim) Close() error {
	_, stopErr := c.StopServing()
	if err := c.lock.Unlock(); err != nil {
		return errors.Join(stopErr, fmt.Errorf("release tool socket lock: %w", err))
	}
	return stopErr
}

// Takeover claims the socket like TryClaim, asking the current owner to
// release it first. It asks again when a new owner gets in between, and polls
// the lock until ctx ends. It returns ErrOwnedByApp when a Blueline app owns the
// socket, and ErrHeld when ctx ends first.
func Takeover(ctx context.Context, sockPath string, h Handler, ctl Control) (*Claim, error) {
	asked := 0 // pid of the owner last sent a release
	var claim *Claim
	var err error
	if poll.Until(ctx, takeoverPoll, func() bool {
		claim, err = TryClaim(sockPath, h, ctl)
		if !errors.Is(err, ErrHeld) {
			return true
		}
		if st, stErr := QueryStatus(ctx, sockPath); stErr == nil {
			if st.Owner == OwnerApp {
				err = ErrOwnedByApp
				return true
			}
			if st.PID != asked {
				asked = st.PID
				// A refusal or a late reply changes nothing: the lock
				// decides whether the owner left.
				_ = Release(ctx, sockPath)
			}
		}
		return false
	}) != nil {
		return nil, ErrHeld
	}
	return claim, err
}

// LockHeld reports whether a process holds the lock beside sockPath, which
// tells a caller that asked an owner to leave whether it has.
func LockHeld(sockPath string) bool {
	lock := flock.New(lockPath(sockPath))
	held, err := lock.TryLock()
	if err != nil || !held {
		return err == nil
	}
	_ = lock.Unlock()
	return false
}
