package editor

// The structure of an agent turn's activity feed: which steps stand alone and
// which collapse into a group summarised as "Ran 3 commands, read 4 files".
// Drawing the items is left to the renderer.

import (
	"blueline/internal/agent"
	"fmt"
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
)

// feedItem is one entry of the feed. steps are indices into the turn's steps:
// one for every kind but feedWork and feedSubagents, which hold their group's
// steps (for feedSubagents, only the sub-agent calls; their own calls are
// found with subagentCalls).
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
}

// feedClause is a phrase such as "ran 3 commands" and the calls it covers.
type feedClause struct {
	text  string
	calls int
}

// folded reports whether the turn's steps are collapsed to its "Worked for"
// line. A turn that was stopped or failed stays itemised.
func (m *agentMessage) folded() bool { return !m.open && m.ended == "" }

// agentFeed turns a turn's steps into feed items in order. The plan comes
// first. Messages, notices, permission traces and sub-agents break the work
// between them into groups. A running turn's last group is live when nothing
// follows it. A folded turn keeps only what the person should still see: the
// plan in its short form, failed calls, permission traces, sub-agents and
// warnings or errors.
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
		if len(subagents) > 0 {
			items = append(items, feedItem{kind: feedSubagents, steps: subagents})
			subagents = nil
		}
	}
	for i, s := range steps {
		if inSubagentRun(s) {
			flushWork(false)
			if s.call.Subagent {
				subagents = append(subagents, i)
			}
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
	group := &feedGroup{live: live}
	for _, i := range work {
		if call := steps[i].call; call != nil {
			group.calls++
			group.failed = group.failed || call.Status == agent.ToolFailed
		}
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
	if len(work) == 1 && group.calls == 1 && !live {
		return []feedItem{{kind: feedCall, steps: work}}
	}
	group.clauses = feedClauses(steps, work)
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
		case !designEditTools[c.Tool()]:
			return bucketNone
		case strings.HasSuffix(c.Detail, ".lib.ble"):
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

func bucketPhrase(bucket, n int) string {
	switch bucket {
	case bucketCommand:
		return "ran " + count(n, "command", "commands")
	case bucketEdit:
		return "edited " + count(n, "file", "files")
	case bucketDesignEdit:
		return "edited the design " + times(n)
	case bucketSystemEdit:
		return "edited the design system " + times(n)
	case bucketRead:
		return "read " + count(n, "file", "files")
	case bucketSearch:
		return "searched code " + times(n)
	case bucketWeb:
		return "searched the web " + times(n)
	}
	return "used " + count(n, "tool", "tools")
}

// feedClauses are the two most telling clauses of the calls in work. Clauses
// are past tense whether or not a call is still running: the live group shows
// the running call separately.
func feedClauses(steps []agentStep, work []int) []feedClause {
	var counts [bucketCount]int
	for _, i := range work {
		if call := steps[i].call; call != nil {
			counts[callBucket(call)]++
		}
	}
	var clauses []feedClause
	for bucket, n := range counts[:bucketNone] {
		if n > 0 && len(clauses) < 2 {
			clauses = append(clauses, feedClause{bucketPhrase(bucket, n), n})
		}
	}
	return clauses
}

// summary is the group's label and how many of its calls the label leaves
// out, shown as "+N more". With twoClauses false it keeps only the first
// clause, for a row too narrow for both.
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
	label = strings.Join(texts, ", ")
	return strings.ToUpper(label[:1]) + label[1:], more
}
