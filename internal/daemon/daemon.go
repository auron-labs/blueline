// Package daemon runs the tool host for users without the Blueline app: one
// process per user that owns the shared tool socket, keeps one headless tool
// host per project folder, and saves what agents left unsaved when it leaves.
package daemon

import (
	"blueline/internal/docpath"
	"blueline/internal/projectlock"
	"blueline/internal/projects"
	"blueline/internal/toolbus"
	"blueline/internal/toolhost"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/auron-labs/mygo/framework/logging"
)

// idleTimeout is how long the daemon waits without a tool request before it
// leaves. A variable so tests can shorten it.
var idleTimeout = 30 * time.Minute

// replyWait bounds how long leaving waits for the release reply to be written.
const replyWait = 5 * time.Second

// errNoRoot is the refusal of a request that names no project folder: only an
// in-app agent's relay that outlived the app sends none.
var errNoRoot = errors.New("Blueline is not running. Open Blueline with this project, then retry.") //nolint:revive,staticcheck // shown as is to the agent

// errHostBusy refuses to hand a project over while an agent's call runs on it.
var errHostBusy = errors.New("An agent's tool call is running on this project. Try again in a moment.") //nolint:revive,staticcheck // shown as is to the person

type daemon struct {
	mu      sync.Mutex // guards the fields below
	hosts   map[string]*projectHost
	leaving bool
	active  int         // calls running
	pending int         // release requests whose reply is not yet written
	idle    *time.Timer // nil when the daemon stays until released
	url     string      // where its web UI is served, if it serves one

	// route, when set, names the handler of calls for a project another
	// session in this process holds, or nil to run them on a headless host.
	route func(root string) toolbus.Handler

	calls sync.WaitGroup // running calls; added to only under mu while not leaving
	wake  chan struct{}  // asks Run to leave
	done  chan struct{}  // closed once the designs are saved
	saved error          // what failed to save; read after done is closed
}

// projectHost is the headless tool host of one project folder, which it holds
// while it has the host.
type projectHost struct {
	host   *toolhost.Host
	lock   *projectlock.Lock
	active int // calls running on it
}

func newDaemon(route func(string) toolbus.Handler) *daemon {
	return &daemon{hosts: map[string]*projectHost{}, wake: make(chan struct{}, 1), done: make(chan struct{}), route: route}
}

func (d *daemon) control() toolbus.Control {
	return toolbus.Control{Owner: toolbus.OwnerDaemon, URL: d.url, Release: d.release, Replied: d.replied}
}

// Run serves the shared tool socket until the daemon is released or idle,
// saves every design with unsaved edits, and returns. It returns nil at once,
// touching nothing, when another process owns the socket.
func Run() error {
	d := newDaemon(nil)
	d.idle = time.AfterFunc(idleTimeout, d.idleExpired)
	sock, err := toolbus.AppSocketPath()
	if err != nil {
		d.idle.Stop()
		return fmt.Errorf("daemon: %w", err)
	}
	claim, err := toolbus.TryClaim(sock, d.handle, d.control())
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
	d.finish(claim, sock)
	return nil
}

// finish leaves, answers the release requests and gives the socket up.
func (d *daemon) finish(claim *toolbus.Claim, sock string) {
	d.saved = d.leave(claim, sock)
	close(d.done)
	d.awaitReplies()
	if err := claim.Close(); err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "daemon.finish", "daemon", err)
	}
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
	d.stopIdle()
	d.mu.Unlock()

	taken := socketTaken(claim, sock)
	if taken {
		claim.Listener().SetUnlinkOnClose(false)
		slog.Warn("daemon: another process holds the socket now; leaving without saving", "socket", sock)
	}
	if err := claim.Listener().Close(); err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "daemon.leave", "daemon", err)
	}
	d.calls.Wait()

	d.mu.Lock()
	defer d.mu.Unlock()
	var errs []error
	for root, p := range d.hosts {
		if !taken {
			if err := p.host.SyncAndSaveChanged(); err != nil {
				logging.ReportUnexpected(context.Background(), slog.Default(), "daemon.leave", "daemon", fmt.Errorf("daemon: save %s: %w", root, err))
				errs = append(errs, err)
			}
		}
		p.host.StopWatching()
		if err := p.lock.Release(); err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "daemon.leave", "daemon", err)
		}
	}
	clear(d.hosts)
	return errors.Join(errs...)
}

// yield saves and drops the headless host of the project at the canonical
// root, releasing the project for another session. It refuses while a call
// runs on it.
func (d *daemon) yield(root string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	p := d.hosts[root]
	if p == nil {
		return nil
	}
	if p.active > 0 {
		return errHostBusy
	}
	err := p.host.SyncAndSaveChanged()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "daemon.yield", "daemon", fmt.Errorf("daemon: save %s: %w", root, err))
	}
	p.host.StopWatching()
	delete(d.hosts, root)
	if relErr := p.lock.Release(); relErr != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "daemon.yield", "daemon", relErr)
	}
	return err
}

func (d *daemon) stopIdle() {
	if d.idle != nil {
		d.idle.Stop()
	}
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

// begin registers a call on the project at root, taking the project for its
// headless host first. It answers ErrRetry once the daemon is leaving, and a
// projectlock.HeldError while another session holds the project.
func (d *daemon) begin(root string) (*projectHost, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.leaving {
		return nil, toolbus.ErrRetry
	}
	p := d.hosts[root]
	if p == nil {
		lock, err := projectlock.Acquire(root, projectlock.Holder{Kind: projectlock.KindTools})
		if err != nil {
			return nil, err
		}
		p = &projectHost{host: toolhost.NewHeadlessHost(&projects.Project{Name: filepath.Base(root), Path: root}, toolhost.RefuseToAsk), lock: lock}
		d.hosts[root] = p
	}
	d.calls.Add(1)
	d.active++
	p.active++
	d.stopIdle()
	return p, nil
}

func (d *daemon) end(p *projectHost) {
	d.mu.Lock()
	d.active--
	p.active--
	if d.active == 0 && !d.leaving && d.idle != nil {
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
	if d.route != nil {
		if relay := d.route(root); relay != nil {
			return relay(clientID, projectRoot, name, payload)
		}
	}
	p, err := d.begin(root)
	if err != nil {
		return nil, err
	}
	defer d.end(p)
	return p.host.Serve(clientID, projectRoot, name, payload)
}

// canonicalRoot is the docpath.Canonical path of an existing project folder,
// the spelling projectlock and webapp.Server.Route key projects by.
func canonicalRoot(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("project root %q is not an absolute path", root)
	}
	fi, err := os.Stat(root)
	if err != nil {
		return "", fmt.Errorf("project root %s is not an existing folder: %w", root, err)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("project root %s is not an existing folder", root)
	}
	return docpath.Canonical(root), nil
}
