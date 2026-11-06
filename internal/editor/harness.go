package editor

// Seeded views for the mygo-mcp development harness (cmd/harness). They run
// without a window, a mygo document or the app lifecycle, so anything that
// needs a native window, system dialog or webview is inert here.

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"penpoc/internal/agent"
	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

// harnessFiles are copied from the fixtures directory into the seeded
// project's .pen folder; the design imports the design system beside it.
var harnessFiles = []string{"romlin.lib.pen", "romlin.pen"}

const harnessDesign = "romlin.pen"

// harnessDocument stands in for a mygo document that has no window.
type harnessDocument struct{ state mygo.DocumentState }

func (d *harnessDocument) Path() string                                  { return d.state.Path }
func (d *harnessDocument) State() mygo.DocumentState                     { return d.state }
func (d *harnessDocument) Close()                                        {}
func (d *harnessDocument) Window() *mygo.Window                          { return nil }
func (d *harnessDocument) OnStateChange(func(mygo.DocumentState)) func() { return func() {} }

type harnessProject struct {
	project projects.Project
	designs []projects.Design
	design  string
}

// seedHarnessProject creates a throwaway project holding the fixture design
// and its design system. The returned cleanup removes it.
func seedHarnessProject(fixtures string) (*harnessProject, func(), error) {
	root, err := os.MkdirTemp("", "penpoc-harness-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { os.RemoveAll(root) }
	fail := func(err error) (*harnessProject, func(), error) {
		cleanup()
		return nil, nil, err
	}
	dir := filepath.Join(root, ".pen")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fail(err)
	}
	for _, name := range harnessFiles {
		data, err := os.ReadFile(filepath.Join(fixtures, name))
		if err != nil {
			return fail(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return fail(err)
		}
	}
	// Resolve symlinks so the project root matches canonicalDocumentPath.
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	project := projects.Project{Name: "Romlin", Path: root, LastDesign: harnessDesign}
	designs, err := projects.DiscoverDesigns(project)
	if err != nil {
		return fail(err)
	}
	return &harnessProject{project: project, designs: designs, design: filepath.Join(root, ".pen", harnessDesign)}, cleanup, nil
}

// HarnessDashboard builds the project dashboard over a seeded project.
func HarnessDashboard(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	seed, cleanup, err := seedHarnessProject(fixtures)
	if err != nil {
		return nil, nil, err
	}
	appPrefs.Appearance = "dark"
	d := &dashboard{grid: true, thumbs: map[string]*docThumb{}, projects: []projects.Project{seed.project}, projectIndex: 0, designs: seed.designs}
	return d.projectsView, cleanup, nil
}

// HarnessEditor builds the editor around the seeded design.
func HarnessEditor(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	return a.view, cleanup, nil
}

// HarnessAgent builds the editor with the Agent panel open on a short
// conversation.
func HarnessAgent(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	a.sidebarTab = "Agent"
	a.agent.providers = []agent.Provider{{Name: "Codex"}, {Name: "Claude Code"}}
	a.agent.provider = "Codex"
	a.agent.conversations = []*agentConversation{{title: "Conversation 1", messages: []agentMessage{
		{Role: "You", Text: "Add a short welcome line under the title using the body text style."},
		{Role: "Agent", Text: "Added a welcome line below the title, bound to type.body.\nApplied as one undo step."},
		{Role: "You", Text: "Make the second card use the accent colour for its button."},
		{Role: "Agent", Text: "The Continue button now uses palette.accent.\nApplied as one undo step."},
	}}}
	a.agent.selected = "Conversation 1"
	a.agent.prompt = "Add a settings screen next to this one"
	return a.view, cleanup, nil
}

// HarnessChecks builds the editor on a design with a copied colour and a
// missing token, so the inspector shows its Design check.
func HarnessChecks(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	seedCheckFindings(a.sess.doc)
	a.sess.refresh()
	return a.view, cleanup, nil
}

func newHarnessEditor(fixtures string) (*editorApp, func(), error) {
	seed, cleanup, err := seedHarnessProject(fixtures)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(seed.design)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	defer f.Close()
	doc, err := pen.Parse(f, filepath.Dir(seed.design))
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("parse %s: %w", seed.design, err)
	}
	appPrefs.Appearance = "dark"
	a := &editorApp{
		doc:  &harnessDocument{state: mygo.DocumentState{Name: harnessDesign, Path: seed.design}},
		sess: newSession(doc),
		nav: editorNavigation{
			projects: []projects.Project{seed.project}, projectsLoaded: true,
			current: &seed.project, designs: seed.designs,
			path: seed.design, documentPath: seed.design,
		},
	}
	a.sess.refresh()
	return a, cleanup, nil
}

// seedCheckFindings adds a copied colour and a binding to a missing token, so
// the Design check has something to report.
func seedCheckFindings(doc *pen.Document) {
	screen := doc.Find("screen")
	doc.AddChild(screen, &pen.Node{ID: "copied-ink", Type: "rectangle", Props: map[string]any{
		"name": "Divider", "x": 24., "y": 300., "width": 200., "height": 4., "fill": "#f4f0fa",
	}})
	doc.AddChild(screen, &pen.Node{ID: "lost-token", Type: "rectangle", Props: map[string]any{
		"name": "Badge", "x": 240., "y": 300., "width": 60., "height": 20., "fill": "$romlin:color.gone",
	}})
}
