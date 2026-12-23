package editor

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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
	working.agent.running, working.agent.turnID = true, token
	if !waiting.sendBlocked() {
		t.Fatal("Send enabled while the project has a turn running")
	}

	ctx := t.Context()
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
// belongs to that turn alone. Opening one outlines the screens it touched until
// they are cleared.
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
		app := &editorApp{space: space, doc: doc, cv: canvasOn(s), nav: editorNavigation{current: &project, path: p}}
		space.editors = append(space.editors, app)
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
		space.agent.running, space.agent.turnID = true, token
		for _, name := range designs {
			input := `{"filePath":` + strconv.Quote(path(name)) + `,"input":"doc.create('frame',{width:100,height:200})"}`
			if _, err := h.Serve(token, "", "execute", json.RawMessage(input)); err != nil {
				t.Fatal(err)
			}
		}
		a.finishAgent(context.Background(), conversation, token, "Done", nil)
	}
	render := func() *ui.Tester {
		return newTester(func() { a.agentView() }, 320, 900)
	}

	var view *ui.Tester
	turn("home", "profile")
	view = render()
	if !view.HasText("Changed") || !view.HasText("home") || !view.HasText("profile") || !view.HasText("1 screen") || view.HasText("untouched") {
		t.Fatalf("changed list: %v", view.Texts())
	}
	if err := view.Click("Open profile.ble"); err != nil {
		t.Fatal(err)
	}
	if selected != path("profile") {
		t.Fatalf("clicking an entry selected %q", selected)
	}
	profile := apps[1].cv
	if len(profile.outlinedScreens()) != 1 || len(apps[0].cv.outlinedScreens()) != 0 {
		t.Fatalf("outlined %d and %d screens", len(profile.outlinedScreens()), len(apps[0].cv.outlinedScreens()))
	}
	canvas := newTester(func() { apps[1].canvas() }, 900, 700)
	if !canvas.HasText("Outlined 1 screen the agent changed") {
		t.Fatalf("canvas: %v", canvas.Texts())
	}
	if err := canvas.Click("Clear"); err != nil {
		t.Fatal(err)
	}
	if len(profile.outlinedScreens()) != 0 || canvas.HasText("Outlined 1 screen the agent changed") {
		t.Fatal("Clear left the outlines")
	}

	reopen := func() {
		t.Helper()
		if err := view.Click("Open profile.ble"); err != nil {
			t.Fatal(err)
		}
	}
	reopen()
	profile.key(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEscape})
	if len(profile.outlinedScreens()) != 0 {
		t.Fatal("Esc left the outlines")
	}
	reopen()
	profile.AfterEdit = canvasAfterEdit(profile, func() {})
	profile.nudge(1, 0) // with nothing selected, no edit
	if len(profile.outlinedScreens()) != 1 {
		t.Fatal("opening the design or a no-op cleared the outlines")
	}
	profile.Sel = []string{profile.outlinedScreens()[0].Path()}
	profile.nudge(1, 0)
	if len(profile.outlinedScreens()) != 0 {
		t.Fatal("an edit left the outlines")
	}

	turn("untouched")
	view = render()
	if view.HasText("home") || view.HasText("profile") || !view.HasText("untouched") {
		t.Fatalf("the next turn kept the earlier list: %v", view.Texts())
	}

	turn()
	view = render()
	if view.HasText("Changed") {
		t.Fatalf("a turn that changed nothing lists designs: %v", view.Texts())
	}
}

func TestApplyKeepsOnePlanStepAndAppendsNotices(t *testing.T) {
	var p agentPanel
	now := time.Now()
	plan := func(statuses ...agent.PlanStatus) []agent.PlanEntry {
		entries := make([]agent.PlanEntry, len(statuses))
		for i, status := range statuses {
			entries[i] = agent.PlanEntry{Content: strconv.Itoa(i), Status: status}
		}
		return entries
	}
	p.turn.Apply(agent.Event{Text: "Starting", NewMessage: true}, now)
	p.turn.Apply(agent.Event{Plan: plan("pending", "pending")}, now)
	p.turn.Apply(agent.Event{Text: "Working", NewMessage: true}, now)
	p.turn.Apply(agent.Event{Plan: plan("completed", "in_progress")}, now)
	p.turn.Apply(agent.Event{Notice: &agent.Notice{Kind: agent.NoticeRetry, Text: "Retrying"}}, now)
	if len(p.turn.Steps) != 4 || p.turn.Steps[1].Plan == nil || p.turn.Steps[1].Plan[0].Status != "completed" || p.turn.Steps[2].Text != "Working" || p.turn.Steps[3].Notice.Text != "Retrying" {
		t.Fatalf("steps=%+v", p.turn.Steps)
	}
	p.turn.Apply(agent.Event{Plan: []agent.PlanEntry{}}, now)
	if len(p.turn.Steps) != 3 || slices.ContainsFunc(p.turn.Steps, func(s agentchat.Step) bool { return s.Plan != nil }) {
		t.Fatalf("an empty plan left its step: %+v", p.turn.Steps)
	}
}

