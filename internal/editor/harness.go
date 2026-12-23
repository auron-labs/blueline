package editor

// Seeded views for the mygo-mcp development harness (cmd/harness). They run
// without a window, a mygo document or the app lifecycle, so anything that
// needs a native window, system dialog or webview is inert here.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/libraries/seed"
	"blueline/internal/projects"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/auron-labs/mygo"
)

// harnessFiles are copied from the fixtures directory into the seeded
// project's .blueline folder; the design imports the design system beside it.
var harnessFiles = []string{"romlin.lib.ble", "romlin.ble"}

const harnessDesign = "romlin.ble"

// harnessShell is an app for a fixture. Fixtures are drawn dark.
func harnessShell() *shell {
	sh := newShell()
	sh.prefs.Appearance = "dark"
	return sh
}

type harnessDocument struct {
	state    mygo.DocumentState
	onSelect func()
}

func (d *harnessDocument) Path() string              { return d.state.Path }
func (d *harnessDocument) State() mygo.DocumentState { return d.state }
func (d *harnessDocument) Close()                    {}
func (d *harnessDocument) Select() {
	if d.onSelect != nil {
		d.onSelect()
	}
}
func (d *harnessDocument) Rename(string) error                           { return nil }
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
	root, err := os.MkdirTemp("", "blueline-harness-")
	if err != nil {
		return nil, nil, fmt.Errorf("create harness project dir: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(root) }
	fail := func(err error) (*harnessProject, func(), error) {
		cleanup()
		return nil, nil, err
	}
	dir := filepath.Join(root, ".blueline")
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: harness dir is shared with spawned agents
		return fail(err)
	}
	for _, name := range harnessFiles {
		data, err := os.ReadFile(filepath.Join(fixtures, name)) //nolint:gosec // G304: reads harness fixture files
		if err != nil {
			return fail(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil { //nolint:gosec // G306: harness files are read by the spawned agent
			return fail(err)
		}
	}
	// Resolve symlinks so the project root matches docpath.Canonical.
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	project := projects.Project{Name: "Romlin", Path: root, LastDesign: harnessDesign}
	designs, err := projects.DiscoverDesigns(project)
	if err != nil {
		return fail(err)
	}
	return &harnessProject{project: project, designs: designs, design: filepath.Join(root, ".blueline", harnessDesign)}, cleanup, nil
}

// HarnessHome builds Home with 23 projects on disk, three of them open in the
// sidebar (bustle's agent running, openfactory with unsaved changes), one not
// set up and one whose folder is gone, and the libraries, one of them broken.
func HarnessHome(string) (view func(), cleanup func(), err error) {
	sh := harnessShell()
	root, err := os.MkdirTemp("", "home-harness-")
	if err != nil {
		return nil, nil, fmt.Errorf("create harness home dir: %w", err)
	}
	cleanup = func() { _ = os.RemoveAll(root) }
	fail := func(err error) (func(), func(), error) {
		cleanup()
		return nil, nil, err
	}
	root = docpath.Canonical(root)
	d := &dashboard{sh: sh}
	d.libs.store, d.libs.storeReady = libraries.Store{Root: filepath.Join(root, "libraries")}, true
	for _, starter := range seed.Starters {
		if _, _, err := d.libs.store.InstallStarter(starter); err != nil {
			return fail(err)
		}
	}
	if err := os.Mkdir(filepath.Join(d.libs.store.Root, "00000000-0000-4000-8000-000000000000"), 0o750); err != nil {
		return fail(fmt.Errorf("create harness library: %w", err))
	}
	d.libs.refresh(true)
	w := &editorWindow{sh: sh, dash: d, home: true}
	var shown documentHandle
	w.shown = func() documentHandle { return shown }

	const day = 24 * time.Hour
	type seeded struct {
		name, branch  string
		bare, missing bool
		opened        time.Duration
	}
	list := []seeded{
		{name: "bustle", branch: "main"},
		{name: "blueline", branch: "feat/sidebar", opened: time.Second},
		{name: "openfactory", branch: "main", opened: 2 * time.Second},
		{name: "covenent", branch: "main", opened: 3 * time.Hour},
		{name: "dgx-sparkrun", branch: "main", opened: day},
		{name: "romlin-site", branch: "main", bare: true, opened: 2 * day},
		{name: "northline-api", branch: "develop", opened: 6 * day},
		{name: "field-notes", missing: true, opened: 14 * day},
		{name: "tally", branch: "main", opened: 21 * day},
		{name: "harbor-docs", branch: "release/2.4", opened: 28 * day},
	}
	for i := len(list); i < 23; i++ {
		list = append(list, seeded{name: fmt.Sprintf("archive-%02d", i), opened: time.Duration(30+i) * day})
	}
	now := time.Now()
	for _, project := range list {
		path := filepath.Join(root, project.name)
		d.projects = append(d.projects, projects.Project{Name: project.name, Path: path, Opened: now.Add(-project.opened)})
		if project.missing {
			continue
		}
		dirs := []string{path}
		if !project.bare {
			dirs = append(dirs, filepath.Join(path, ".blueline"))
		}
		if project.branch != "" {
			dirs = append(dirs, filepath.Join(path, ".git"))
		}
		for _, dir := range dirs {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return fail(fmt.Errorf("create harness project: %w", err))
			}
		}
		if project.branch != "" {
			if err := os.WriteFile(filepath.Join(path, ".git", "HEAD"), []byte("ref: refs/heads/"+project.branch+"\n"), 0o600); err != nil {
				return fail(fmt.Errorf("create harness project: %w", err))
			}
		}
	}
	for _, open := range []struct {
		name            string
		running, edited bool
	}{{name: "openfactory", edited: true}, {name: "blueline"}, {name: "bustle", running: true}} {
		path := filepath.Join(root, open.name)
		s := w.openSpace(path, open.name)
		s.agent.running = open.running
		doc := &harnessDocument{state: mygo.DocumentState{Name: "Home.ble", Path: filepath.Join(path, ".blueline", "Home.ble"), Edited: open.edited}}
		doc.onSelect = func() { s.last, shown = doc, doc }
		s.editors = append(s.editors, &editorApp{doc: doc, space: s})
		s.last = doc
	}
	shown = w.spaces[0].last
	return w.view, cleanup, nil
}

// HarnessHomeFirstRun builds Home before any project was added.
func HarnessHomeFirstRun(string) (view func(), cleanup func(), err error) {
	sh := harnessShell()
	w := &editorWindow{sh: sh, dash: &dashboard{sh: sh}, shown: func() documentHandle { return nil }}
	return w.view, func() {}, nil
}

// HarnessEditor builds the editor on the Romlin fixture project.
func HarnessEditor(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

// HarnessAgent builds the editor with the Agent panel open on a short
// conversation whose last reply shows labelled tool calls, one of them failed.
func HarnessAgent(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessAgentPanel(fixtures)
	if err != nil {
		return nil, nil, err
	}
	conversation := a.panel().conversation()
	conversation.Messages = append(conversation.Messages,
		agentchat.Message{Role: agentchat.RolePerson, Text: "Add a settings screen next to this one"},
		agentchat.Message{Role: agentchat.RoleAgent, Text: "Created settings.ble with the profile and notification sections. The save to disk failed, so it is still unsaved; run Save to keep it.", Steps: harnessAgentSteps(false), Took: 48 * time.Second, At: time.Now(), Open: true},
	)
	harnessTime(conversation.Messages[len(conversation.Messages)-1].Steps, time.Now().Add(-time.Minute))
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

// HarnessAgentWorking builds the Agent panel in the middle of a turn, with the
// activity streamed so far.
func HarnessAgentWorking(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessAgentPanel(fixtures)
	if err != nil {
		return nil, nil, err
	}
	a.panel().running, a.panel().turn.Started = true, time.Now().Add(-harnessElapsed)
	a.panel().conversation().Messages = append(a.panel().conversation().Messages, agentchat.Message{Role: agentchat.RolePerson, Text: "Add a settings screen next to this one"})
	a.panel().turn.Steps = harnessAgentSteps(true)
	harnessTime(a.panel().turn.Steps, a.panel().turn.Started)
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

// HarnessAgentPermission builds the Agent panel mid-turn with the agent
// waiting to run a shell command. The answer is logged.
func HarnessAgentPermission(fixtures string) (view func(), cleanup func(), err error) {
	return harnessPermission(fixtures, agent.Permission{
		Title: "Run a command", Kind: "execute", Detail: "go test ./internal/editor/...", ForTurn: true,
	})
}

// HarnessAgentDelete builds the Agent panel mid-turn with the agent waiting to
// delete a design.
func HarnessAgentDelete(fixtures string) (view func(), cleanup func(), err error) {
	return harnessPermission(fixtures, agent.Permission{Title: "Delete design", Kind: "delete", Detail: "Settings.ble", ForTurn: true})
}

func harnessPermission(fixtures string, request agent.Permission) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessAgentPanel(fixtures)
	if err != nil {
		return nil, nil, err
	}
	a.panel().running, a.panel().turn.Started = true, time.Now().Add(-harnessElapsed)
	a.panel().conversation().Messages = append(a.panel().conversation().Messages, agentchat.Message{Role: agentchat.RolePerson, Text: "Clean up the build output and remove the old settings design"})
	a.panel().turn.Steps = harnessAgentSteps(true)[:2]
	harnessTime(a.panel().turn.Steps, a.panel().turn.Started)
	perm := agentchat.NewQuestion(request, agentchat.Allowance{}, time.Now())
	a.panel().turn.Pending = []*agentchat.Question{perm}
	go func() {
		slog.Info("harness: permission answered (0 deny, 1 allow once, 2 allow for the turn)", "title", request.Title, "answer", <-perm.Reply())
	}()
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

func harnessAgentSteps(working bool) []agentchat.Step {
	steps := []agentchat.Step{
		{Text: "I'll check the project and its design system first."},
		{Call: &agent.Call{ID: "1", Name: "get_app_state", Kind: agent.KindDesign, Status: agent.ToolDone}},
		{Call: &agent.Call{ID: "2", Name: "create_design", Kind: agent.KindDesign, Description: "Create the settings design with the Romlin system", Status: agent.ToolDone}},
		{Call: &agent.Call{ID: "3", Name: "execute", Kind: agent.KindDesign, Description: "Lay out the profile and notification sections", Status: agent.ToolDone}},
	}
	if working {
		return append(steps, agentchat.Step{Call: &agent.Call{ID: "4", Name: "execute", Kind: agent.KindDesign, Description: "Bind the card fills to palette tokens", Status: agent.ToolRunning}})
	}
	return append(steps, agentchat.Step{Call: &agent.Call{
		ID: "4", Name: "save", Status: agent.ToolFailed,
		Error: "save settings.ble: open /project/.blueline/settings.ble: permission denied\nThe design has unsaved changes. Fix the file's permissions and save again.\nNo changes were written to disk.\nPath: /project/.blueline/settings.ble\nMode: -r--r--r--",
	}})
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
	a.panel().conversations = []*agentConversation{{ID: "harness", Created: time.Now(), Updated: time.Now(), Messages: []agentchat.Message{
		{Role: agentchat.RolePerson, Text: "Add a short welcome line under the title using the body text style."},
		{Role: agentchat.RoleAgent, Text: "Added a welcome line below the title, bound to type.body.\nApplied as one undo step."},
	}}}
	a.panel().selected = "harness"
	a.panel().scope = a.agentHistoryDir()
	return a, cleanup, nil
}

// HarnessChecks builds the editor on a design with a copied colour, a missing
// token, repeated rows and one that spills past its frame, with the inspector
// on its Design tab.
func HarnessChecks(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	seedCheckFindings(a.cv.Doc)
	seedRepeatedRows(a.cv.Doc)
	a.cv.InvalidateLayout()
	a.inspectorTab = "Design"
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

// seedRepeatedRows adds a list of like rows with literal colour, spacing and
// radius, the last with a label too wide for it.
func seedRepeatedRows(doc *ble.Document) {
	list := ble.NewNode("runs", "frame", map[string]any{"name": "Runs", "x": -700., "y": 0., "width": 280., "height": 260., "layout": "vertical", "gap": 8.})
	doc.AddChild(nil, list)
	for i, title := range []string{"nightly-ingest", "billing-sync", "deploy-preview", "docs-crawler"} {
		id := fmt.Sprintf("run-%d", i+1)
		row := ble.NewNode(id, "frame", map[string]any{"name": "Run row", "width": 280., "height": 44., "layout": "horizontal", "gap": 8., "padding": 12., "cornerRadius": 6., "fill": "#242031"})
		row.AppendChild(ble.NewNode(id+"-mark", "rectangle", map[string]any{"name": "Mark", "width": 12., "height": 12., "fill": "#8b7cf6"}))
		row.AppendChild(ble.NewNode(id+"-title", "text", map[string]any{"name": "Name", "content": title, "fill": "#f4f0fa"}))
		status := map[string]any{"name": "Status", "content": "Passed", "fill": "#f4f0fa"}
		if i == 3 {
			status["content"] = "Waiting for someone to approve it"
		}
		row.AppendChild(ble.NewNode(id+"-status", "text", status))
		doc.AddChild(list, row)
	}
}

// HarnessMissingFont builds the editor with a text layer in a font that is not
// installed selected, so the inspector shows the warning.
func HarnessMissingFont(fixtures string) (view func(), cleanup func(), err error) {
	a, cleanup, err := newHarnessEditor(fixtures)
	if err != nil {
		return nil, nil, err
	}
	addMissingFontText(a.cv.Doc)
	a.cv.InvalidateLayout()
	_ = a.cv.SelectByID([]string{missingFontNodeID})
	return inWindow(a.cv.sh.prefs, a.view), cleanup, nil
}

func newHarnessEditor(fixtures string) (*editorApp, func(), error) {
	return newHarnessEditorOn(fixtures, harnessDesign)
}

// newHarnessEditorOn builds the editor on the seeded project's file named name.
func newHarnessEditorOn(fixtures, name string) (*editorApp, func(), error) {
	seed, cleanup, err := seedHarnessProject(fixtures)
	if err != nil {
		return nil, nil, err
	}
	design := filepath.Join(filepath.Dir(seed.design), name)
	f, err := os.Open(design) //nolint:gosec // G304: reads a seeded harness file
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("open harness design: %w", err)
	}
	defer func() { _ = f.Close() }()
	doc, err := ble.Parse(f, filepath.Dir(design))
	if err != nil {
		cleanup()
		return nil, nil, fmt.Errorf("parse %s: %w", design, err)
	}
	a := &editorApp{
		doc:        &harnessDocument{state: mygo.DocumentState{Name: name, Path: design}},
		cv:         harnessShell().newCanvas(doc),
		sidebarTab: "Layers",
		nav: editorNavigation{
			projects: []projects.Project{seed.project}, projectsLoaded: true,
			current: &seed.project, designs: seed.designs,
			path: design, documentPath: design,
		},
	}
	return a, cleanup, nil
}

// seedCheckFindings adds a copied colour and a binding to a missing token, so
// the Design check has something to report.
func seedCheckFindings(doc *ble.Document) {
	screen := doc.Find("screen")
	doc.AddChild(screen, ble.NewNode("copied-ink", "rectangle", map[string]any{
		"name": "Divider", "x": 24., "y": 300., "width": 200., "height": 4., "fill": "#f4f0fa",
	}))
	doc.AddChild(screen, ble.NewNode("lost-token", "rectangle", map[string]any{
		"name": "Badge", "x": 240., "y": 300., "width": 60., "height": 20., "fill": "$romlin:color.gone",
	}))
}

const missingFontNodeID = "missing-font-title"

func addMissingFontText(doc *ble.Document) {
	doc.AddChild(doc.Find("screen"), ble.NewNode(missingFontNodeID, "text", map[string]any{
		"name": "Poster title", "content": "Summer sale", "x": 24., "y": 300.,
		"fontFamily": "Nonexistent Sans", "fontSize": 28., "fontWeight": 700.,
	}))
}
