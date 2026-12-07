package editor

import (
	"blueline/internal/agent"
	"reflect"
	"testing"
)

func call(kind agent.Kind, status agent.Status) agentStep {
	return agentStep{call: &agent.Call{ID: string(kind), Kind: kind, Status: status}}
}

func design(tool, detail string) agentStep {
	return agentStep{call: &agent.Call{Kind: agent.KindDesign, Name: "mcp__blueline__" + tool, Detail: detail, Status: agent.ToolDone}}
}

func say(text string) agentStep     { return agentStep{text: text} }
func thought(text string) agentStep { return agentStep{text: text, thought: true} }
func notice(kind agent.NoticeKind) agentStep {
	return agentStep{notice: &agent.Notice{Kind: kind}}
}
func perm() agentStep { return agentStep{permission: &agentPermissionTrace{Title: "x"}} }
func plan() agentStep {
	return agentStep{plan: []agent.PlanEntry{{Content: "a", Status: agent.PlanActive}}}
}

func subagent(id string) agentStep {
	return agentStep{call: &agent.Call{ID: id, Subagent: true, Status: agent.ToolDone}}
}

func inside(parent string) agentStep {
	s := call(agent.KindRead, agent.ToolDone)
	s.call.Parent = parent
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
		steps           []agentStep
		running, folded bool
		want            []shape
	}{
		{
			"calls between messages form one group each",
			[]agentStep{call(agent.KindRead, done), thought("t"), call(agent.KindCommand, done), say("a"), call(agent.KindRead, done), call(agent.KindRead, done), say("b")},
			false, false,
			[]shape{{feedWork, []int{0, 1, 2}}, {feedMessage, []int{3}}, {feedWork, []int{4, 5}}, {feedMessage, []int{6}}},
		},
		{
			"a failed call stays in its group",
			[]agentStep{call(agent.KindRead, done), call(agent.KindCommand, failed), call(agent.KindRead, done)},
			false, false,
			[]shape{{feedWork, []int{0, 1, 2}}},
		},
		{
			"a lone call is a row, a lone thought a group",
			[]agentStep{call(agent.KindRead, done), say("a"), thought("t")},
			false, false,
			[]shape{{feedCall, []int{0}}, {feedMessage, []int{1}}, {feedWork, []int{2}}},
		},
		{
			"plan comes first, notices and permissions split groups",
			[]agentStep{call(agent.KindRead, done), call(agent.KindRead, done), notice(agent.NoticeCompacted), perm(), call(agent.KindRead, done), plan(), call(agent.KindRead, done), notice(agent.NoticeRetry)},
			false, false,
			[]shape{{feedPlan, []int{5}}, {feedWork, []int{0, 1}}, {feedNotice, []int{2}}, {feedPermission, []int{3}}, {feedWork, []int{4, 6}}, {feedNotice, []int{7}}},
		},
		{
			"sub-agents and their calls form one card that splits groups",
			[]agentStep{call(agent.KindRead, done), call(agent.KindRead, done), subagent("a"), inside("a"), subagent("b"), inside("b"), call(agent.KindRead, done), call(agent.KindRead, done)},
			false, false,
			[]shape{{feedWork, []int{0, 1}}, {feedSubagents, []int{2, 4}}, {feedWork, []int{6, 7}}},
		},
		{
			"running turn: trailing group is live",
			[]agentStep{call(agent.KindRead, done), call(agent.KindCommand, running)},
			true, false,
			[]shape{{feedWork, []int{0, 1}}},
		},
		{
			"running turn: a lone running call stays a group",
			[]agentStep{say("a"), call(agent.KindCommand, running)},
			true, false,
			[]shape{{feedMessage, []int{0}}, {feedWork, []int{1}}},
		},
		{
			"folded turn keeps failures, plan, permissions and sub-agents",
			[]agentStep{say("a"), call(agent.KindRead, done), call(agent.KindCommand, failed), notice(agent.NoticeCompacted), notice(agent.NoticeWarning), perm(), plan(), subagent("a"), inside("a"), say("b")},
			false, true,
			[]shape{{feedPlan, []int{6}}, {feedCall, []int{2}}, {feedNotice, []int{4}}, {feedPermission, []int{5}}, {feedSubagents, []int{7}}},
		},
		{
			"running turn is never folded",
			[]agentStep{say("a"), call(agent.KindRead, done), call(agent.KindRead, done)},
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
	steps := []agentStep{call(agent.KindRead, agent.ToolDone), call(agent.KindCommand, agent.ToolFailed), say("a"), call(agent.KindRead, agent.ToolDone), call(agent.KindRead, agent.ToolRunning)}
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
		m    agentMessage
		want bool
	}{
		{agentMessage{}, true},
		{agentMessage{open: true}, false},
		{agentMessage{ended: endStopped}, false},
		{agentMessage{ended: endFailed}, false},
	} {
		if got := tc.m.folded(); got != tc.want {
			t.Errorf("%+v folded = %v, want %v", tc.m, got, tc.want)
		}
	}
}

