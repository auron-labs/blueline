package editor

import (
	"blueline/internal/agent"
	"blueline/internal/ble"
	"blueline/internal/toolhost"
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestAgentActivityStreamsTimesThoughtsAndKeepsFailureDetails(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	start := time.Now().Add(-time.Minute)
	a.agent.running, a.agent.turn, a.agent.started, a.agent.activity = true, "turn", start, start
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
		a.agent.apply(event, at(2*i+2))
	}
	live := a.agent.live
	if len(live) != 5 || !live[0].thought || live[0].text != "Plan the card." || live[0].took != 6*time.Second || live[0].thinking ||
		live[1].text != "Looking at the project." || live[2].call.Label() != "Get app state" || live[2].call.Status != agent.ToolDone ||
		live[3].call.Status != agent.ToolFailed || !live[4].thinking || live[4].started != at(16) {
		t.Fatalf("steps=%+v", live)
	}

	tt := newTester(func() { a.agentView() }, 320, 900)
	// The group the turn is working in starts open, under what it is doing.
	for _, want := range []string{"Thought for 6s", "Looking at the project.", "Get app state", "Add a sign-in card", "Settings.ble", "node frame-1 not found", "Thinking…", "Retry with"} {
		if !tt.HasText(want) {
			t.Fatalf("live view missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText("Plan the card.") {
		t.Fatal("a finished thought is open")
	}
	if err := tt.Click("Hide details of Add a sign-in card"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("node frame-1 not found") {
		t.Fatal("collapsed error still shown")
	}
	if err := tt.Click("Hide steps: Editing Settings.ble"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Get app state") {
		t.Fatalf("closed group still open: %v", tt.Texts())
	}
	if err := tt.Click("Show steps: Editing Settings.ble"); err != nil {
		t.Fatal(err)
	}

	// The finished turn keeps its steps behind how long it worked.
	h := newTestHost(nil)
	saved := appTools
	appTools = h
	defer func() { appTools = saved }()
	token, _, _ := h.StartTurn(context.Background(), toolhost.TurnStart{Design: "/tmp/x.ble", Request: "tidy"})
	a.agent.turn = token
	conversation := a.agent.conversation()
	a.agent.apply(agent.Event{Text: "That edit failed.", NewMessage: true}, time.Now())
	a.finishAgent(context.Background(), conversation, token, "That edit failed.", nil)
	message := conversation.messages[len(conversation.messages)-1]
	if message.Text != "That edit failed." || len(message.Steps) != 5 || message.Steps[4].thinking || message.took <= 0 || a.agent.live != nil {
		t.Fatalf("message=%+v live=%v", message, a.agent.live)
	}
	settle(tt)
	// A finished turn keeps only its failed call beside the reply.
	if tt.HasText("Get app state") || !tt.HasText("Add a sign-in card") || !tt.HasText("That edit failed.") {
		t.Fatalf("finished transcript: %v", tt.Texts())
	}
	if err := tt.Click("Show steps: Worked for " + formatTook(message.took)); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Get app state") {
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

func TestClosingMessage(t *testing.T) {
	say := func(text string) agentStep { return agentStep{text: text} }
	call := agentStep{call: &agent.Call{ID: "1"}}
	for _, tc := range []struct {
		name  string
		steps []agentStep
		want  string
		rest  int
	}{
		{"not streamed", nil, "summary", 0},
		{"only tools", []agentStep{call}, "summary", 1},
		{"ends with a message", []agentStep{say("first"), call, say("last ")}, "last", 2},
		{"ends on a tool call", []agentStep{say("first"), call}, "", 2},
		{"ends on a thought", []agentStep{say("first"), {text: "hmm", thought: true}}, "", 2},
		{"only thoughts", []agentStep{{text: "hmm", thought: true}}, "summary", 1},
	} {
		text, rest := closingMessage(tc.steps, "summary")
		if text != tc.want || len(rest) != tc.rest {
			t.Errorf("%s: text=%q rest=%d", tc.name, text, len(rest))
		}
	}
}

func TestAgentModelAndEffortSelection(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	saved := appPrefs
	defer func() { appPrefs = saved }()
	appPrefs.AgentChoices = nil

	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	a.agent.setProviders([]agent.Provider{{Name: "Codex · CLI"}, {Name: "Other · ACP"}}, nil)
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
	if model, effort := a.agent.selection(); model != "big" || effort != "low" {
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
	if model, effort := a.agent.selection(); model != "small" || effort != "medium" {
		t.Fatalf("selection=%q/%q", model, effort)
	}
	if got := appPrefs.AgentChoices["Codex · CLI"]; got != (agentChoice{Model: "small", Effort: "high"}) {
		t.Fatalf("saved choice=%+v", got)
	}
	a.agent.provider = "Other · ACP"
	if model, _ := a.agent.selection(); model != "big" {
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

// The transcript shows the turn as working whenever nothing else on screen
// is in progress.
func TestIdleTurnShowsWorking(t *testing.T) {
	a := &editorApp{}
	now := time.Now()
	if !idle(a.agent.live) {
		t.Fatal("a turn with no activity yet is not idle")
	}
	a.agent.apply(agent.Event{Thought: true, NewMessage: true}, now)
	if idle(a.agent.live) {
		t.Fatal("a thought in progress counts as idle")
	}
	a.agent.apply(agent.Event{Call: &agent.Call{ID: "c1", Name: "execute", Status: agent.ToolRunning}}, now)
	if idle(a.agent.live) {
		t.Fatal("a running call counts as idle")
	}
	a.agent.apply(agent.Event{Call: &agent.Call{ID: "c1", Status: agent.ToolDone}}, now)
	if !idle(a.agent.live) {
		t.Fatal("a turn between steps is not idle")
	}
}

func TestCallLabelTense(t *testing.T) {
	tests := []struct {
		call          agent.Call
		running, done string
	}{
		{agent.Call{Kind: agent.KindCommand}, "Running", "Ran"},
		{agent.Call{Kind: agent.KindWeb, Name: "WebFetch"}, "Fetching", "Fetched"},
		{agent.Call{Kind: agent.KindEdit, Name: "Write"}, "Creating", "Created"},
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
	read := agentStep{call: &agent.Call{ID: "r", Name: "Read", Kind: agent.KindRead, Detail: "a.go", Status: agent.ToolDone}}
	p.conversations = []*agentConversation{{id: "c", messages: []agentMessage{
		{Role: "You", Text: "go"},
		{Role: "Agent", ended: endStopped, took: 48 * time.Second, Steps: []agentStep{read}},
		{Role: "Agent", ended: endFailed, endErr: "Servers are overloaded\n529 overloaded_error", took: 5 * time.Second, Steps: []agentStep{read}},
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
	p.live = []agentStep{{plan: plan}}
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
	p.running, p.started = true, time.Now()
	p.live = []agentStep{
		{call: &agent.Call{ID: "t", Name: "Task", Subagent: true, Description: "Welcome screen", Prompt: "Build the welcome screen.", Status: agent.ToolRunning}},
		{call: &agent.Call{ID: "r", Parent: "t", Name: "Read", Kind: agent.KindRead, Detail: "theme.css", Status: agent.ToolDone}},
		{call: &agent.Call{ID: "e", Parent: "t", Name: "execute", Kind: agent.KindDesign, Description: "Add the hero", Status: agent.ToolRunning}},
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

func TestTurnHeaderSaysWhatWaitsOnThePerson(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	p.running, p.started = true, time.Now()
	p.live = []agentStep{{call: &agent.Call{ID: "t", Name: "Task", Subagent: true, Description: "Welcome screen", Status: agent.ToolRunning}}}
	tt := newTester(func() { a.agentView() }, 360, 900)
	if !tt.HasText("Working") || !tt.HasText("Step 1") {
		t.Fatalf("running header: %v", tt.Texts())
	}
	p.pending = []*agentPermission{{request: agent.Permission{Title: "Edit a file", Kind: "edit", Detail: "/p/.blueline/App.lib.ble", Parent: "t", ForTurn: true}}}
	changed()
	settle(tt)
	if !tt.HasText("Working") || !tt.HasText("1 needs you") || !tt.HasText("Waiting for permission to edit App.lib.ble") {
		t.Fatalf("sub-agent asking: %v", tt.Texts())
	}
	p.pending = []*agentPermission{{request: agent.Permission{Title: "Run a command", Kind: "execute", Detail: "go test ./...", ForTurn: true}}}
	changed()
	settle(tt)
	if !tt.HasText("Waiting for you") || tt.HasText("Working") {
		t.Fatalf("agent asking: %v", tt.Texts())
	}
}

func TestStepTimingSurvivesSaving(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	p.activity = start
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	call := func(id string, status agent.Status) agent.Event {
		return agent.Event{Call: &agent.Call{ID: id, Status: status}}
	}
	p.apply(call("1", agent.ToolRunning), at(0))
	p.apply(call("1", agent.ToolDone), at(20))
	p.apply(call("2", agent.ToolRunning), at(25))
	p.apply(call("1", agent.ToolDone), at(30)) // a late repeat keeps the first finish
	p.endCalls(at(65))
	conversation := &agentConversation{id: "0123456789abcdef", dir: t.TempDir(), messages: []agentMessage{{Role: "Agent", Steps: p.live}}}
	conversation.save(context.Background())
	loaded, err := readConversation(filepath.Join(conversation.dir, conversation.id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	steps := loaded.messages[0].Steps
	if steps[0].took != 20*time.Second || steps[1].took != 40*time.Second {
		t.Fatalf("took=%v, %v", steps[0].took, steps[1].took)
	}
	if got := stepsSpan(steps, []int{0, 1}); got != 65*time.Second {
		t.Fatalf("span=%v", got)
	}
	// Steps saved without their start have no span to show.
	steps[0].started = time.Time{}
	if got := stepsSpan(steps, []int{0, 1}); got != 0 {
		t.Fatalf("untimed span=%v", got)
	}
}

func TestOpeningALiveGroupOrLaneDoesNotScroll(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	p.running, p.started = true, time.Now()
	conversation := p.conversation()
	for range 20 {
		conversation.messages = append(conversation.messages, agentMessage{Role: "You", Text: "Again"})
	}
	for _, call := range []agent.Call{
		{ID: "a", Name: "Read", Kind: agent.KindRead, Detail: "x.css", Status: agent.ToolDone},
		{ID: "b", Name: "Read", Kind: agent.KindRead, Detail: "y.css", Status: agent.ToolDone},
		{ID: "t", Name: "Task", Subagent: true, Description: "Welcome screen", Prompt: "Build the welcome screen.", Status: agent.ToolRunning},
	} {
		p.apply(agent.Event{Call: &call}, time.Now())
	}
	tt := newTester(func() { a.agentView() }, 360, 600)
	settle(tt)
	scroll := conversation.scrollState()
	if scroll.Y() == 0 || scroll.Y() < scroll.MaxY() {
		t.Fatalf("not following the end: %v of %v", scroll.Y(), scroll.MaxY())
	}
	for _, label := range []string{"Show sub-agent: Welcome screen", "Show steps: Read x.css and y.css"} {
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
	p.running, p.started, p.activity = true, start, start
	p.apply(agent.Event{Call: &agent.Call{ID: "t", Name: "Task", Subagent: true, Description: "Welcome screen", Status: agent.ToolRunning}}, start)
	tt := newTester(func() { a.agentView() }, 360, 900)
	if tt.Timers() != 1 {
		t.Fatalf("running turn has %d timers", tt.Timers())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	a.finishAgent(ctx, p.conversation(), "turn", "", nil)
	changed()
	settle(tt)
	steps := p.conversation().messages[0].Steps
	if steps[0].took < time.Minute {
		t.Fatalf("took=%v", steps[0].took)
	}
	if !tt.HasText("Stopped") || tt.HasText("Working") || tt.Timers() != 0 {
		t.Fatalf("stopped turn: %d timers, %v", tt.Timers(), tt.Texts())
	}
}

// The live feed keeps the rows that did not change while activity streams in,
// and their toggles must still reach the turn's steps after it grew.
func TestLiveFeedFollowsActivityAndKeepsTogglesWorking(t *testing.T) {
	a := &editorApp{cv: newCanvas(ble.NewDocument())}
	p := a.panel()
	p.running, p.started = true, time.Now()
	for _, call := range []agent.Call{
		{ID: "a", Name: "Read", Kind: agent.KindRead, Detail: "x.css", Status: agent.ToolDone},
		{ID: "b", Name: "Read", Kind: agent.KindRead, Detail: "y.css", Status: agent.ToolDone},
	} {
		p.apply(agent.Event{Call: &call}, time.Now())
	}
	tt := newTester(func() { a.agentView() }, 360, 600)
	settle(tt)
	for i := range 40 {
		update(nil, func() { p.apply(agent.Event{Text: fmt.Sprintf("Part %d. ", i), NewMessage: i%8 == 0}, time.Now()) })
		settle(tt)
	}
	if !tt.HasText("Part 39.") {
		t.Fatalf("streamed text not shown: %v", tt.Texts())
	}
	if err := tt.Click("Show steps: Read x.css and y.css"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("y.css") || !p.live[0].groupOpen {
		t.Fatalf("the group did not open: %v", tt.Texts())
	}
}
