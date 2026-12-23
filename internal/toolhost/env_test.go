package toolhost

import (
	"blueline/internal/agent"
	"blueline/internal/history"
	"blueline/internal/pagecapture"
	"blueline/internal/projects"
	"blueline/internal/session"
	"errors"
	"sync"
)

// fakeEnv is a Env for tests: each hook a test sets replaces the default,
// which behaves like a headless run that has no editor to open designs in.
type fakeEnv struct {
	mu          *sync.Mutex
	dispatch    func(func()) // the UI thread; unset, requests are served one at a time
	record      func(path string, data []byte, reason history.Reason)
	open        func(path string) (string, error)
	rename      func(from, to string) (string, error)
	close       func(path string)
	browser     func(*session.Session) (pagecapture.Page, error)
	active      func() *projects.Project
	projectList func() []projects.Project // unset, the registered projects
	ask         func(agent.Permission) (agent.Decision, error)
}

func newTestHost(sessions map[string]*session.Session) *Host {
	h := &Host{sessions: sessions}
	h.env = &fakeEnv{mu: &h.mu}
	return h
}

func testEnv(h *Host) *fakeEnv { return h.env.(*fakeEnv) }

func (e *fakeEnv) Serve(offUI bool, run func()) {
	switch {
	case e.dispatch == nil:
		e.mu.Lock()
		defer e.mu.Unlock()
		run()
	case offUI:
		run()
	default:
		e.dispatch(run)
	}
}

func (e *fakeEnv) OnMain(fn func()) {
	if e.dispatch == nil {
		fn()
		return
	}
	e.dispatch(fn)
}

func (e *fakeEnv) RecordVersion(path string, data []byte, reason history.Reason) {
	if e.record != nil {
		e.record(path, data, reason)
	}
}

func (e *fakeEnv) OpenBrowser(s *session.Session) (pagecapture.Page, error) {
	if e.browser == nil {
		return nil, ErrNoBrowser
	}
	return e.browser(s)
}

func (e *fakeEnv) OpenDesign(path string) (string, error) {
	if e.open == nil {
		return "", errors.New("opening a design needs the Blueline editor")
	}
	return e.open(path)
}

func (e *fakeEnv) RenameDesign(from, to string) (string, error) {
	if e.rename == nil {
		return "", errors.New("rename_design needs the Blueline editor")
	}
	return e.rename(from, to)
}

func (e *fakeEnv) CloseDesign(path string) {
	if e.close != nil {
		e.close(path)
	}
}

func (e *fakeEnv) ActiveProject() *projects.Project {
	if e.active == nil {
		return nil
	}
	return e.active()
}

func (e *fakeEnv) RegisteredProjects() ([]projects.Project, error) {
	if e.projectList == nil {
		return projects.Load()
	}
	return e.projectList(), nil
}

func (e *fakeEnv) AskUser(p agent.Permission) (agent.Decision, error) {
	if e.ask == nil {
		return agent.Deny, errNoWindowToAsk
	}
	return e.ask(p)
}
