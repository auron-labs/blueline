package editor

// The structure of an agent turn's activity feed: which steps stand alone and
// which collapse into a group summarised as "Ran 3 commands, read 4 files" or
// "Edited Home.ble 4 times".
// Drawing the items is left to the renderer.

import (
	"blueline/internal/agent"
	"blueline/internal/docpath"
	"fmt"
	"slices"
	"strings"
)

type feedKind int

const (
	feedMessage    feedKind = iota // something the agent said to the person
	feedWork                       // a group of calls and thoughts, summarised
	feedCall                       // one call on its own row
	feedPlan                       // the turn's plan
	feedNotice                     // a status line from the agent's runtime
	feedPermission                 // a permission request the person answered
	feedSubagents                  // the sub-agents the agent started
	feedUnfinished                 // a sub-agent of a folded turn that did not finish
)

// feedItem is one entry of the feed. steps are indices into the turn's steps:
// one for every kind but feedWork and feedSubagents, which hold their group's
// steps (for feedSubagents, only the sub-agent calls). A sub-agent's own calls
// are found with subagentCalls.
type feedItem struct {
	kind    feedKind
	steps   []int
	group   *feedGroup // feedWork only
	compact bool       // feedPlan: shown as its one-line form
}

// feedGroup summarises the calls between two standalone items. Failed calls
// and thoughts stay inside it, and failed marks it for the person.
type feedGroup struct {
	live    bool // the turn is running and this group holds its latest activity
	failed  bool
	calls   int          // calls in the group
	clauses []feedClause // at most two, most telling first
	latest  feedClause   // of the most recent call a clause can name
}

// feedClause is a phrase such as "ran 3 commands", its present form and the
// calls it covers.
type feedClause struct {
	bucket        int
	text, running string
	calls         int
}

// folded reports whether the turn's steps are collapsed to its "Worked for"
// line. A turn that was stopped or failed stays itemised.
func (m *agentMessage) folded() bool { return !m.open && m.ended == "" }

// agentFeed turns a turn's steps into feed items in order, leaving out a call
// that waits for the person to allow it. The plan comes
// first. Messages, notices, permission traces and sub-agents break the work
// between them into groups; the calls sub-agents make meanwhile do not. A
// running turn's last group is live when nothing follows it. A folded turn
// keeps only what the person should still see: the plan in its short form,
// failed calls, permission traces, sub-agents that did not finish and warnings
// or errors.
func agentFeed(steps []agentStep, running, folded bool) []feedItem {
	folded = folded && !running
	var items []feedItem
	var plan *feedItem
	var work, subagents []int

	flushWork := func(last bool) {
		items = append(items, workItems(steps, work, running && last, folded)...)
		work = nil
	}
	flushSubagents := func() {
		switch {
		case len(subagents) == 0:
		case folded:
			for _, i := range subagents {
				if steps[i].call.Status != agent.ToolDone {
					items = append(items, feedItem{kind: feedUnfinished, steps: []int{i}})
				}
			}
		default:
			items = append(items, feedItem{kind: feedSubagents, steps: subagents})
		}
		subagents = nil
	}
	for i, s := range steps {
		if s.call != nil && s.call.Subagent {
			flushWork(false)
			subagents = append(subagents, i)
			continue
		}
		if s.call != nil && (s.call.Parent != "" || s.asking) {
			continue
		}
		flushSubagents()
		switch {
		case s.plan != nil:
			plan = &feedItem{kind: feedPlan, steps: []int{i}, compact: folded}
		case s.notice != nil:
			flushWork(false)
			if !folded || s.notice.Kind == agent.NoticeWarning || s.notice.Kind == agent.NoticeError {
				items = append(items, feedItem{kind: feedNotice, steps: []int{i}})
			}
		case s.permission != nil:
			flushWork(false)
			items = append(items, feedItem{kind: feedPermission, steps: []int{i}})
		case s.call != nil || s.thought:
			work = append(work, i)
		default:
			flushWork(false)
			if !folded && s.text != "" {
				items = append(items, feedItem{kind: feedMessage, steps: []int{i}})
			}
		}
	}
	flushWork(true)
	flushSubagents()
	if plan != nil {
		items = append([]feedItem{*plan}, items...)
	}
	return items
}

