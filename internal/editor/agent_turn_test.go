package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/auron-labs/mygo/ui"

	"github.com/auron-labs/mygo"
)

func newTestHost(sessions map[string]*session.Session) *toolhost.Host {
	h := toolhost.NewHeadlessHost(nil, toolhost.RefuseToAsk)
	for path, s := range sessions {
		h.RegisterSession("", path, s)
	}
	return h
}

// A window whose project had a turn running elsewhere is redrawn when that
// turn ends, so Send enables without a keystroke.
func TestSendEnablesWhenAnotherWindowsTurnEnds(t *testing.T) {
	h := newTestHost(nil)
	saved := appTools
	appTools = h
	t.Cleanup(func() { appTools = saved })

	project := projects.Project{Name: "P", Path: t.TempDir()}
	design := func(name string) *editorApp {
		path := filepath.Join(project.Path, ".blueline", name+".ble")
		a := &editorApp{
			doc: &harnessDocument{state: mygo.DocumentState{Name: name, Path: path}},
			cv:  newCanvas(ble.NewDocument()),
			nav: editorNavigation{current: &project, path: path},
		}
		a.agent.setProviders([]agent.Provider{{Name: "First · ACP"}}, nil)
		h.RegisterSession("", path, a.cv.Session)
		return a
	}
	working, waiting := design("working"), design("waiting")
	redraws := 0
	waiting.cv.Redraw = func() { redraws++ }
	waiting.agent.prompt = "Make it blue"

	if waiting.sendBlocked() {
		t.Fatal("Send blocked with a prompt, an agent and no turn running")
	}
	if working.sendBlocked() == false {
		t.Fatal("Send enabled for an empty prompt")
	}

	token, _, err := h.StartTurn(context.Background(), toolhost.TurnStart{Project: &project, Design: working.nav.path, Request: "tidy"})
	if err != nil {
		t.Fatal(err)
	}
	working.agent.running, working.agent.turn = true, token
	if !waiting.sendBlocked() {
		t.Fatal("Send enabled while the project has a turn running")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	working.finishAgent(ctx, working.agent.conversation(), token, "Done", nil)
	if redraws == 0 {
		t.Fatal("the waiting window was not redrawn when the turn ended")
	}
	if waiting.sendBlocked() {
		t.Fatal("Send still blocked after the turn ended")
	}
}

func TestAgentPromptListsCanvasSelectionOnlyWhenPresent(t *testing.T) {
	if got := selectionPrompt(nil); got != "" {
		t.Errorf("an empty selection is described as %q", got)
	}
	layers := []selectedLayer{{path: "card-1/button/label", name: "Label", kind: "text"}}
	with := selectionPrompt(layers)
	if !strings.Contains(with, `"card-1/button/label"`) || !strings.Contains(with, `"Label"`) || !strings.Contains(with, "text") {
		t.Errorf("prompt lacks the selected layer:\n%s", with)
	}
	if got := summarizeLayers(append(layers, layers...)); got != "Label (text), Label (text)" {
		t.Errorf("summary=%q", got)
	}
	if got := summarizeLayers(append(layers, layers[0], layers[0])); !strings.HasSuffix(got, "+1 more") {
		t.Errorf("summary=%q", got)
	}
}

// A finished turn lists the designs it changed under its reply, and the list
// belongs to that turn alone.
func TestFinishedTurnListsChangedDesigns(t *testing.T) {
	project := projects.Project{Name: "P", Path: t.TempDir()}
	path := func(name string) string { return filepath.Join(project.Path, ".blueline", name+".ble") }
	sessions := map[string]*session.Session{}
	h := newTestHost(nil)
	saved := appTools
	appTools = h
	t.Cleanup(func() { appTools = saved })

	fakeNotifications(t, false)
	w := &editorWindow{}
	w.shown = func() documentHandle { return nil }
	space := w.openSpace(project.Path, "P")
	space.agent.setProviders([]agent.Provider{{Name: "First · ACP"}}, nil)
	selected := ""
	apps := make([]*editorApp, 0, 3)
	for _, name := range []string{"home", "profile", "untouched"} {
		p := path(name)
		s := session.New(ble.NewDocument())
		sessions[name] = s
		h.RegisterSession("", p, s)
		doc := &harnessDocument{state: mygo.DocumentState{Name: name + ".ble", Path: p}, onSelect: func() { selected = p }}
		app := &editorApp{space: space, doc: doc, cv: newCanvas(ble.NewDocument()), nav: editorNavigation{current: &project, path: p}}
		space.tabs = append(space.tabs, app)
		apps = append(apps, app)
	}
	a := apps[0]
	a.syncAgentScope()
	conversation := space.agent.conversation()

	turn := func(designs ...string) {
		t.Helper()
		token, _, err := h.StartTurn(context.Background(), toolhost.TurnStart{Project: &project, Design: path("home"), Request: "tidy"})
		if err != nil {
			t.Fatal(err)
		}
		space.agent.running, space.agent.turn = true, token
		for _, name := range designs {
			input := `{"filePath":` + strconv.Quote(path(name)) + `,"input":"doc.create('rectangle',{width:10,height:10})"}`
			if _, err := h.Serve(token, "", "execute", json.RawMessage(input)); err != nil {
				t.Fatal(err)
			}
		}
		a.finishAgent(context.Background(), conversation, token, "Done", nil)
	}
	render := func() *ui.Tester {
		return ui.NewTester(func(c *ui.Context) { applyAppearance(c); a.agentView(c) }, 320, 900)
	}

	var view *ui.Tester
	turn("home", "profile")
	view = render()
	if !view.HasText("Changed") || !view.HasText("home.ble") || !view.HasText("profile.ble") || view.HasText("untouched.ble") {
		t.Fatalf("changed list: %v", view.Texts())
	}
	if err := view.Click("Open profile.ble"); err != nil {
		t.Fatal(err)
	}
	if selected != path("profile") {
		t.Fatalf("clicking an entry selected %q", selected)
	}

	turn("untouched")
	view = render()
	if view.HasText("home.ble") || view.HasText("profile.ble") || !view.HasText("untouched.ble") {
		t.Fatalf("the next turn kept the earlier list: %v", view.Texts())
	}

	turn()
	view = render()
	if view.HasText("Changed") {
		t.Fatalf("a turn that changed nothing lists designs: %v", view.Texts())
	}
}
