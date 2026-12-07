package editor

// Seeded project rail for the mygo-mcp development harness: four projects in
// one window, each with its own tabs.

import (
	"os"
	"path/filepath"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/ui"
)

// HarnessRail builds an editor window of four projects: blueline is active,
// romlin-web has an agent turn running and docs-site has unsaved changes.
func HarnessRail(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	seeded := []struct {
		name    string
		designs []string
		running bool
		edited  bool
	}{
		{name: "blueline", designs: []string{"Blueline.lib.ble", "Home.ble", "Inspector and menus.ble"}},
		{name: "romlin-web", designs: []string{"Pricing.ble", "Landing.ble"}, running: true},
		{name: "docs-site", designs: []string{"Docs home.ble"}, edited: true},
		{name: "marketing-kit", designs: []string{"Campaign.ble"}},
	}
	home, _ := os.UserHomeDir()
	var cleanups []func()
	cleanup = func() {
		for _, fn := range cleanups {
			fn()
		}
	}
	w := &editorWindow{}
	var shown documentHandle
	w.shown = func() documentHandle { return shown }
	for _, project := range seeded {
		s := w.openSpace(filepath.Join(home, "Code", project.name), project.name)
		s.agent.running = project.running
		harnessAgentOptions(&s.agent)
		for _, design := range project.designs {
			a, done, err := newHarnessEditor(fixtures)
			if err != nil {
				cleanup()
				return nil, nil, err
			}
			cleanups = append(cleanups, done)
			path := filepath.Join(filepath.Dir(a.nav.path), design)
			doc := &harnessDocument{state: mygo.DocumentState{Name: design, Path: path, Edited: project.edited}}
			doc.onSelect = func() { s.last, shown = doc, doc }
			a.doc, a.space, a.sidebarTab = doc, s, "Agent"
			a.nav.path, a.nav.documentPath = path, path
			s.tabs = append(s.tabs, a)
		}
		s.last = s.tabs[len(s.tabs)-1].doc
	}
	shown = w.spaces[0].last
	return w.view, cleanup, nil
}
