// Package server is the background process that runs the tool host for users
// without the Blueline app: one process per user that owns the shared tool
// socket and the browser extension's API, keeps one headless tool host per
// project folder, and saves what agents left unsaved when it leaves.
package server

import (
	"blueline/internal/applog"
	"blueline/internal/daemon"
	"blueline/internal/docpath"
	"blueline/internal/extapi"
	"blueline/internal/projectlock"
	"blueline/internal/projects"
	"blueline/internal/toolbus"
	"blueline/internal/toolhost"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

// replyWait bounds how long leaving waits for release replies to be written.
const replyWait = 5 * time.Second

// errNoRoot is the refusal of a request that names no project folder: only an
// in-app agent's relay that outlived the app sends none.
var errNoRoot = errors.New("Blueline is not running. Open Blueline with this project, then retry.") //nolint:revive,staticcheck // shown as is to the agent

// errHostBusy refuses to hand a project over while an agent's call runs on it.
var errHostBusy = errors.New("An agent's tool call is running on this project. Try again in a moment.") //nolint:revive,staticcheck // shown as is to the person

// service is the state of the background process.
type service struct {
	mu      sync.Mutex // guards the fields below
	hosts   map[string]*projectHost
	leaving bool
	active  int           // calls running
	pending int           // release requests whose reply is not yet written
	drained chan struct{} // closed once pending drops to 0, while leaving waits for it
	idle    *time.Timer   // nil when the daemon stays until released
	url     string        // where its web UI is served, if it serves one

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

func newService(route func(string) toolbus.Handler) *service {
	return &service{hosts: map[string]*projectHost{}, wake: make(chan struct{}, 1), done: make(chan struct{}), route: route}
}

func (d *service) control() toolbus.Control {
	return toolbus.Control{Owner: toolbus.OwnerDaemon, URL: d.url, Release: d.release, Replied: d.replied}
}

// Run serves the shared tool socket, and the browser extension's API on
// apiAddr, until the daemon is released or idle, saves every design with
// unsaved edits, and returns. It returns nil at once, touching nothing, when
// another process owns the socket.
func Run(apiAddr string) error {
	d := newService(nil)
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
	// The log moves only once the daemon owns the socket, so a daemon that
	// lost never rotates the owner's crash log.
	defer applog.Start(daemon.LogName, false)()
	api := d.startAPI(apiAddr)

	<-d.wake
	d.finish(claim, sock, api)
	return nil
}

// startAPI serves the browser extension's API on addr. The socket matters
// more than the extension: a taken port is logged, and the daemon runs on.
func (d *service) startAPI(addr string) *extapi.Server {
	api, err := extapi.Start(addr, toolbus.OwnerDaemon, d.handle)
	if err != nil {
		slog.Warn("browser extension API did not start", "error", err)
	}
	return api
}

// finish leaves, answers the release requests and gives the socket and the
// extension's API up.
func (d *service) finish(claim *toolbus.Claim, sock string, api *extapi.Server) {
	d.saved = d.leave(claim, sock)
	close(d.done)
	d.awaitReplies()
	if api != nil {
		if err := api.Close(); err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "daemon.finish", "daemon", err)
		}
	}
	if err := claim.Close(); err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "daemon.finish", "daemon", err)
	}
}

func (d *service) idleExpired() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.active == 0 && !d.leaving {
		d.requestLeave()
	}
}

func (d *service) requestLeave() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

// release is the control handler: it makes the daemon leave and answers with
// what failed to save once it has.
func (d *service) release() error {
	d.mu.Lock()
	d.pending++
	d.mu.Unlock()
	d.requestLeave()
	<-d.done
	return d.saved
}

func (d *service) replied() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pending--
	if d.pending == 0 && d.drained != nil {
		close(d.drained)
		d.drained = nil
	}
}

// awaitReplies holds the lock until the release replies are on the wire: the
// process exits when Run returns, which would drop an unwritten reply.
func (d *service) awaitReplies() {
	d.mu.Lock()
	if d.pending == 0 {
		d.mu.Unlock()
		return
	}
	drained := make(chan struct{})
	d.drained = drained
	d.mu.Unlock()
	select {
	case <-drained:
	case <-time.After(replyWait):
		slog.Warn("daemon: leaving with a release reply unwritten", "waited", replyWait)
	}
}

// leave marks the daemon leaving, closes the socket, waits for running calls
// and saves every design, unless the socket path was taken by another process,
// whose files are then newer than this daemon's copies.
func (d *service) leave(claim *toolbus.Claim, sock string) error {
	d.mu.Lock()
	d.leaving = true
	d.stopIdle()
	d.mu.Unlock()

	taken, err := claim.StopServing()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "daemon.leave", "daemon", err)
	}
	if taken {
		slog.Warn("daemon: another process holds the socket now; leaving without saving", "socket", sock)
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
func (d *service) yield(root string) error {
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

func (d *service) stopIdle() {
	if d.idle != nil {
		d.idle.Stop()
	}
}

// begin registers a call on the project at root, taking the project for its
// headless host first. It answers ErrRetry once the daemon is leaving, and a
// projectlock.HeldError while another session holds the project.
func (d *service) begin(root string) (*projectHost, error) {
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

func (d *service) end(p *projectHost) {
	d.mu.Lock()
	d.active--
	p.active--
	if d.active == 0 && !d.leaving && d.idle != nil {
		d.idle.Reset(idleTimeout)
	}
	d.mu.Unlock()
	d.calls.Done()
}

func (d *service) handle(clientID, projectRoot, codeRoot, name string, payload json.RawMessage) (json.RawMessage, error) {
	if projectRoot == "" {
		return nil, errNoRoot
	}
	root, err := canonicalRoot(projectRoot)
	if err != nil {
		return nil, err
	}
	if d.route != nil {
		if relay := d.route(root); relay != nil {
			return relay(clientID, projectRoot, codeRoot, name, payload)
		}
	}
	p, err := d.begin(root)
	if err != nil {
		return nil, err
	}
	defer d.end(p)
	return p.host.Serve(clientID, projectRoot, codeRoot, name, payload)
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
