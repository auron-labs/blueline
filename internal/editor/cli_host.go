package editor

// cli_host.go: the tool host behind the headless commands. It serves designs
// straight from their files, with no window, so the tools an agent uses in the
// editor work without the app. Tools that need the app, such as the browser,
// say so.

import (
	"fmt"
	"os"
	"path/filepath"

	"penpoc/internal/agent"
	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

// newHeadlessHost returns a tool host for designs in project, which is nil for
// a design outside a project. Saving writes the file directly. Nobody can be
// asked for a decision, so deletions are denied (see denyPermission).
func newHeadlessHost(project *projects.Project) *toolHost {
	h := &toolHost{sessions: map[string]*session{}}
	pen.TextMeasure = pen.EstimateMeasurer{}
	h.projects = func() []projects.Project {
		if project == nil {
			return nil
		}
		return []projects.Project{*project}
	}
	h.activeProject = func() *projects.Project { return project }
	h.openDesign = h.openHeadless
	h.closeDesign = func(path string) {
		if key := h.sessionKey(path); key != "" {
			delete(h.sessions, key)
		}
	}
	return h
}

// denyPermission is the answer to a request nobody is there to approve.
func denyPermission(report func(agent.Permission)) func(agent.Permission) (agent.Decision, error) {
	return func(p agent.Permission) (agent.Decision, error) {
		report(p)
		return agent.Deny, nil
	}
}

// openHeadless loads the design at path as a session, or returns the path of
// the one already open.
func (h *toolHost) openHeadless(path string) (string, error) {
	if key := h.sessionKey(path); key != "" {
		return key, nil
	}
	d, err := loadDocFile(path)
	if err != nil {
		return "", err
	}
	s := newSession(d)
	s.refresh()
	s.save = func() error {
		if err := writeDesignFile(path, d); err != nil {
			return err
		}
		s.ws.Dirty = false
		h.refreshSystemConsumers(path, s)
		return nil
	}
	h.registerSession("", path, s)
	return path, nil
}

// writeDesignFile and writeFileAtomic replace the file through a temporary
// file, so an interrupted write leaves the previous content intact.
func writeDesignFile(path string, d *pen.Document) error {
	data, err := d.Bytes()
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

func writeFileAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".penpoc-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// saveChanged writes every design with unsaved changes.
func (h *toolHost) saveChanged() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for path, s := range h.sessions {
		if !s.ws.Dirty {
			continue
		}
		if err := s.save(); err != nil {
			return fmt.Errorf("save %s: %w", path, err)
		}
	}
	return nil
}

// projectOfDesign finds the project a design belongs to and the folder an
// agent works in: a design directly in a folder's .pen directory belongs to
// that folder's project. Any other design stands alone, and its own folder is
// the working directory. path must be canonical.
func projectOfDesign(path string) (project *projects.Project, workDir string) {
	dir := filepath.Dir(path)
	if filepath.Base(dir) != ".pen" {
		return nil, dir
	}
	root := filepath.Dir(dir)
	return &projects.Project{Name: filepath.Base(root), Path: root}, root
}
