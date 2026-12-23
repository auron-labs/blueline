//go:build harness

package editor

// Seeded project sidebar for the mygo-mcp development harness: three projects
// on disk in one window.

import (
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/auron-labs/mygo"
)

// harnessSidebar builds an editor window of three projects: openfactory is
// shown on mobile/Runs with unsaved changes in mobile/Chats, and bustle has an
// agent turn running.
func harnessSidebar(fixtures string) (view func(), cleanup func(), err error) {
	w, _, cleanup, err := newHarnessSidebar(fixtures)
	if err != nil {
		return nil, nil, err
	}
	return w.view, cleanup, nil
}

// harnessCommandPalette builds the sidebar window with the command palette open
// over it, its projects on Home along with one that is not in the sidebar. It
// writes the list of projects, so the config folder must be a throwaway one.
func harnessCommandPalette(fixtures string) (view func(), cleanup func(), err error) {
	w, root, cleanup, err := newHarnessSidebar(fixtures)
	if err != nil {
		return nil, nil, err
	}
	fail := func(err error) (func(), func(), error) {
		cleanup()
		return nil, nil, err
	}
	unopened := filepath.Join(root, "blueprint-docs")
	if err := os.MkdirAll(filepath.Join(unopened, ".blueline", "guides"), 0o750); err != nil {
		return fail(fmt.Errorf("create harness project: %w", err))
	}
	if err := os.WriteFile(filepath.Join(unopened, ".blueline", "guides", "Onboarding.ble"), []byte(`{"version":"1","children":[]}`), 0o600); err != nil {
		return fail(fmt.Errorf("create harness project: %w", err))
	}
	var registered []projects.Project
	for _, s := range w.spaces {
		registered = append(registered, projects.Project{Name: s.name, Path: s.key, Opened: time.Now()})
	}
	registered = append(registered, projects.Project{Name: "blueprint-docs", Path: unopened, Opened: time.Now().Add(-21 * 24 * time.Hour)})
	if err := projects.Save(registered); err != nil {
		return fail(err)
	}
	w.openPalette()
	return w.view, cleanup, nil
}

// newHarnessSidebar builds the window of harnessSidebar, its projects in root.
func newHarnessSidebar(fixtures string) (w *editorWindow, root string, cleanup func(), err error) {
	root, err = os.MkdirTemp("", "blueline-harness-sidebar-")
	if err != nil {
		return nil, "", nil, fmt.Errorf("create harness sidebar dir: %w", err)
	}
	cleanups := []func(){func() { _ = os.RemoveAll(root) }}
	cleanup = func() {
		for _, fn := range cleanups {
			fn()
		}
	}
	fail := func(err error) (*editorWindow, string, func(), error) {
		cleanup()
		return nil, "", nil, err
	}
	root = docpath.Canonical(root)
	rows := map[string]bool{}
	sh := harnessShell()
	sh.prefs.NavigatorRows = rows
	w = &editorWindow{sh: sh, dash: &dashboard{sh: sh}}
	var shown documentHandle
	w.shown = func() documentHandle { return shown }
	for _, project := range []struct {
		name, branch string
		system       string
		running      bool
		files, open  []string
	}{
		{
			name: "openfactory", branch: "main", system: "OpenFactory",
			files: []string{
				"Scratch.ble",
				"mobile/Home.ble", "mobile/Runs.ble", "mobile/Run detail.ble", "mobile/Chats.ble", "mobile/Cron.ble", "mobile/Issues.ble",
				"web/Board.ble", "web/Inbox.ble", "web/Runs.ble", "web/Settings.ble",
				"emails/Digest.ble", "emails/Invite.ble",
			},
			open: []string{"mobile/Chats.ble", "mobile/Runs.ble"},
		},
		{name: "blueline", branch: "feat/sidebar", files: []string{"Home.ble"}},
		{name: "bustle", branch: "main", running: true, files: []string{"Feed.ble"}},
	} {
		dir := filepath.Join(root, project.name)
		files := map[string]string{filepath.Join(".git", "HEAD"): "ref: refs/heads/" + project.branch + "\n"}
		for _, file := range project.files {
			files[filepath.Join(".blueline", file)] = `{"version":"1","children":[]}`
		}
		for file, content := range files {
			path := filepath.Join(dir, filepath.FromSlash(file))
			if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
				return fail(fmt.Errorf("create harness project: %w", err))
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				return fail(fmt.Errorf("create harness project: %w", err))
			}
		}
		if project.system != "" {
			if _, err := projects.CreateProjectDesignSystem(projects.Project{Name: project.name, Path: dir}, project.system, nil); err != nil {
				return fail(err)
			}
		}
		s := w.openSpace(dir, project.name)
		s.scan = scanProject(dir)
		s.agent.running = project.running
		harnessAgentOptions(&s.agent)
		rows[s.key] = len(project.open) > 0
		for _, file := range project.open {
			a, done, err := newHarnessEditor(fixtures)
			if err != nil {
				return fail(err)
			}
			cleanups = append(cleanups, done)
			path := filepath.Join(dir, ".blueline", filepath.FromSlash(file))
			doc := &stubDocument{state: mygo.DocumentState{Name: filepath.Base(path), Path: path, Edited: file == "mobile/Chats.ble"}}
			doc.onSelect = func() { s.last, shown = doc, doc }
			a.doc, a.space, a.sidebarTab = doc, s, "Agent"
			a.nav.path, a.nav.documentPath = path, path
			s.editors = append(s.editors, a)
			s.last = doc
			for _, key := range s.revealKeys(a) {
				rows[key] = true
			}
		}
	}
	shown = w.spaces[0].last
	return w, root, cleanup, nil
}