// workItems is what a run of calls and thoughts shows as: a group, a lone call
// on its own row, or, in a folded turn, just its failed calls.
func workItems(steps []agentStep, work []int, live, folded bool) []feedItem {
	if len(work) == 0 {
		return nil
	}
	if folded {
		var items []feedItem
		for _, i := range work {
			if call := steps[i].call; call != nil && call.Status == agent.ToolFailed {
				items = append(items, feedItem{kind: feedCall, steps: []int{i}})
			}
		}
		return items
	}
	group := newFeedGroup(steps, work)
	if len(work) == 1 && group.calls == 1 && !live {
		return []feedItem{{kind: feedCall, steps: work}}
	}
	group.live = live
	return []feedItem{{kind: feedWork, steps: work, group: group}}
}

// Clause buckets in the order their clauses are preferred.
const (
	bucketCommand = iota
	bucketEdit
	bucketDesignEdit
	bucketSystemEdit
	bucketRead
	bucketSearch
	bucketWeb
	bucketTool
	bucketNone // calls the summary only counts as "more"
	bucketCount
)

// designEditTools are Blueline tools that change a design or design system.
var designEditTools = map[string]bool{
	"execute": true, "create_design": true, "create_design_system": true, "update_design_system": true,
}

func callBucket(c *agent.Call) int {
	switch c.Kind {
	case agent.KindCommand:
		return bucketCommand
	case agent.KindEdit:
		return bucketEdit
	case agent.KindRead:
		return bucketRead
	case agent.KindSearch:
		return bucketSearch
	case agent.KindWeb:
		return bucketWeb
	case agent.KindMCP, agent.KindSkill:
		return bucketTool
	case agent.KindDesign:
		switch {
		case c.Tool() == "read_skill" || c.Tool() == "get_style":
			return bucketRead
		case !designEditTools[c.Tool()]:
			return bucketNone
		case docpath.IsLibrary(c.Detail):
			return bucketSystemEdit
		}
		return bucketDesignEdit
	}
	return bucketTool
}

// count is "1 file" or "3 files".
func count(n int, one, many string) string { return fmt.Sprintf("%d %s", n, plural(n, one, many)) }

// times is "once", "twice" or "5 times".
func times(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	}
	return fmt.Sprintf("%d times", n)
}

// callTargets are the distinct files the calls name, and how many calls name
// none.
func callTargets(calls []*agent.Call) (names []string, unnamed int) {
	for _, c := range calls {
		switch {
		case c.Detail == "":
			unnamed++
		case !slices.Contains(names, c.Detail):
			names = append(names, c.Detail)
		}
	}
	return names, unnamed
}

