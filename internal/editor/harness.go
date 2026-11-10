package editor

// Seeded views for the mygo-mcp development harness (cmd/harness). They run
// without a window, a mygo document or the app lifecycle, so anything that
// needs a native window, system dialog or webview is inert here.

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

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
	if err := seedMissingFontDesign(seed); err != nil {
		cleanup()
		return nil, nil, err
	}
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
// conversation whose last reply shows labelled tool calls, one of them failed.
func HarnessAgent(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessAgentPanel(fixtures)
	if err != nil {
		return nil, nil, err
	}
	conversation := a.panel().conversation()
	conversation.messages = append(conversation.messages,
		agentMessage{Role: "You", Text: "Add a settings screen next to this one"},
		agentMessage{Role: "Agent", Text: "Created settings.pen with the profile and notification sections. The save to disk failed, so it is still unsaved; run Save to keep it.", Steps: harnessAgentSteps(false)},
	)
	return a.view, cleanup, nil
}

// HarnessAgentWorking builds the Agent panel in the middle of a turn, with the
// activity streamed so far.
func HarnessAgentWorking(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessAgentPanel(fixtures)
	if err != nil {
		return nil, nil, err
	}
	a.panel().running, a.panel().started = true, time.Now().Add(-14*time.Second)
	a.panel().conversation().messages = append(a.panel().conversation().messages, agentMessage{Role: "You", Text: "Add a settings screen next to this one"})
	a.panel().live = harnessAgentSteps(true)
	return a.view, cleanup, nil
}

// HarnessAgentPermission builds the Agent panel mid-turn with the agent
// waiting to run a shell command. The answer is logged.
func HarnessAgentPermission(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	return harnessPermission(fixtures, agent.Permission{
		Title: "Run rm -rf build", Kind: "execute", Detail: "rm -rf build", CanAlways: true,
	})
}

// HarnessAgentDelete builds the Agent panel mid-turn with the agent waiting to
// delete a design.
func HarnessAgentDelete(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	return harnessPermission(fixtures, agent.Permission{Title: "Delete design", Kind: "delete", Detail: "Settings.pen"})
}

func harnessPermission(fixtures string, request agent.Permission) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessAgentPanel(fixtures)
	if err != nil {
		return nil, nil, err
	}
	a.panel().running, a.panel().started = true, time.Now().Add(-6*time.Second)
	a.panel().conversation().messages = append(a.panel().conversation().messages, agentMessage{Role: "You", Text: "Clean up the build output and remove the old settings design"})
	a.panel().live = harnessAgentSteps(true)[:2]
	perm := &agentPermission{request: request, reply: make(chan agent.Decision, 1)}
	a.panel().pending = []*agentPermission{perm}
	go func() {
		log.Printf("harness: %q answered %d (0 deny, 1 allow once, 2 always)", request.Title, <-perm.reply)
	}()
	return a.view, cleanup, nil
}

func harnessAgentSteps(working bool) []agentStep {
	steps := []agentStep{
		{text: "I'll check the project and its design system first."},
		{call: &agent.Call{ID: "1", Name: "get_app_state", Status: agent.ToolDone}},
		{call: &agent.Call{ID: "2", Name: "create_design", Description: "Create the settings design with the Romlin system", Status: agent.ToolDone}},
		{call: &agent.Call{ID: "3", Name: "execute", Description: "Lay out the profile and notification sections", Status: agent.ToolDone}},
	}
	if working {
		return append(steps, agentStep{call: &agent.Call{ID: "4", Name: "execute", Description: "Bind the card fills to palette tokens", Status: agent.ToolRunning}})
	}
	return append(steps, agentStep{call: &agent.Call{ID: "4", Name: "save", Status: agent.ToolFailed,
		Error: "save settings.pen: open /project/.pen/settings.pen: permission denied\nThe design has unsaved changes. Fix the file's permissions and save again.\nNo changes were written to disk.\nPath: /project/.pen/settings.pen\nMode: -r--r--r--"}})
}

func newHarnessAgentPanel(fixtures string) (*editorApp, func(), error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	a.sidebarTab = "Agent"
	a.panel().providers = []agent.Provider{{Name: "Codex · CLI"}, {Name: "Claude Code · ACP"}}
	a.panel().provider = "Codex · CLI"
	a.panel().optionsFor = a.panel().provider
	efforts := agent.Efforts{Choices: []agent.Choice{{ID: "low", Name: "Low"}, {ID: "medium", Name: "Medium"}, {ID: "high", Name: "High"}, {ID: "xhigh", Name: "Extra high"}}, Default: "low"}
	a.panel().options = agent.Options{
		Models:       []agent.Choice{{ID: "gpt-6.1-sol", Name: "GPT-6.1-Sol"}, {ID: "gpt-6-astra", Name: "GPT-6-Astra"}},
		DefaultModel: "gpt-6.1-sol",
		Efforts:      efforts,
	}
	a.panel().conversations = []*agentConversation{{id: "harness", created: time.Now(), updated: time.Now(), messages: []agentMessage{
		{Role: "You", Text: "Add a short welcome line under the title using the body text style."},
		{Role: "Agent", Text: "Added a welcome line below the title, bound to type.body.\nApplied as one undo step."},
	}}}
	a.panel().selected = "harness"
	a.panel().scope = a.agentHistoryDir()
	return a, cleanup, nil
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

// HarnessMissingFont builds the editor with a text layer in a font that is not
// installed selected, so the inspector shows the warning.
func HarnessMissingFont(fixtures string) (view func(*ui.Context), cleanup func(), err error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	addMissingFontText(a.sess.doc)
	a.sess.refresh()
	a.sess.selectNodes([]string{missingFontNodeID})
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
		doc:        &harnessDocument{state: mygo.DocumentState{Name: harnessDesign, Path: seed.design}},
		sess:       newSession(doc),
		sidebarTab: "Layers",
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

const missingFontNodeID = "missing-font-title"

// addMissingFontText adds a heading in a family no machine has.
func addMissingFontText(doc *pen.Document) {
	doc.AddChild(doc.Find("screen"), &pen.Node{ID: missingFontNodeID, Type: "text", Props: map[string]any{
		"name": "Poster title", "content": "Summer sale", "x": 24., "y": 300.,
		"fontFamily": "Nonexistent Sans", "fontSize": 28., "fontWeight": 700.,
	}})
}

// seedMissingFontDesign writes a second design whose text uses a family that
// is not installed, and rediscovers the project's designs.
func seedMissingFontDesign(seed *harnessProject) error {
	doc := pen.NewDocument()
	poster := &pen.Node{ID: "poster", Type: "frame", Props: map[string]any{
		"name": "Poster", "x": 0., "y": 0., "width": 360., "height": 240.,
	}}
	doc.AddChild(nil, poster)
	doc.AddChild(poster, &pen.Node{ID: missingFontNodeID, Type: "text", Props: map[string]any{
		"content": "Summer sale", "x": 24., "y": 24., "fontFamily": "Nonexistent Sans", "fontSize": 28.,
	}})
	data, err := doc.Bytes()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(seed.project.Path, ".pen", "poster.pen"), data, 0o644); err != nil {
		return err
	}
	seed.designs, err = projects.DiscoverDesigns(seed.project)
	return err
}
