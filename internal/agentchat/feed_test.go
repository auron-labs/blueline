package agentchat

import (
	"blueline/internal/agent"
	"reflect"
	"testing"
	"time"
)

func call(kind agent.Kind, status agent.Status) Step {
	return Step{Call: &agent.Call{ID: string(kind), Kind: kind, Status: status}}
}

func design(tool, detail string) Step {
	return Step{Call: &agent.Call{Kind: agent.KindDesign, Name: "mcp__blueline__" + tool, Detail: detail, Status: agent.ToolDone}}
}

func say(text string) Step     { return Step{Text: text} }
func thought(text string) Step { return Step{Text: text, Thought: true} }
func notice(kind agent.NoticeKind) Step {
	return Step{Notice: &agent.Notice{Kind: kind}}
}

func perm() Step { return Step{Permission: &PermissionTrace{Title: "x"}} }

func plan() Step {
	return Step{Plan: []agent.PlanEntry{{Content: "a", Status: agent.PlanActive}}}
}

func subagent(id string) Step {
	return Step{Call: &agent.Call{ID: id, Subagent: true, Status: agent.ToolDone}}
}

func inside(parent string) Step {
	s := call(agent.KindRead, agent.ToolDone)
	s.Call.Parent = parent
	return s
}

// shape is the kinds and step indices of items, for comparing structure.
type shape struct {
	kind  FeedKind
	steps []int
}

func shapes(items []FeedItem) []shape {
	out := make([]shape, 0, len(items))
	for _, it := range items {
		out = append(out, shape{it.Kind, it.Steps})
	}
	return out
}

