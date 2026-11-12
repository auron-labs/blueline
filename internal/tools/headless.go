package tools

// headless.go: the tool host behind the headless commands. It serves designs
// straight from their files, with no window, so the tools an agent uses in the
// editor work without the app. Tools that need the app, such as the browser,
// say so.

import (
	"errors"
	"fmt"
	"maquette/internal/agent"
	"maquette/internal/appdata"
	"maquette/internal/history"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/session"
	"os"
	"path/filepath"
	"sync"
)

var errNoWindowToAsk = errors.New("there is no window to ask the user in; open the design in Maquette and retry")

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

func (e *headlessEnv) RecordVersion(string, []byte, history.Reason) {}

func (e *headlessEnv) OpenDesign(path string) (string, error) { return e.host.OpenHeadless(path) }

func (e *headlessEnv) RenameDesign(string, string) (string, error) {
	return "", needsEditorError("rename_design")
}

func (e *headlessEnv) CloseDesign(path string) {
	if key := e.host.sessionKey(path); key != "" {
		delete(e.host.sessions, key)
	}
}

func (e *headlessEnv) OpenBrowser(*session.Session) (BrowserPage, error) { return nil, ErrNoBrowser }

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
	h := &Host{sessions: map[string]*session.Session{}}
	h.env = &headlessEnv{host: h, mu: &h.mu, project: project, ask: ask}
	return h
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
	d, err := LoadDesign(path)
	if err != nil {
		return "", err
	}
	s := session.New(d)
	s.Save = func() error {
		if err := WriteDesign(path, d); err != nil {
			return err
		}
		s.WS.Dirty = false
		h.RefreshSystemConsumers(path, s)
		return nil
	}
	h.RegisterSession("", path, s)
	return path, nil
}

// WriteDesign writes d to path atomically. A component library records its
// revision and hash as it is written, as the editor does (see SealComponentLibrary).
func WriteDesign(path string, d *mqt.Document) error {
	if _, err := d.SealComponentLibrary(); err != nil {
		return err
	}
	data, err := d.Bytes()
	if err != nil {
		return err
	}
	return appdata.WriteFileAtomic(path, data, 0o644)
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
func LoadDesign(path string) (*mqt.Document, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("read design: %w", err)
	}
	defer func() { _ = f.Close() }()
	abs, _ := filepath.Abs(filepath.Dir(path))
	return mqt.Parse(f, abs)
}