// joinList is "a", "a and b" or "a, b and c".
func joinList(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// editClause names the file or files the calls edit: "Home.ble 4 times",
// "a.go and b.go" or "3 files". unknown is what edits that name no file change.
func editClause(calls []*agent.Call, many, unknown string) (past, running string) {
	names, unnamed := callTargets(calls)
	n := len(calls)
	switch {
	case unnamed == 0 && len(names) == 1:
		past, running = names[0], names[0]
		if n > 1 {
			past += " " + times(n)
		}
	case unnamed == 0 && len(names) == 2:
		past = joinList(names)
		running = past
	case unnamed == 0:
		past = count(len(names), "file", many)
		running = past
	case unknown == "":
		past = count(n, "file", many)
		running = past
	default:
		past, running = unknown, unknown
		if n > 1 {
			past += " " + times(n)
		}
	}
	return past, running
}

// readClause names what the calls read: skills, the design system and files.
// Files are named when they are all that was read and there are at most two.
func readClause(calls []*agent.Call) string {
	var skills, files []*agent.Call
	system := false
	for _, c := range calls {
		switch {
		case c.Kind != agent.KindDesign:
			files = append(files, c)
		case c.Tool() == "read_skill":
			skills = append(skills, c)
		default:
			system = true
		}
	}
	var parts []string
	if names, unnamed := callTargets(skills); len(skills) > 0 {
		parts = append(parts, count(len(names)+unnamed, "skill", "skills"))
	}
	if names, unnamed := callTargets(files); len(files) > 0 {
		if len(skills) == 0 && !system && unnamed == 0 && len(names) <= 2 {
			return joinList(names)
		}
		parts = append(parts, count(len(names)+unnamed, "file", "files"))
	}
	if system {
		parts = append(parts, "the design system")
	}
	return joinList(parts)
}

// bucketClause is the phrase for the calls of one bucket.
func bucketClause(bucket int, calls []*agent.Call) feedClause {
	n := len(calls)
	clause := func(past, running, what, whatRunning string) feedClause {
		return feedClause{bucket: bucket, text: past + " " + what, running: running + " " + whatRunning, calls: n}
	}
	same := func(past, running, what string) feedClause { return clause(past, running, what, what) }
	switch bucket {
	case bucketCommand:
		return same("ran", "running", count(n, "command", "commands"))
	case bucketEdit:
		what, whatRunning := editClause(calls, "files", "")
		return clause("edited", "editing", what, whatRunning)
	case bucketDesignEdit:
		what, whatRunning := editClause(calls, "designs", "the design")
		return clause("edited", "editing", what, whatRunning)
	case bucketSystemEdit:
		what, whatRunning := editClause(calls, "design systems", "the design system")
		return clause("edited", "editing", what, whatRunning)
	case bucketRead:
		return same("read", "reading", readClause(calls))
	case bucketSearch:
		return clause("searched", "searching", "code"+repeated(n), "code")
	case bucketWeb:
		return clause("searched", "searching", "the web"+repeated(n), "the web")
	}
	return same("used", "using", count(n, "tool", "tools"))
}

// repeated is " twice" or " 5 times", and nothing for once.
func repeated(n int) string {
	if n < 2 {
		return ""
	}
	return " " + times(n)
}

// newFeedGroup summarises the calls among the steps in work.
func newFeedGroup(steps []agentStep, work []int) *feedGroup {
	group := &feedGroup{}
	var buckets [bucketCount][]*agent.Call
	latest := bucketNone
	for _, i := range work {
		if call := steps[i].call; call != nil {
			group.calls++
			group.failed = group.failed || call.Status == agent.ToolFailed
			bucket := callBucket(call)
			buckets[bucket] = append(buckets[bucket], call)
			if bucket != bucketNone {
				latest = bucket
			}
		}
	}
	for bucket, calls := range buckets[:bucketNone] {
		if len(calls) == 0 {
			continue
		}
		clause := bucketClause(bucket, calls)
		if len(group.clauses) < 2 {
			group.clauses = append(group.clauses, clause)
		}
		if bucket == latest {
			group.latest = clause
		}
	}
	return group
}

func capitalise(label string) string { return strings.ToUpper(label[:1]) + label[1:] }

// summary is a finished group's label and how many of its calls the label
// leaves out, shown as "+N more". With twoClauses false it keeps only the
// first clause, for a row too narrow for both.
func (g *feedGroup) summary(twoClauses bool) (label string, more int) {
	clauses := g.clauses
	if !twoClauses && len(clauses) > 1 {
		clauses = clauses[:1]
	}
	if len(clauses) == 0 {
		if g.calls == 0 {
			return "Thought", 0
		}
		return "Used " + count(g.calls, "tool", "tools"), 0
	}
	more = g.calls
	texts := make([]string, len(clauses))
	for i, c := range clauses {
		texts[i] = c.text
		more -= c.calls
	}
	return capitalise(strings.Join(texts, ", ")), more
}

// runningSummary is the label of the group the turn is working in: what it
// last turned to.
func (g *feedGroup) runningSummary() string {
	switch {
	case g.latest.running != "":
		return capitalise(g.latest.running)
	case g.calls == 0:
		return "Thinking"
	}
	return "Using " + count(g.calls, "tool", "tools")
}