func TestUsageMergesIntoTheTurnAndCarriesToTheReply(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	h := newTestHost(nil)
	saved := appTools
	appTools = h
	defer func() { appTools = saved }()
	token, _, _ := h.StartTurn(context.Background(), toolhost.TurnStart{Design: "/tmp/x.ble", Request: "tidy"})
	p := &a.agent
	p.running, p.turnID, p.turn.Started = true, token, time.Now()
	conversation := p.conversation()
	conversation.Messages = []agentchat.Message{{Role: agentchat.RoleAgent, Usage: agent.Usage{InputTokens: 10, OutputTokens: 5, Cost: 0.5, Currency: "USD", ContextUsed: 100, ContextSize: 1000}}}

	p.turn.Apply(agent.Event{Usage: &agent.Usage{InputTokens: 20, ContextUsed: 300, ContextSize: 1000}}, time.Now())
	p.turn.Apply(agent.Event{Usage: &agent.Usage{InputTokens: 30, OutputTokens: 7}}, time.Now())
	if len(p.turn.Steps) != 0 || p.turn.Usage.InputTokens != 30 || p.turn.Usage.OutputTokens != 7 || p.turn.Usage.ContextUsed != 300 {
		t.Fatalf("live=%+v usage=%+v", p.turn.Steps, p.turn.Usage)
	}
	total := conversation.TotalUsage(p.turn.Usage)
	if total.InputTokens != 40 || total.OutputTokens != 12 || total.Cost != 0.5 || total.Currency != "USD" || total.ContextUsed != 300 || total.ContextSize != 1000 {
		t.Fatalf("total=%+v", total)
	}

	a.finishAgent(context.Background(), conversation, token, "Done", nil)
	reply := conversation.Messages[len(conversation.Messages)-1]
	if reply.Usage.InputTokens != 30 || p.turn.Usage != (agent.Usage{}) {
		t.Fatalf("reply usage=%+v panel usage=%+v", reply.Usage, p.turn.Usage)
	}
	if total := conversation.TotalUsage(p.turn.Usage); total.InputTokens != 40 || total.ContextUsed != 300 {
		t.Fatalf("total after the turn=%+v", total)
	}
}

func TestFinishRecordsHowATurnEnded(t *testing.T) {
	for _, tc := range []struct {
		name    string
		err     error
		ended   agentchat.End
		endErr  string
		notices int
	}{
		{"finished", nil, "", "", 1},
		{"failed", errors.New("boom"), agentchat.Failed, "boom", 1},
		{"stopped", context.Canceled, agentchat.Stopped, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := fakeNotifications(t, true)
			a := &editorApp{cv: newCanvas(ble.NewDocument())}
			h := newTestHost(nil)
			saved := appTools
			appTools = h
			defer func() { appTools = saved }()
			token, _, _ := h.StartTurn(context.Background(), toolhost.TurnStart{Design: "/tmp/x.ble", Request: "tidy"})
			a.agent.running, a.agent.turnID = true, token
			conversation := a.agent.conversation()
			a.agent.turn.Apply(agent.Event{Text: "Halfway there", NewMessage: true}, time.Now())
			a.agent.turn.Apply(agent.Event{Notice: &agent.Notice{Kind: agent.NoticeWarning, Text: "Slow"}}, time.Now())
			a.finishAgent(context.Background(), conversation, token, "", tc.err)
			reply := conversation.Messages[0]
			if reply.Ended != tc.ended || reply.Error != tc.endErr || reply.Text != "Halfway there" || len(reply.Steps) != 1 || reply.Steps[0].Notice == nil {
				t.Fatalf("reply=%+v", reply)
			}
			if len(*sent) != tc.notices || tc.endErr != "" && (*sent)[0].body != "The agent stopped: boom" {
				t.Fatalf("notifications=%+v", *sent)
			}
		})
	}
}