func repeat(n int, s agentStep) []agentStep {
	out := make([]agentStep, n)
	for i := range out {
		out[i] = s
	}
	return out
}

func TestFeedSummary(t *testing.T) {
	read := call(agent.KindRead, agent.ToolDone)
	cmd := call(agent.KindCommand, agent.ToolRunning)
	tests := []struct {
		name      string
		steps     []agentStep
		two       bool
		wantLabel string
		wantMore  int
	}{
		{"commands and files", append(repeat(2, cmd), repeat(4, read)...), true, "Ran 2 commands, read 4 files", 0},
		{"singulars", []agentStep{cmd, read}, true, "Ran 1 command, read 1 file", 0},
		{"edit and search with leftovers", append(append(repeat(3, call(agent.KindEdit, agent.ToolDone)), repeat(2, call(agent.KindSearch, agent.ToolDone))...), repeat(2, call(agent.KindWeb, agent.ToolDone))...), true, "Edited 3 files, searched code twice", 2},
		{"search many times", repeat(6, call(agent.KindSearch, agent.ToolDone)), true, "Searched code 6 times", 0},
		{"web", repeat(2, call(agent.KindWeb, agent.ToolDone)), true, "Searched the web twice", 0},
		{"other tools", []agentStep{call(agent.KindMCP, agent.ToolDone), call(agent.KindSkill, agent.ToolDone), call("", agent.ToolDone)}, true, "Used 3 tools", 0},
		{
			"design edits, other design calls count as more",
			[]agentStep{design("execute", "Project.ble"), design("get_screenshot", "Settings"), design("execute", "Project.ble"), design("save", "Project.ble")},
			true, "Edited the design twice", 2,
		},
		{"design system edit", []agentStep{design("execute", "App.lib.ble")}, true, "Edited the design system once", 0},
		{"design calls without an edit", []agentStep{design("get_screenshot", "Settings"), design("save", "x")}, true, "Used 2 tools", 0},
		{"code and design edits order", []agentStep{design("execute", "P.ble"), cmd, call(agent.KindEdit, agent.ToolDone)}, true, "Ran 1 command, edited 1 file", 1},
		{"one clause fallback counts the second as more", append(repeat(2, cmd), repeat(4, read)...), false, "Ran 2 commands", 4},
		{"thoughts alone", []agentStep{thought("a")}, true, "Thought", 0},
		{"thoughts are not calls", []agentStep{thought("a"), read}, true, "Read 1 file", 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var idx []int
			for i := range tc.steps {
				idx = append(idx, i)
			}
			g := &feedGroup{clauses: feedClauses(tc.steps, idx)}
			for _, s := range tc.steps {
				if s.call != nil {
					g.calls++
				}
			}
			label, more := g.summary(tc.two)
			if label != tc.wantLabel || more != tc.wantMore {
				t.Errorf("summary = %q +%d, want %q +%d", label, more, tc.wantLabel, tc.wantMore)
			}
		})
	}
}
