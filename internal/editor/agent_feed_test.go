package editor

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"reflect"
	"testing"
)

func call(kind agent.Kind, status agent.Status) agentchat.Step {
	return agentchat.Step{Call: &agent.Call{ID: string(kind), Kind: kind, Status: status}}
}

func design(tool, detail string) agentchat.Step {
	return agentchat.Step{Call: &agent.Call{Kind: agent.KindDesign, Name: "mcp__blueline__" + tool, Detail: detail, Status: agent.ToolDone}}
}

func say(text string) agentchat.Step     { return agentchat.Step{Text: text} }
func thought(text string) agentchat.Step { return agentchat.Step{Text: text, Thought: true} }
func notice(kind agent.NoticeKind) agentchat.Step {
	return agentchat.Step{Notice: &agent.Notice{Kind: kind}}
}

func perm() agentchat.Step { return agentchat.Step{Permission: &agentchat.PermissionTrace{Title: "x"}} }

func plan() agentchat.Step {
	return agentchat.Step{Plan: []agent.PlanEntry{{Content: "a", Status: agent.PlanActive}}}
}

func subagent(id string) agentchat.Step {
	return agentchat.Step{Call: &agent.Call{ID: id, Subagent: true, Status: agent.ToolDone}}
}

func inside(parent string) agentchat.Step {
	s := call(agent.KindRead, agent.ToolDone)
	s.Call.Parent = parent
	return s
}

// shape is the kinds and step indices of items, for comparing structure.
type shape struct {
	kind  feedKind
	steps []int
}

func shapes(items []feedItem) []shape {
	out := make([]shape, 0, len(items))
	for _, it := range items {
		out = append(out, shape{it.kind, it.steps})
	}
	return out
}