func TestAgentFeedStructure(t *testing.T) {
	done, failed, running := agent.ToolDone, agent.ToolFailed, agent.ToolRunning
	tests := []struct {
		name            string
		steps           []Step
		running, folded bool
		want            []shape
	}{
		{
			"calls between messages form one group each",
			[]Step{call(agent.KindRead, done), thought("t"), call(agent.KindCommand, done), say("a"), call(agent.KindRead, done), call(agent.KindRead, done), say("b")},
			false, false,
			[]shape{{FeedWork, []int{0, 1, 2}}, {FeedMessage, []int{3}}, {FeedWork, []int{4, 5}}, {FeedMessage, []int{6}}},
		},
		{
			"a failed call stays in its group",
			[]Step{call(agent.KindRead, done), call(agent.KindCommand, failed), call(agent.KindRead, done)},
			false, false,
			[]shape{{FeedWork, []int{0, 1, 2}}},
		},
		{
			"a lone call is a row, a lone thought a group",
			[]Step{call(agent.KindRead, done), say("a"), thought("t")},
			false, false,
			[]shape{{FeedCall, []int{0}}, {FeedMessage, []int{1}}, {FeedWork, []int{2}}},
		},
		{
			"plan comes first, notices and permissions split groups",
			[]Step{call(agent.KindRead, done), call(agent.KindRead, done), notice(agent.NoticeCompacted), perm(), call(agent.KindRead, done), plan(), call(agent.KindRead, done), notice(agent.NoticeRetry)},
			false, false,
			[]shape{{FeedPlan, []int{5}}, {FeedWork, []int{0, 1}}, {FeedNotice, []int{2}}, {FeedPermission, []int{3}}, {FeedWork, []int{4, 6}}, {FeedNotice, []int{7}}},
		},
		{
			"sub-agents and their calls form one card that splits groups",
			[]Step{call(agent.KindRead, done), call(agent.KindRead, done), subagent("a"), inside("a"), subagent("b"), inside("b"), call(agent.KindRead, done), call(agent.KindRead, done)},
			false, false,
			[]shape{{FeedWork, []int{0, 1}}, {FeedSubagents, []int{2, 4}}, {FeedWork, []int{6, 7}}},
		},
		{
			"calls sub-agents make meanwhile do not break the agent's own group",
			[]Step{subagent("a"), call(agent.KindRead, done), inside("a"), call(agent.KindRead, done)},
			false, false,
			[]shape{{FeedSubagents, []int{0}}, {FeedWork, []int{1, 3}}},
		},
		{
			"running turn: trailing group is live",
			[]Step{call(agent.KindRead, done), call(agent.KindCommand, running)},
			true, false,
			[]shape{{FeedWork, []int{0, 1}}},
		},
		{
			"running turn: a lone running call stays a group",
			[]Step{say("a"), call(agent.KindCommand, running)},
			true, false,
			[]shape{{FeedMessage, []int{0}}, {FeedWork, []int{1}}},
		},
		{
			"folded turn keeps warnings and unfinished sub-agents",
			[]Step{say("a"), call(agent.KindRead, done), call(agent.KindCommand, failed), notice(agent.NoticeCompacted), notice(agent.NoticeWarning), perm(), plan(), subagent("a"), {Call: &agent.Call{ID: "b", Subagent: true, Status: failed}}, inside("b"), say("b")},
			false, true,
			[]shape{{FeedNotice, []int{4}}, {FeedUnfinished, []int{8}}},
		},
		{
			"running turn is never folded",
			[]Step{say("a"), call(agent.KindRead, done), call(agent.KindRead, done)},
			true, true,
			[]shape{{FeedMessage, []int{0}}, {FeedWork, []int{1, 2}}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shapes(Feed(tc.steps, tc.running, tc.folded)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAgentFeedGroupFlags(t *testing.T) {
	steps := []Step{call(agent.KindRead, agent.ToolDone), call(agent.KindCommand, agent.ToolFailed), say("a"), call(agent.KindRead, agent.ToolDone), call(agent.KindRead, agent.ToolRunning)}
	items := Feed(steps, true, false)
	first, last := items[0].Group, items[2].Group
	if first.Live || !first.Failed {
		t.Errorf("first group live=%v failed=%v, want not live and failed", first.Live, first.Failed)
	}
	if !last.Live || last.Failed {
		t.Errorf("last group live=%v failed=%v, want live and not failed", last.Live, last.Failed)
	}
	if got := Feed(steps, false, false)[2].Group.Live; got {
		t.Error("a finished turn has no live group")
	}
}

func repeat(n int, s Step) []Step {
	out := make([]Step, n)
	for i := range out {
		out[i] = s
	}
	return out
}

func TestFeedSummary(t *testing.T) {
	read := call(agent.KindRead, agent.ToolDone)
	cmd := call(agent.KindCommand, agent.ToolRunning)
	file := func(kind agent.Kind, name string) Step {
		return Step{Call: &agent.Call{Kind: kind, Detail: name, Status: agent.ToolDone}}
	}
	tests := []struct {
		name        string
		steps       []Step
		two         bool
		wantLabel   string
		wantMore    int
		wantRunning string
	}{
		{"commands and files", append(repeat(2, cmd), repeat(4, read)...), true, "Ran 2 commands, read 4 files", 0, "Reading a file"},
		{"one design edited repeatedly", []Step{design("execute", "Home.ble"), design("get_screenshot", "Home"), design("execute", "Home.ble"), design("save", "Home.ble")}, true, "Edited Home.ble twice", 2, "Saving Home.ble"},
		{"two designs", []Step{design("execute", "Home.ble"), design("execute", "Menu.ble")}, true, "Edited Home.ble and Menu.ble", 0, "Editing Menu.ble"},
		{"three designs", []Step{design("execute", "A.ble"), design("execute", "B.ble"), design("execute", "C.ble")}, true, "Edited 3 designs", 0, "Editing C.ble"},
		{"edits naming no design", repeat(3, design("execute", "")), true, "Edited the design 3 times", 0, "Editing the design"},
		{"design system edit", []Step{design("execute", "App.lib.ble")}, true, "Edited App.lib.ble", 0, "Editing App.lib.ble"},
		{"skills and the design system", []Step{design("read_skill", "craft.md"), design("read_skill", "execute.md"), design("get_style", "Blueline")}, true, "Read 2 skills and the design system", 0, "Reading the design system"},
		{"named files", []Step{file(agent.KindRead, "versions.go"), file(agent.KindRead, "header.go"), file(agent.KindRead, "header.go")}, true, "Read versions.go and header.go", 0, "Reading header.go"},
		{"code edits", []Step{file(agent.KindEdit, "a.go"), file(agent.KindEdit, "a.go"), file(agent.KindEdit, "a.go")}, true, "Edited a.go 3 times", 0, "Editing a.go"},
		{"edit and search with leftovers", append(append(repeat(3, call(agent.KindEdit, agent.ToolDone)), repeat(2, call(agent.KindSearch, agent.ToolDone))...), repeat(2, call(agent.KindWeb, agent.ToolDone))...), true, "Edited 3 files, searched code twice", 2, "Searching the web"},
		{"web", repeat(2, call(agent.KindWeb, agent.ToolDone)), true, "Searched the web twice", 0, "Searching the web"},
		{"other tools", []Step{call(agent.KindMCP, agent.ToolDone), call(agent.KindSkill, agent.ToolDone), {Call: &agent.Call{Name: "lsp_hover"}}}, true, "Used 3 tools", 0, "Lsp hover"},
		{"design calls without an edit", []Step{design("get_screenshot", "Settings"), design("save", "x")}, true, "Used 2 tools", 0, "Saving x"},
		{"a command", []Step{file(agent.KindCommand, "go test ./...\ngo vet ./...")}, true, "Ran 1 command", 0, "Running go test ./..."},
		{"thinking after a call", []Step{read, thought("a")}, true, "Read 1 file", 0, "Thinking"},
		{"one clause fallback counts the second as more", append(repeat(2, cmd), repeat(4, read)...), false, "Ran 2 commands", 4, "Reading a file"},
		{"thoughts alone", []Step{thought("a")}, true, "Thought", 0, "Thinking"},
		{"thoughts are not calls", []Step{thought("a"), read}, true, "Read 1 file", 0, "Reading a file"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var idx []int
			for i := range tc.steps {
				idx = append(idx, i)
			}
			g := newFeedGroup(tc.steps, idx)
			label, more := g.Summary(tc.two)
			if label != tc.wantLabel || more != tc.wantMore {
				t.Errorf("summary = %q +%d, want %q +%d", label, more, tc.wantLabel, tc.wantMore)
			}
			if got := g.RunningSummary(); got != tc.wantRunning {
				t.Errorf("running summary = %q, want %q", got, tc.wantRunning)
			}
		})
	}
}

// A turn's view is made again where its revision says so, which streamed text
// must not cause.
func TestTurnRevisionLeavesOutStreamedText(t *testing.T) {
	now := time.Now()
	turn := NewTurn(now)
	for _, step := range []struct {
		what    string
		event   agent.Event
		changes int // index of the step that changes, or -1
	}{
		{"a message", agent.Event{Text: "Looking", NewMessage: true}, 0},
		{"more of it", agent.Event{Text: " at it"}, -1},
		{"a call", agent.Event{Call: &agent.Call{ID: "a", Status: agent.ToolRunning}}, 1},
		{"its result", agent.Event{Call: &agent.Call{ID: "a", Status: agent.ToolDone}}, 1},
		{"a plan", agent.Event{Plan: []agent.PlanEntry{{Content: "a"}}}, 2},
		{"usage", agent.Event{Usage: &agent.Usage{InputTokens: 1}}, -1},
	} {
		before := turn.Revision
		turn.Apply(step.event, now)
		if step.changes < 0 {
			if turn.Revision != before {
				t.Errorf("%s changed the revision", step.what)
			}
			continue
		}
		if turn.Revision == before || turn.Steps[step.changes].Revision != turn.Revision {
			t.Errorf("%s left the revision of its step at %d of %d", step.what, turn.Steps[step.changes].Revision, turn.Revision)
		}
	}
}
