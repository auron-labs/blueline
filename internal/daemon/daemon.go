// Package daemon runs the tool host for users without the Blueline app: one
// process per user that owns the shared tool socket, keeps one headless tool
// host per project folder, and saves what agents left unsaved when it leaves.
package daemon

import (
	"blueline/internal/errreport"
	"blueline/internal/projects"
	"blueline/internal/toolbus"
	"blueline/internal/toolhost"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// idleTimeout is how long the daemon waits without a tool request before it
// leaves. A variable so tests can shorten it.
var idleTimeout = 30 * time.Minute

// replyWait bounds how long leaving waits for the release reply to be written.
const replyWait = 5 * time.Second

// errNoRoot is the refusal of a request that names no project folder: only an
// in-app agent's relay that outlived the app sends none.
var errNoRoot = errors.New("Blueline is not running. Open Blueline with this project, then retry.") //nolint:revive,staticcheck // shown as is to the agent

type daemon struct {
	mu      sync.Mutex // guards the fields below
	hosts   map[string]*toolhost.Host
	leaving bool
	active  int // calls running
	pending int // release requests whose reply is not yet written
	idle    *time.Timer

	calls sync.WaitGroup // running calls; added to only under mu while not leaving
	wake  chan struct{}  // asks Run to leave
	done  chan struct{}  // closed once the designs are saved
	saved error          // what failed to save; read after done is closed
}

// Run serves the shared tool socket until the daemon is released or idle,
// saves every design with unsaved edits, and returns. It returns nil at once,
// touching nothing, when another process owns the socket.
func Run() error {
	d := &daemon{hosts: map[string]*toolhost.Host{}, wake: make(chan struct{}, 1), done: make(chan struct{})}
	d.idle = time.AfterFunc(idleTimeout, d.idleExpired)
	sock := toolbus.AppSocketPath()
	claim, err := toolbus.TryClaim(sock, d.handle, toolbus.Control{Owner: toolbus.OwnerDaemon, Release: d.release, Replied: d.replied})
	if errors.Is(err, toolbus.ErrHeld) {
		d.idle.Stop()
		return nil
	}
	if err != nil {
		d.idle.Stop()
		return fmt.Errorf("daemon: %w", err)
	}
	defer redirectLog()()

	<-d.wake
	d.saved = d.leave(claim, sock)
	close(d.done)
	d.awaitReplies()
	if err := claim.Close(); err != nil {
		errreport.Capture(err)
		log.Print(err)
	}
	return nil
}

func (d *daemon) idleExpired() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.active == 0 && !d.leaving {
		d.requestLeave()
	}
}

func (d *daemon) requestLeave() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// release is the control handler: it makes the daemon leave and answers with
// what failed to save once it has.
func (d *daemon) release() error {
	d.mu.Lock()
	d.pending++
	d.mu.Unlock()
	d.requestLeave()
	<-d.done
	return d.saved
}

func (d *daemon) replied() {
	d.mu.Lock()
	d.pending--
	d.mu.Unlock()
}

// awaitReplies holds the lock until the release reply is on the wire: the
// process exits when Run returns, which would drop an unwritten reply.
func (d *daemon) awaitReplies() {
	deadline := time.Now().Add(replyWait)
	for time.Now().Before(deadline) {
		d.mu.Lock()
		n := d.pending
		d.mu.Unlock()
		if n == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// leave marks the daemon leaving, closes the socket, waits for running calls
// and saves every design, unless the socket path was taken by another process,
// whose files are then newer than this daemon's copies.
func (d *daemon) leave(claim *toolbus.Claim, sock string) error {
	d.mu.Lock()
	d.leaving = true
	d.idle.Stop()
	d.mu.Unlock()

	taken := socketTaken(claim, sock)
	if taken {
		claim.Listener().SetUnlinkOnClose(false)
		log.Printf("daemon: %s now holds another process's socket; leaving without saving", sock)
	}
	if err := claim.Listener().Close(); err != nil {
		errreport.Capture(err)
		log.Print(err)
	}
	d.calls.Wait()

	d.mu.Lock()
	defer d.mu.Unlock()
	var errs []error
	for root, h := range d.hosts {
		if !taken {
			if err := h.SyncAndSaveChanged(); err != nil {
				errreport.Capture(err)
				log.Printf("daemon: save %s: %v", root, err)
				errs = append(errs, err)
			}
		}
		h.StopWatching()
	}
	return errors.Join(errs...)
}

// socketTaken reports whether sock now holds a file other than the socket the
// claim created.
func socketTaken(claim *toolbus.Claim, sock string) bool {
	cur, err := os.Stat(sock)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	return err != nil || !os.SameFile(cur, claim.SocketFile())
}

// begin registers a call on the project at root, answering ErrRetry once the
// daemon is leaving.
func (d *daemon) begin(root string) (*toolhost.Host, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.leaving {
		return nil, toolbus.ErrRetry
	}
	d.calls.Add(1)
	d.active++
	d.idle.Stop()
	h := d.hosts[root]
	if h == nil {
		h = toolhost.NewHeadlessHost(&projects.Project{Name: filepath.Base(root), Path: root}, toolhost.RefuseToAsk)
		d.hosts[root] = h
	}
	return h, nil
}

func (d *daemon) end() {
	d.mu.Lock()
	d.active--
	if d.active == 0 && !d.leaving {
		d.idle.Reset(idleTimeout)
	}
	d.mu.Unlock()
	d.calls.Done()
}

func (d *daemon) handle(clientID, projectRoot, name string, payload json.RawMessage) (json.RawMessage, error) {
	if projectRoot == "" {
		return nil, errNoRoot
	}
	root, err := canonicalRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	h, err := d.begin(root)
	if err != nil {
		return nil, err
	}
	defer d.end()
	return h.Serve(clientID, projectRoot, name, payload)
}

// canonicalRoot is the absolute, cleaned, symlink-resolved path of an
// existing project folder.
func canonicalRoot(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("project root %q is not an absolute path", root)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(root))
	if err != nil {
		return "", fmt.Errorf("project root %s is not an existing folder: %w", root, err)
	}
	if fi, err := os.Stat(resolved); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("project root %s is not an existing folder", root)
	}
	return resolved, nil
}