func TestAgentFeedStructure(t *testing.T) {
	done, failed, running := agent.ToolDone, agent.ToolFailed, agent.ToolRunning
	tests := []struct {
		name            string
		steps           []agentchat.Step
		running, folded bool
		want            []shape
	}{
		{
			"calls between messages form one group each",
			[]agentchat.Step{call(agent.KindRead, done), thought("t"), call(agent.KindCommand, done), say("a"), call(agent.KindRead, done), call(agent.KindRead, done), say("b")},
			false, false,
			[]shape{{feedWork, []int{0, 1, 2}}, {feedMessage, []int{3}}, {feedWork, []int{4, 5}}, {feedMessage, []int{6}}},
		},
		{
			"a failed call stays in its group",
			[]agentchat.Step{call(agent.KindRead, done), call(agent.KindCommand, failed), call(agent.KindRead, done)},
			false, false,
			[]shape{{feedWork, []int{0, 1, 2}}},
		},
		{
			"a lone call is a row, a lone thought a group",
			[]agentchat.Step{call(agent.KindRead, done), say("a"), thought("t")},
			false, false,
			[]shape{{feedCall, []int{0}}, {feedMessage, []int{1}}, {feedWork, []int{2}}},
		},
		{
			"plan comes first, notices and permissions split groups",
			[]agentchat.Step{call(agent.KindRead, done), call(agent.KindRead, done), notice(agent.NoticeCompacted), perm(), call(agent.KindRead, done), plan(), call(agent.KindRead, done), notice(agent.NoticeRetry)},
			false, false,
			[]shape{{feedPlan, []int{5}}, {feedWork, []int{0, 1}}, {feedNotice, []int{2}}, {feedPermission, []int{3}}, {feedWork, []int{4, 6}}, {feedNotice, []int{7}}},
		},
		{
			"sub-agents and their calls form one card that splits groups",
			[]agentchat.Step{call(agent.KindRead, done), call(agent.KindRead, done), subagent("a"), inside("a"), subagent("b"), inside("b"), call(agent.KindRead, done), call(agent.KindRead, done)},
			false, false,
			[]shape{{feedWork, []int{0, 1}}, {feedSubagents, []int{2, 4}}, {feedWork, []int{6, 7}}},
		},
		{
			"calls sub-agents make meanwhile do not break the agent's own group",
			[]agentchat.Step{subagent("a"), call(agent.KindRead, done), inside("a"), call(agent.KindRead, done)},
			false, false,
			[]shape{{feedSubagents, []int{0}}, {feedWork, []int{1, 3}}},
		},
		{
			"running turn: trailing group is live",
			[]agentchat.Step{call(agent.KindRead, done), call(agent.KindCommand, running)},
			true, false,
			[]shape{{feedWork, []int{0, 1}}},
		},
		{
			"running turn: a lone running call stays a group",
			[]agentchat.Step{say("a"), call(agent.KindCommand, running)},
			true, false,
			[]shape{{feedMessage, []int{0}}, {feedWork, []int{1}}},
		},
		{
			"folded turn keeps failures, plan, permissions and unfinished sub-agents",
			[]agentchat.Step{say("a"), call(agent.KindRead, done), call(agent.KindCommand, failed), notice(agent.NoticeCompacted), notice(agent.NoticeWarning), perm(), plan(), subagent("a"), {Call: &agent.Call{ID: "b", Subagent: true, Status: failed}}, inside("b"), say("b")},
			false, true,
			[]shape{{feedPlan, []int{6}}, {feedCall, []int{2}}, {feedNotice, []int{4}}, {feedPermission, []int{5}}, {feedUnfinished, []int{8}}},
		},
		{
			"running turn is never folded",
			[]agentchat.Step{say("a"), call(agent.KindRead, done), call(agent.KindRead, done)},
			true, true,
			[]shape{{feedMessage, []int{0}}, {feedWork, []int{1, 2}}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shapes(agentFeed(tc.steps, tc.running, tc.folded)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAgentFeedGroupFlags(t *testing.T) {
	steps := []agentchat.Step{call(agent.KindRead, agent.ToolDone), call(agent.KindCommand, agent.ToolFailed), say("a"), call(agent.KindRead, agent.ToolDone), call(agent.KindRead, agent.ToolRunning)}
	items := agentFeed(steps, true, false)
	first, last := items[0].group, items[2].group
	if first.live || !first.failed {
		t.Errorf("first group live=%v failed=%v, want not live and failed", first.live, first.failed)
	}
	if !last.live || last.failed {
		t.Errorf("last group live=%v failed=%v, want live and not failed", last.live, last.failed)
	}
	if got := agentFeed(steps, false, false)[2].group.live; got {
		t.Error("a finished turn has no live group")
	}
}

func TestMessageFolded(t *testing.T) {
	for _, tc := range []struct {
		m    agentchat.Message
		want bool
	}{
		{agentchat.Message{}, true},
		{agentchat.Message{Open: true}, false},
		{agentchat.Message{Ended: agentchat.Stopped}, false},
		{agentchat.Message{Ended: agentchat.Failed}, false},
	} {
		if got := tc.m.Folded(); got != tc.want {
			t.Errorf("%+v folded = %v, want %v", tc.m, got, tc.want)
		}
	}
}

func repeat(n int, s agentchat.Step) []agentchat.Step {
	out := make([]agentchat.Step, n)
	for i := range out {
		out[i] = s
	}
	return out
}

func TestFeedSummary(t *testing.T) {
	read := call(agent.KindRead, agent.ToolDone)
	cmd := call(agent.KindCommand, agent.ToolRunning)
	file := func(kind agent.Kind, name string) agentchat.Step {
		return agentchat.Step{Call: &agent.Call{Kind: kind, Detail: name, Status: agent.ToolDone}}
	}
	tests := []struct {
		name        string
		steps       []agentchat.Step
		two         bool
		wantLabel   string
		wantMore    int
		wantRunning string
	}{
		{"commands and files", append(repeat(2, cmd), repeat(4, read)...), true, "Ran 2 commands, read 4 files", 0, "Reading 4 files"},
		{"one design edited repeatedly", []agentchat.Step{design("execute", "Home.ble"), design("get_screenshot", "Home"), design("execute", "Home.ble"), design("save", "Home.ble")}, true, "Edited Home.ble twice", 2, "Editing Home.ble"},
		{"two designs", []agentchat.Step{design("execute", "Home.ble"), design("execute", "Menu.ble")}, true, "Edited Home.ble and Menu.ble", 0, "Editing Home.ble and Menu.ble"},
		{"three designs", []agentchat.Step{design("execute", "A.ble"), design("execute", "B.ble"), design("execute", "C.ble")}, true, "Edited 3 designs", 0, "Editing 3 designs"},
		{"edits naming no design", repeat(3, design("execute", "")), true, "Edited the design 3 times", 0, "Editing the design"},
		{"design system edit", []agentchat.Step{design("execute", "App.lib.ble")}, true, "Edited App.lib.ble", 0, "Editing App.lib.ble"},
		{"skills and the design system", []agentchat.Step{design("read_skill", "craft.md"), design("read_skill", "execute.md"), design("get_style", "Blueline")}, true, "Read 2 skills and the design system", 0, "Reading 2 skills and the design system"},
		{"named files", []agentchat.Step{file(agent.KindRead, "versions.go"), file(agent.KindRead, "header.go"), file(agent.KindRead, "header.go")}, true, "Read versions.go and header.go", 0, "Reading versions.go and header.go"},
		{"code edits", []agentchat.Step{file(agent.KindEdit, "a.go"), file(agent.KindEdit, "a.go"), file(agent.KindEdit, "a.go")}, true, "Edited a.go 3 times", 0, "Editing a.go"},
		{"edit and search with leftovers", append(append(repeat(3, call(agent.KindEdit, agent.ToolDone)), repeat(2, call(agent.KindSearch, agent.ToolDone))...), repeat(2, call(agent.KindWeb, agent.ToolDone))...), true, "Edited 3 files, searched code twice", 2, "Searching the web"},
		{"web", repeat(2, call(agent.KindWeb, agent.ToolDone)), true, "Searched the web twice", 0, "Searching the web"},
		{"other tools", []agentchat.Step{call(agent.KindMCP, agent.ToolDone), call(agent.KindSkill, agent.ToolDone), call("", agent.ToolDone)}, true, "Used 3 tools", 0, "Using 3 tools"},
		{"design calls without an edit", []agentchat.Step{design("get_screenshot", "Settings"), design("save", "x")}, true, "Used 2 tools", 0, "Using 2 tools"},
		{"one clause fallback counts the second as more", append(repeat(2, cmd), repeat(4, read)...), false, "Ran 2 commands", 4, "Reading 4 files"},
		{"thoughts alone", []agentchat.Step{thought("a")}, true, "Thought", 0, "Thinking"},
		{"thoughts are not calls", []agentchat.Step{thought("a"), read}, true, "Read 1 file", 0, "Reading 1 file"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var idx []int
			for i := range tc.steps {
				idx = append(idx, i)
			}
			g := newFeedGroup(tc.steps, idx)
			label, more := g.summary(tc.two)
			if label != tc.wantLabel || more != tc.wantMore {
				t.Errorf("summary = %q +%d, want %q +%d", label, more, tc.wantLabel, tc.wantMore)
			}
			if got := g.runningSummary(); got != tc.wantRunning {
				t.Errorf("running summary = %q, want %q", got, tc.wantRunning)
			}
		})
	}
}
