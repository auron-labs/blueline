package editor

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/ble"
	"blueline/internal/toolhost"
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func TestAgentActivityStreamsTimesThoughtsAndKeepsFailureDetails(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	start := time.Now().Add(-time.Minute)
	a.agent.running, a.agent.turnID, a.agent.turn.Started, a.agent.turn.Activity = true, "turn", start, start
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	for i, event := range []agent.Event{
		{Text: "Plan the ", NewMessage: true, Thought: true},
		{Text: "card.", Thought: true},
		{Text: "Looking at ", NewMessage: true},
		{Text: "the project."},
		{Call: &agent.Call{ID: "1", Name: "mcp__blueline__get_app_state", Kind: agent.KindDesign, Status: agent.ToolRunning}},
		{Call: &agent.Call{ID: "1", Status: agent.ToolDone}},
		{Call: &agent.Call{ID: "2", Name: "execute", Kind: agent.KindDesign, Description: "Add a sign-in card", Detail: "Settings.ble", Status: agent.ToolRunning}},
		{Call: &agent.Call{ID: "2", Status: agent.ToolFailed, Error: "node frame-1 not found"}},
		{Text: "Retry with ", NewMessage: true, Thought: true},
	} {
		a.agent.turn.Apply(event, at(2*i+2))
	}
	live := a.agent.turn.Steps
	if len(live) != 5 || !live[0].Thought || live[0].Text != "Plan the card." || live[0].Took != 6*time.Second || live[0].Thinking ||
		live[1].Text != "Looking at the project." || live[2].Call.Label() != "Get app state" || live[2].Call.Status != agent.ToolDone ||
		live[3].Call.Status != agent.ToolFailed || !live[4].Thinking || live[4].Started != at(16) {
		t.Fatalf("steps=%+v", live)
	}

	tt := newTester(func() { a.agentView() }, 320, 900)
	// The work under way is one line until it is opened, failed call and all.
	for _, want := range []string{"Thought for 6s", "Looking at the project."} {
		if !tt.HasText(want) {
			t.Fatalf("live view missing %q: %v", want, tt.Texts())
		}
	}
	for _, hidden := range []string{"Plan the card.", "Get app state", "Add a sign-in card", "node frame-1 not found", "Retry with"} {
		if tt.HasText(hidden) {
			t.Fatalf("closed work shows %q: %v", hidden, tt.Texts())
		}
	}
	if err := tt.Click("Thinking"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Get app state", "Add a sign-in card", "Settings.ble", "node frame-1 not found"} {
		if !tt.HasText(want) {
			t.Fatalf("opened work missing %q: %v", want, tt.Texts())
		}
	}
	if err := tt.Click("Add a sign-in card Settings.ble"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("node frame-1 not found") {
		t.Fatal("collapsed error still shown")
	}

	// The finished turn keeps its steps behind how long it worked.
	h := newTestHost(nil)
	a.cv.sh.tools = h
	token, _, _ := h.StartTurn(context.Background(), toolhost.TurnStart{Design: "/tmp/x.ble", Request: "tidy"})
	a.agent.turnID = token
	conversation := a.agent.conversation()
	a.agent.turn.Apply(agent.Event{Text: "That edit failed.", NewMessage: true}, time.Now())
	a.finishAgent(context.Background(), conversation, token, "That edit failed.", nil)
	message := conversation.Messages[len(conversation.Messages)-1]
	if message.Text != "That edit failed." || len(message.Steps) != 5 || message.Steps[4].Thinking || message.Took <= 0 || a.agent.turn.Steps != nil {
		t.Fatalf("message=%+v live=%v", message, a.agent.turn.Steps)
	}
	settle(tt)
	if tt.HasText("Get app state") || tt.HasText("Add a sign-in card") || !tt.HasText("That edit failed.") {
		t.Fatalf("finished transcript: %v", tt.Texts())
	}
	if err := tt.Click("Worked for " + formatTook(message.Took)); err != nil {
		t.Fatal(err)
	}
	// What was opened while the turn ran is still open.
	if !tt.HasText("Looking at the project.") || !tt.HasText("Get app state") {
		t.Fatalf("opened steps missing: %v", tt.Texts())
	}
}

func TestFormatTook(t *testing.T) {
	for d, want := range map[time.Duration]string{
		200 * time.Millisecond: "1s", 6 * time.Second: "6s", 72 * time.Second: "1m 12s", 2 * time.Minute: "2m", 61 * time.Minute: "1h 1m", time.Hour: "1h",
	} {
		if got := formatTook(d); got != want {
			t.Errorf("%v: got %q, want %q", d, got, want)
		}
	}
}

func TestAgentModelAndEffortSelection(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.setProviders(a.cv.sh.prefs, []agent.Provider{{Name: "Codex · CLI"}, {Name: "Other · ACP"}}, nil)
	tt := newTester(func() { a.agentView() }, 320, 900)
	if tt.HasText("Default") {
		t.Fatal("model button shown for a provider that exposes none")
	}
	a.agent.options = agent.Options{
		Models:       []agent.Choice{{ID: "big", Name: "Big"}, {ID: "small", Name: "Small"}},
		DefaultModel: "big",
		Efforts:      agent.Efforts{Choices: []agent.Choice{{ID: "low", Name: "Low"}, {ID: "high", Name: "High"}}, Default: "low"},
		ByModel:      map[string]agent.Efforts{"small": {Choices: []agent.Choice{{ID: "medium", Name: "Medium"}}, Default: "medium"}},
	}
	settle(tt)
	if model, effort := a.agent.selection(a.cv.sh.prefs); model != "big" || effort != "low" {
		t.Fatalf("default selection=%q/%q", model, effort)
	}
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("High"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Small"); err != nil {
		t.Fatal(err)
	}
	// An effort the new model lacks falls back to its default; the choice is kept per provider.
	if model, effort := a.agent.selection(a.cv.sh.prefs); model != "small" || effort != "medium" {
		t.Fatalf("selection=%q/%q", model, effort)
	}
	if got := a.cv.sh.prefs.AgentChoices["Codex · CLI"]; got != (agentChoice{Model: "small", Effort: "high"}) {
		t.Fatalf("saved choice=%+v", got)
	}
	a.agent.provider = "Other · ACP"
	if model, _ := a.agent.selection(a.cv.sh.prefs); model != "big" {
		t.Fatalf("another provider inherited the choice: %q", model)
	}
}

func TestAgentComposerShowsAndRemovesCanvasSelection(t *testing.T) {
	doc := ble.NewDocument()
	doc.AddChild(nil, ble.NewNode("card", "frame", map[string]any{"name": "Card", "width": 10., "height": 10.}))
	a := &editorApp{cv: newCanvas(doc)}
	a.cv.InvalidateLayout()
	tt := newTester(func() { a.agentView() }, 320, 900)
	settle(tt)
	if tt.HasText("Selected:") {
		t.Fatal("selection shown with nothing selected")
	}
	a.cv.Sel = []string{"card"}
	settle(tt)
	if !tt.HasText("Selected: Card (frame)") {
		t.Fatal("selection missing from composer")
	}
	if err := tt.Click("Remove selection from request"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Selected:") || a.agentSelection() != nil {
		t.Fatal("removed selection still offered")
	}
	a.cv.Sel = nil
	settle(tt)
	a.cv.Sel = []string{"card", "card"}
	if a.agentSelection() == nil {
		t.Fatal("a changed selection stayed removed")
	}
}

func TestCallLabelTense(t *testing.T) {
	tests := []struct {
		call          agent.Call
		running, done string
	}{
		{agent.Call{Kind: agent.KindCommand}, "Running", "Ran"},
		{agent.Call{Kind: agent.KindFetch}, "Fetching", "Fetched"},
		{agent.Call{Kind: agent.KindEdit, Writes: true}, "Creating", "Created"},
		{agent.Call{Kind: agent.KindEdit, Name: "Edit"}, "Editing", "Edited"},
		{agent.Call{Kind: agent.KindMCP, Name: "mcp__github__search_issues", Server: "github"}, "github · search_issues", "github · search_issues"},
		{agent.Call{Kind: agent.KindDesign, Description: "Add hero"}, "Add hero", "Add hero"},
	}
	for _, tt := range tests {
		call := tt.call
		call.Status = agent.ToolRunning
		if got := callLabel(&call); got != tt.running {
			t.Errorf("%s running: got %q, want %q", call.Name, got, tt.running)
		}
		call.Status = agent.ToolDone
		if got := callLabel(&call); got != tt.done {
			t.Errorf("%s done: got %q, want %q", call.Name, got, tt.done)
		}
	}
}

func TestLimitLines(t *testing.T) {
	if kept, more := limitLines("a\nb\nc\nd\n", 2); kept != "a\nb" || more != 2 {
		t.Errorf("got %q, %d", kept, more)
	}
	if kept, more := limitLines("a\nb\n", 2); kept != "a\nb" || more != 0 {
		t.Errorf("got %q, %d", kept, more)
	}
}

func TestFinishedTurnsShowHowTheyEnded(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	read := agentchat.Step{Call: &agent.Call{ID: "r", Name: "Read", Kind: agent.KindRead, Detail: "a.go", Status: agent.ToolDone}}
	p.conversations = []*agentConversation{{ID: "c", Messages: []agentchat.Message{
		{Role: agentchat.RolePerson, Text: "go"},
		{Role: agentchat.RoleAgent, Ended: agentchat.Stopped, Took: 48 * time.Second, Steps: []agentchat.Step{read}},
		{Role: agentchat.RoleAgent, Ended: agentchat.Failed, Error: "Servers are overloaded\n529 overloaded_error", Took: 5 * time.Second, Steps: []agentchat.Step{read}},
	}}}
	p.selected = "c"
	tt := newTester(func() { a.agentView() }, 360, 900)
	for _, want := range []string{"You stopped after 48s", "Servers are overloaded", "529 overloaded_error", "The agent stopped", "a.go"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Worked for 5s") {
		t.Fatal("an unfinished turn folded to its Worked line")
	}
}

func TestPlanCardReportsProgressAndFolds(t *testing.T) {
	plan := []agent.PlanEntry{{Content: "one", Status: agent.PlanDone}, {Content: "two", Status: agent.PlanActive}, {Content: "three", Status: agent.PlanPending}}
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	p.running = true
	p.turn.Steps = []agentchat.Step{{Plan: plan}}
	tt := newTester(func() { a.agentView() }, 360, 900)
	if !tt.HasText("2 of 3") || !tt.HasText("three") {
		t.Fatalf("card: %v", tt.Texts())
	}
	if err := tt.Click("Hide plan: 2 of 3"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("three") || !tt.HasText("two") {
		t.Fatalf("one-line form should show only the current entry: %v", tt.Texts())
	}
}

func TestSubagentLaneOpensToItsBriefAndCalls(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	p.running, p.turn.Started = true, time.Now()
	p.turn.Steps = []agentchat.Step{
		{Call: &agent.Call{ID: "t", Name: "Task", Subagent: true, Description: "Welcome screen", Prompt: "Build the welcome screen.", Status: agent.ToolRunning}},
		{Call: &agent.Call{ID: "r", Parent: "t", Name: "Read", Kind: agent.KindRead, Detail: "theme.css", Status: agent.ToolDone}},
		{Call: &agent.Call{ID: "e", Parent: "t", Name: "execute", Kind: agent.KindDesign, Description: "Add the hero", Status: agent.ToolRunning}},
	}
	tt := newTester(func() { a.agentView() }, 360, 900)
	if tt.HasText("Build the welcome screen.") || tt.HasText("theme.css") || !tt.HasText("Add the hero") || !tt.HasText("2 steps") {
		t.Fatalf("closed lane: %v", tt.Texts())
	}
	if err := tt.Click("Show sub-agent: Welcome screen"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Build the welcome screen.", "theme.css", "Add the hero"} {
		if !tt.HasText(want) {
			t.Fatalf("open lane missing %q: %v", want, tt.Texts())
		}
	}
}

func TestTurnStatusSaysWhatWaitsOnThePerson(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	p.running, p.turn.Started = true, time.Now()
	p.turn.Steps = []agentchat.Step{{Call: &agent.Call{ID: "t", Name: "Task", Subagent: true, Description: "Welcome screen", Status: agent.ToolRunning}}}
	tt := newTester(func() { a.agentView() }, 360, 900)
	if !tt.HasText("Working for") {
		t.Fatalf("running turn: %v", tt.Texts())
	}
	inside := agentchat.NewQuestion(agent.Permission{Title: "Edit a file", Kind: "edit", Detail: "/p/.blueline/App.lib.ble", Parent: "t", ForTurn: true}, agentchat.Allowance{}, time.Now())
	p.turn.Ask(inside)
	settle(tt)
	if !tt.HasText("Working") || !tt.HasText("1 needs you") || !tt.HasText("Waiting for permission to edit App.lib.ble") {
		t.Fatalf("sub-agent asking: %v", tt.Texts())
	}
	p.turn.Drop(inside)
	p.turn.Ask(agentchat.NewQuestion(agent.Permission{Title: "Run a command", Kind: "execute", Detail: "go test ./...", ForTurn: true}, agentchat.Allowance{}, time.Now()))
	settle(tt)
	if !tt.HasText("Waiting for you") || tt.HasText("Working") {
		t.Fatalf("agent asking: %v", tt.Texts())
	}
}

func TestStepTimingSurvivesSaving(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	turn := agentchat.NewTurn(start)
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	call := func(id string, status agent.Status) agent.Event {
		return agent.Event{Call: &agent.Call{ID: id, Status: status}}
	}
	turn.Apply(call("1", agent.ToolRunning), at(0))
	turn.Apply(call("1", agent.ToolDone), at(20))
	turn.Apply(call("2", agent.ToolRunning), at(25))
	turn.Apply(call("1", agent.ToolDone), at(30)) // a late repeat keeps the first finish
	conversation := agentchat.Conversation{ID: agentchat.NewID(), Dir: t.TempDir(), Messages: []agentchat.Message{turn.Finish(at(65), "", nil)}}
	if err := conversation.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := agentchat.Load(conversation.Dir)
	if err != nil || len(loaded) != 1 {
		t.Fatal(loaded, err)
	}
	steps := loaded[0].Messages[0].Steps
	if steps[0].Took != 20*time.Second || steps[1].Took != 40*time.Second {
		t.Fatalf("took=%v, %v", steps[0].Took, steps[1].Took)
	}
}

func TestOpeningALiveGroupOrLaneDoesNotScroll(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	p.running, p.turn.Started = true, time.Now()
	conversation := p.conversation()
	for range 20 {
		conversation.Messages = append(conversation.Messages, agentchat.Message{Role: agentchat.RolePerson, Text: "Again"})
	}
	for _, call := range []agent.Call{
		{ID: "a", Name: "Read", Kind: agent.KindRead, Detail: "x.css", Status: agent.ToolDone},
		{ID: "b", Name: "Read", Kind: agent.KindRead, Detail: "y.css", Status: agent.ToolDone},
		{ID: "t", Name: "Task", Subagent: true, Description: "Welcome screen", Prompt: "Build the welcome screen.", Status: agent.ToolRunning},
	} {
		p.turn.Apply(agent.Event{Call: &call}, time.Now())
	}
	tt := newTester(func() { a.agentView() }, 360, 600)
	settle(tt)
	scroll := conversation.chat.Scroll
	if scroll.Y() == 0 || scroll.Y() < scroll.MaxY() {
		t.Fatalf("not following the end: %v of %v", scroll.Y(), scroll.MaxY())
	}
	for _, label := range []string{"Show sub-agent: Welcome screen", "Read x.css and y.css"} {
		at := scroll.Y()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if scroll.Y() != at {
			t.Fatalf("%s scrolled from %v to %v", label, at, scroll.Y())
		}
	}
}

func TestStoppedTurnTimesUnfinishedCallsAndStopsItsClock(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	start := time.Now().Add(-time.Minute)
	p.running, p.turn.Started, p.turn.Activity = true, start, start
	p.turn.Apply(agent.Event{Call: &agent.Call{ID: "t", Name: "Task", Subagent: true, Description: "Welcome screen", Status: agent.ToolRunning}}, start)
	tt := newTester(func() { a.agentView() }, 360, 900)
	if tt.Timers() == 0 {
		t.Fatal("a running turn has no clock")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.finishAgent(ctx, p.conversation(), "turn", "", nil)
	changed()
	settle(tt)
	tt.Advance(time.Second)
	steps := p.conversation().Messages[0].Steps
	if steps[0].Took < time.Minute {
		t.Fatalf("took=%v", steps[0].Took)
	}
	if !tt.HasText("Stopped") || tt.HasText("Working") || tt.Timers() != 0 {
		t.Fatalf("stopped turn: %d timers, %v", tt.Timers(), tt.Texts())
	}
}

func TestLiveFeedFollowsActivityAndKeepsWhatWasOpened(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	p.running, p.turn.Started = true, time.Now()
	for _, call := range []agent.Call{
		{ID: "a", Name: "Read", Kind: agent.KindRead, Detail: "x.css", Status: agent.ToolDone},
		{ID: "b", Name: "Read", Kind: agent.KindRead, Detail: "y.css", Status: agent.ToolDone},
	} {
		p.turn.Apply(agent.Event{Call: &call}, time.Now())
	}
	tt := newTester(func() { a.agentView() }, 360, 1400)
	settle(tt)
	for i := range 40 {
		update(nil, func() { p.turn.Apply(agent.Event{Text: fmt.Sprintf("Part %d. ", i), NewMessage: i%8 == 0}, time.Now()) })
		settle(tt)
	}
	tt.Advance(time.Second) // text fades in as it arrives
	if !tt.HasText("Part 39.") {
		t.Fatalf("streamed text not shown: %v", tt.Texts())
	}
	if err := tt.Click("Read x.css and y.css"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasExactText("y.css") {
		t.Fatalf("the group did not open: %v", tt.Texts())
	}
	p.turn.Apply(agent.Event{Call: &agent.Call{ID: "c", Name: "Read", Kind: agent.KindRead, Detail: "z.css", Status: agent.ToolRunning}}, time.Now())
	settle(tt)
	if !tt.HasExactText("y.css") || !tt.HasText("Reading z.css") {
		t.Fatalf("more activity closed the group: %v", tt.Texts())
	}
	if err := tt.Click("Reading z.css"); err != nil {
		t.Fatal(err)
	}
	p.turn.Apply(agent.Event{Call: &agent.Call{ID: "d", Name: "Grep", Kind: agent.KindSearch, Detail: "color:", Status: agent.ToolRunning}}, time.Now())
	settle(tt)
	if !tt.HasExactText("z.css") || !tt.HasExactText("color:") || !tt.HasText("Searching code") {
		t.Fatalf("an open live group does not follow its work: %v", tt.Texts())
	}
}

func TestFinishedTurnShowsItsAnswerAndWhatStillMatters(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	p.conversations = []*agentConversation{{ID: "c", Messages: []agentchat.Message{
		{Role: agentchat.RolePerson, Text: "go"},
		{Role: agentchat.RoleAgent, Text: "The answer.", Took: 5 * time.Second, Steps: []agentchat.Step{
			{Plan: []agent.PlanEntry{{Content: "Collect colours", Status: agent.PlanDone}}},
			{Text: "On the way."},
			{Call: &agent.Call{ID: "f", Name: "Bash", Kind: agent.KindCommand, Detail: "go vet", Status: agent.ToolFailed, Error: "unreachable code"}},
			{Permission: &agentchat.PermissionTrace{Title: "Delete design", Detail: "Old.ble", Decision: agent.Deny}},
			{Notice: &agent.Notice{Kind: agent.NoticeWarning, Text: "The context is nearly full."}},
			{Call: &agent.Call{ID: "t", Name: "Task", Subagent: true, Description: "Welcome screen", Status: agent.ToolFailed, Error: "Couldn't save"}},
		}},
	}}}
	p.selected = "c"
	tt := newTester(func() { a.agentView() }, 360, 900)
	always := []string{"The answer.", "The context is nearly full."}
	folded := []string{"Collect colours", "On the way.", "go vet", "Old.ble"}
	for _, want := range append(always, "Welcome screen did not finish") {
		if !tt.HasText(want) {
			t.Errorf("a folded turn hides %q: %v", want, tt.Texts())
		}
	}
	for _, hidden := range folded {
		if tt.HasText(hidden) {
			t.Errorf("a folded turn shows %q", hidden)
		}
	}
	if err := tt.Click("Welcome screen did not finish"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Couldn't save") {
		t.Errorf("the sub-agent does not open to why it failed: %v", tt.Texts())
	}
	if err := tt.Click("Worked for 5s"); err != nil {
		t.Fatal(err)
	}
	for _, want := range append(always, folded...) {
		if !tt.HasText(want) {
			t.Errorf("an opened turn hides %q: %v", want, tt.Texts())
		}
	}
}

func TestFailedTurnOpensOnTheCallThatEndedIt(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	p.running, p.turnID, p.turn = true, "turn", agentchat.NewTurn(time.Now())
	apply := func(call agent.Call) { p.turn.Apply(agent.Event{Call: &call}, time.Now()) }
	apply(agent.Call{ID: "a", Name: "Read", Kind: agent.KindRead, Detail: "x.css", Status: agent.ToolDone})
	apply(agent.Call{ID: "b", Name: "Bash", Kind: agent.KindCommand, Detail: "go vet", Status: agent.ToolFailed, Error: "unreachable code"})
	tt := newTester(func() { a.agentView() }, 360, 900)
	if tt.HasText("unreachable code") {
		t.Fatal("a failed call opened while the turn was going")
	}
	a.finishAgent(context.Background(), p.conversation(), "turn", "", errors.New("agent exited"))
	settle(tt)
	if !tt.HasText("unreachable code") || !tt.HasText("agent exited") {
		t.Fatalf("the turn does not show what ended it: %v", tt.Texts())
	}
}
