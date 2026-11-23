package toolbus

import (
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
	file os.FileInfo
}

// TryClaim takes the lock beside sockPath without waiting, removes a stale
// socket file, and serves h on a fresh socket. It returns ErrHeld, touching
// nothing, when another process holds the lock.
func TryClaim(sockPath string, h Handler, ctl Control) (*Claim, error) {
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o700); err != nil {
		return nil, fmt.Errorf("tool socket: %w", err)
	}
	lock := flock.New(strings.TrimSuffix(sockPath, ".sock") + ".lock")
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
	ctl.status = SelfStatus(ctl.Owner)
	ctl.status.URL = ctl.URL
	serve(ln, h, &ctl)
	return &Claim{lock: lock, ln: ln, file: file}, nil
}

// Listener is the claim's listener. Its default is to unlink the socket path
// on close; call SetUnlinkOnClose(false) when the path now holds someone
// else's socket.
func (c *Claim) Listener() *net.UnixListener { return c.ln }

// SocketFile identifies the socket file the claim created, for os.SameFile
// against the path later.
func (c *Claim) SocketFile() os.FileInfo { return c.file }

// Close stops serving and releases the lock.
func (c *Claim) Close() error {
	lnErr := c.ln.Close()
	unlockErr := c.lock.Unlock()
	if lnErr != nil && !errors.Is(lnErr, net.ErrClosed) {
		return fmt.Errorf("close tool socket: %w", lnErr)
	}
	if unlockErr != nil {
		return fmt.Errorf("release tool socket lock: %w", unlockErr)
	}
	return nil
}

// Takeover claims the socket like TryClaim, asking the current owner to
// release it first. It asks again when a new owner gets in between, and polls
// the lock until ctx ends. It returns ErrOwnedByApp when a Blueline app owns the
// socket, and ErrHeld when ctx ends first.
func Takeover(ctx context.Context, sockPath string, h Handler, ctl Control) (*Claim, error) {
	asked := 0 // pid of the owner last sent a release
	tick := time.NewTicker(takeoverPoll)
	defer tick.Stop()
	for {
		claim, err := TryClaim(sockPath, h, ctl)
		if !errors.Is(err, ErrHeld) {
			return claim, err
		}
		if st, err := QueryStatus(ctx, sockPath); err == nil {
			if st.Owner == OwnerApp {
				return nil, ErrOwnedByApp
			}
			if st.PID != asked {
				asked = st.PID
				// A refusal or a late reply changes nothing: the lock
				// decides whether the owner left.
				_ = Release(ctx, sockPath)
			}
		}
		select {
		case <-ctx.Done():
			return nil, ErrHeld
		case <-tick.C:
		}
	}
}

// LockHeld reports whether a process holds the lock beside sockPath, which
// tells a caller that asked an owner to leave whether it has.
func LockHeld(sockPath string) bool {
	lock := flock.New(strings.TrimSuffix(sockPath, ".sock") + ".lock")
	held, err := lock.TryLock()
	if err != nil || !held {
		return err == nil
	}
	_ = lock.Unlock()
	return false
}
