package tools

// env.go: what differs between the tools running in the editor app and
// running headless against files.

import (
	"errors"
	"maquette/internal/agent"
	"maquette/internal/history"
	"maquette/internal/projects"
	"maquette/internal/session"
)

// Env is what the tool host needs of where it runs: the editor app, or a
// headless run against files.
type Env interface {
	// Serve runs one tool request. A request for an offUI tool runs on the
	// calling goroutine; any other runs where the tool host's state lives.
	Serve(offUI bool, run func())
	// OnMain runs fn where the tool host's state lives. An offUI tool uses it
	// for its short steps.
	OnMain(fn func())
	RecordVersion(path string, data []byte, reason history.Reason)
	// OpenDesign opens a design in the editor and returns the path it is
	// registered under.
	OpenDesign(path string) (string, error)
	RenameDesign(from, to string) (string, error)
	// CloseDesign closes a design without keeping its unsaved edits.
	CloseDesign(path string)
	// OpenBrowser shows a design's browser pane and returns its page, or
	// ErrNoBrowser when the design has no editor window. Where the tool host's
	// state lives.
	OpenBrowser(s *session.Session) (BrowserPage, error)
	// ActiveProject is the project for clients that are not Agent panel turns.
	ActiveProject() *projects.Project
	// RegisteredProjects are the projects a design's path may belong to.
	RegisteredProjects() ([]projects.Project, error)
	// AskUser asks for a decision on behalf of clients that are not Agent panel turns.
	AskUser(agent.Permission) (agent.Decision, error)
}

// ErrNoBrowser is OpenBrowser's error for a design without an editor window.
var ErrNoBrowser = errors.New("the design has no editor window with a browser")

type needsEditorError string

func (e needsEditorError) Error() string { return string(e) + " needs the Maquette editor" }
