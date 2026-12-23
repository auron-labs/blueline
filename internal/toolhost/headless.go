package toolhost

// headless.go: the tool host behind the headless commands. It serves designs
// straight from their files, with no window, so the tools an agent uses in the
// editor work without the app. Tools that need the app, such as the browser,
// say so.

import (
	"blueline/internal/agent"
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/pagecapture"
	"blueline/internal/projects"
	"blueline/internal/session"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/auron-labs/mygo/framework/logging"
)

var errNoWindowToAsk = errors.New("there is no window to ask the user in; open the design in Blueline and retry")

type headlessEnv struct {
	host    *Host
	mu      *sync.Mutex // the host's, so concurrent clients are served one at a time
	project *projects.Project
	ask     func(agent.Permission) (agent.Decision, error)
}

func (e *headlessEnv) Serve(_ bool, run func()) {
	e.mu.Lock()
	defer e.mu.Unlock()
	run()
}

func (e *headlessEnv) OnMain(fn func()) { fn() }

// RecordVersion keeps a version in the history the app shows. History is best
// effort: failures are logged and never fail a tool call.
func (e *headlessEnv) RecordVersion(path string, data []byte, reason history.Reason) {
	store, err := history.DefaultStore()
	if err == nil {
		_, err = store.Record(path, data, reason)
	}
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "headlessEnv.RecordVersion", "toolhost", fmt.Errorf("history: record %s (%s): %w", path, reason, err))
	}
}

func (e *headlessEnv) OpenDesign(path string) (string, error) { return e.host.OpenHeadless(path) }

// RenameDesign renames the design's file. The session keeps its unsaved edits
// and saves to the new path from then on; the tool registers it there.
func (e *headlessEnv) RenameDesign(from, to string) (string, error) {
	if err := os.Rename(from, to); err != nil {
		return "", fmt.Errorf("move the file: %w", err)
	}
	if s := e.host.Session(from); s != nil {
		s.Save = e.host.saveToFile(to, s)
	}
	store, err := history.DefaultStore()
	if err == nil {
		err = store.Move(from, to)
	}
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "headlessEnv.RenameDesign", "toolhost", fmt.Errorf("history: move %s to %s: %w", from, to, err))
	}
	if err := projects.RenameRememberedDesign(from, to); err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "headlessEnv.RenameDesign", "toolhost", fmt.Errorf("rename remembered design %s: %w", from, err))
	}
	return to, nil
}

func (e *headlessEnv) CloseDesign(path string) {
	if key := e.host.sessionKey(path); key != "" {
		delete(e.host.sessions, key)
	}
}

func (e *headlessEnv) OpenBrowser(*session.Session) (pagecapture.Page, error) {
	return nil, ErrNoBrowser
}

func (e *headlessEnv) ActiveProject() *projects.Project { return e.project }

func (e *headlessEnv) RegisteredProjects() ([]projects.Project, error) {
	if e.project == nil {
		return nil, nil
	}
	return []projects.Project{*e.project}, nil
}

func (e *headlessEnv) AskUser(p agent.Permission) (agent.Decision, error) { return e.ask(p) }

// NewHeadlessHost returns a tool host for designs in project, which is nil for
// a design outside a project. Saving writes the file directly. ask answers the
// requests for a decision (see DenyPermission).
func NewHeadlessHost(project *projects.Project, ask func(agent.Permission) (agent.Decision, error)) *Host {
	h := &Host{sessions: map[string]*session.Session{}, disk: newDiskSync()}
	h.env = &headlessEnv{host: h, mu: &h.mu, project: project, ask: ask}
	return h
}

func (h *Host) headless() bool {
	_, ok := h.env.(*headlessEnv)
	return ok
}

// RefuseToAsk denies every request for a decision: a headless run has no
// window to ask the user in.
func RefuseToAsk(agent.Permission) (agent.Decision, error) { return agent.Deny, errNoWindowToAsk }

