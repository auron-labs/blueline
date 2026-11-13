package editor

import (
	"context"
	"maquette/internal/agent"
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"maquette/internal/session"
	"maquette/internal/toolhost"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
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
		path := filepath.Join(project.Path, ".maquette", name+".mqt")
		a := &editorApp{
			doc: &harnessDocument{state: mygo.DocumentState{Name: name, Path: path}},
			cv:  newCanvas(mqt.NewDocument()),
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