// DenyPermission is the answer to a request nobody is there to approve.
func DenyPermission(report func(agent.Permission)) func(agent.Permission) (agent.Decision, error) {
	return func(p agent.Permission) (agent.Decision, error) {
		report(p)
		return agent.Deny, nil
	}
}

// OpenHeadless loads the design at path as a session, or returns the path of
// the one already open.
func (h *Host) OpenHeadless(path string) (string, error) {
	if key := h.sessionKey(path); key != "" {
		return key, nil
	}
	d, sum, err := loadDesignFile(path)
	if err != nil {
		return "", err
	}
	s := session.New(d)
	s.Save = h.saveToFile(path, s)
	h.RegisterSession("", path, s)
	h.disk.sums[s] = sum
	h.watch(path)
	return path, nil
}

// saveToFile is the session's Save: it writes the design to path and keeps a
// version, as the app does for every file it writes.
func (h *Host) saveToFile(path string, s *session.Session) func() error {
	return func() error {
		written, err := writeDesign(path, s.Doc)
		if err != nil {
			return err
		}
		h.disk.sums[s] = sumOf(written)
		s.WS.Dirty = false
		h.RefreshSystemConsumers(path, s)
		if data, err := s.Doc.Bytes(); err == nil {
			h.env.RecordVersion(path, data, history.Autosaved)
		}
		return nil
	}
}

// WriteDesign writes d to path atomically. A component library records its
// revision and hash as it is written, as the editor does (see SealComponentLibrary).
func WriteDesign(path string, d *ble.Document) error {
	_, err := writeDesign(path, d)
	return err
}

// writeDesign is WriteDesign, returning the bytes it wrote.
func writeDesign(path string, d *ble.Document) ([]byte, error) {
	if _, err := d.SealComponentLibrary(); err != nil {
		return nil, err
	}
	data, err := d.Bytes()
	if err != nil {
		return nil, err
	}
	return data, atomicfile.WriteFile(path, data, 0o644)
}

// SaveChanged saves every design with unsaved changes, stopping at the first
// that fails.
func (h *Host) SaveChanged() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for path, s := range h.sessions {
		if !s.WS.Dirty {
			continue
		}
		if err := s.Save(); err != nil {
			return fmt.Errorf("save %s: %w", path, err)
		}
	}
	return nil
}

// SyncAndSaveChanged reloads the open designs whose files changed outside,
// then saves every design that still has unsaved changes, trying all of them.
// A design whose file changed outside keeps the file's content and its unsaved
// edits are dropped, and logged.
func (h *Host) SyncAndSaveChanged() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for key := range h.sessions {
		h.disk.markChanged(key)
	}
	h.syncWithDisk()
	for _, note := range h.disk.notes {
		logging.ReportUnexpected(context.Background(), slog.Default(), "Host.SyncAndSaveChanged", "toolhost", note.err)
	}
	var errs []error
	for path, s := range h.sessions {
		if !s.WS.Dirty {
			continue
		}
		if err := s.Save(); err != nil {
			errs = append(errs, fmt.Errorf("save %s: %w", path, err))
		}
	}
	return errors.Join(errs...)
}

// Session is the open design at path, or nil.
func (h *Host) Session(path string) *session.Session { return h.sessions[h.sessionKey(path)] }

// Dirty reports whether any open design has unsaved changes.
func (h *Host) Dirty() bool {
	for _, s := range h.sessions {
		if s.WS.Dirty {
			return true
		}
	}
	return false
}

// LoadDesign reads and parses the design file at path, resolving its imports
// relative to the file.
func LoadDesign(path string) (*ble.Document, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read design: %w", err)
	}
	defer func() { _ = f.Close() }()
	abs, _ := filepath.Abs(filepath.Dir(path))
	return ble.Parse(f, abs)
}

// LoadSession loads the design at path into a session with the fonts and
// Iconify icons it uses, so it renders and measures as it does in the app.
func LoadSession(path string) (*session.Session, error) {
	d, err := LoadDesign(path)
	if err != nil {
		return nil, err
	}
	s := session.New(d)
	s.LoadMissingFonts()
	s.LoadMissingIconifyIcons()
	return s, nil
}
