package agentchat

// The structure of an agent turn's activity feed: which steps stand alone and
// which collapse into a group summarised as "Ran 3 commands, read 4 files" or
// "Edited Home.ble 4 times".
// Drawing the items is left to the renderer.

import (
	"blueline/internal/agent"
	"blueline/internal/docpath"
	"blueline/internal/textfmt"
	"slices"
	"strings"
)

// FeedKind is what a feed item shows.
type FeedKind int

// The kinds of feed item.
const (
	FeedMessage    FeedKind = iota // something the agent said to the person
	FeedWork                       // a group of calls and thoughts, summarised
	FeedCall                       // one call on its own row
	FeedPlan                       // the turn's plan
	FeedNotice                     // a status line from the agent's runtime
	FeedPermission                 // a permission request the person answered
	FeedSubagents                  // the sub-agents the agent started
	FeedUnfinished                 // a sub-agent of a folded turn that did not finish
)

// FeedItem is one entry of the feed. Steps are indices into the turn's steps:
// one for every kind but FeedWork and FeedSubagents, which hold their group's
// steps (for FeedSubagents, only the sub-agent calls). A sub-agent's own calls
// are the steps whose Call.Parent is its call's ID.
type FeedItem struct {
	Kind    FeedKind
	Steps   []int
	Group   *FeedGroup // FeedWork only
	Compact bool       // FeedPlan: shown as its one-line form
}

// FeedGroup summarises the calls between two standalone items. Failed calls
// and thoughts stay inside it, and failed marks it for the person.
type FeedGroup struct {
	Live    bool // the turn is running and this group holds its latest activity
	Failed  bool
	Calls   int          // calls in the group
	Clauses []FeedClause // at most two, most telling first
	Latest  FeedClause   // of the most recent call a clause can name
}

// FeedClause is a phrase such as "ran 3 commands", its present form and the
// calls it covers.
type FeedClause struct {
	Bucket        int
	Text, Running string
	Calls         int
}

// Feed turns a turn's steps into feed items in order, leaving out a call
// that waits for the person to allow it. The plan comes
// first. Messages, notices, permission traces and sub-agents break the work
// between them into groups; the calls sub-agents make meanwhile do not. A
// running turn's last group is live when nothing follows it. A folded turn
// keeps only what the person should still see: the plan in its short form,
// failed calls, permission traces, sub-agents that did not finish and warnings
// or errors.
func Feed(steps []Step, running, folded bool) []FeedItem {
	folded = folded && !running
	var items []FeedItem
	var plan *FeedItem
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
				if steps[i].Call.Status != agent.ToolDone {
					items = append(items, FeedItem{Kind: FeedUnfinished, Steps: []int{i}})
				}
			}
		default:
			items = append(items, FeedItem{Kind: FeedSubagents, Steps: subagents})
		}
		subagents = nil
	}
	for i, s := range steps {
		if s.Call != nil && s.Call.Subagent {
			flushWork(false)
			subagents = append(subagents, i)
			continue
		}
		if s.Call != nil && (s.Call.Parent != "" || s.Asking) {
			continue
		}
		flushSubagents()
		switch {
		case s.Plan != nil:
			plan = &FeedItem{Kind: FeedPlan, Steps: []int{i}, Compact: folded}
		case s.Notice != nil:
			flushWork(false)
			if !folded || s.Notice.Kind == agent.NoticeWarning || s.Notice.Kind == agent.NoticeError {
				items = append(items, FeedItem{Kind: FeedNotice, Steps: []int{i}})
			}
		case s.Permission != nil:
			flushWork(false)
			items = append(items, FeedItem{Kind: FeedPermission, Steps: []int{i}})
		case s.Call != nil || s.Thought:
			work = append(work, i)
		default:
			flushWork(false)
			if !folded && s.Text != "" {
				items = append(items, FeedItem{Kind: FeedMessage, Steps: []int{i}})
			}
		}
	}
	flushWork(true)
	flushSubagents()
	if plan != nil {
		items = append([]FeedItem{*plan}, items...)
	}
	return items
}

// workItems is what a run of calls and thoughts shows as: a group, a lone call
// on its own row, or, in a folded turn, just its failed calls.
func workItems(steps []Step, work []int, live, folded bool) []FeedItem {
	if len(work) == 0 {
		return nil
	}
	if folded {
		var items []FeedItem
		for _, i := range work {
			if call := steps[i].Call; call != nil && call.Status == agent.ToolFailed {
				items = append(items, FeedItem{Kind: FeedCall, Steps: []int{i}})
			}
		}
		return items
	}
	group := newFeedGroup(steps, work)
	if len(work) == 1 && group.Calls == 1 && !live {
		return []FeedItem{{Kind: FeedCall, Steps: work}}
	}
	group.Live = live
	return []FeedItem{{Kind: FeedWork, Steps: work, Group: group}}
}

// Clause buckets, the kinds of call a clause names, in the order their clauses
// are preferred.
const (
	BucketCommand = iota
	BucketEdit
	BucketDesignEdit
	BucketSystemEdit
	BucketRead
	BucketSearch
	BucketWeb
	BucketTool
	bucketNone // calls the summary only counts as "more"
	bucketCount
)

// designEditTools are Blueline tools that change a design, design system or art
// file.
var designEditTools = map[string]bool{
	"execute": true, "create_design": true, "create_design_system": true, "update_design_system": true,
	"create_art": true, "import_svg": true, "place_art": true,
}

func callBucket(c *agent.Call) int {
	switch c.Kind {
	case agent.KindCommand:
		return BucketCommand
	case agent.KindEdit:
		return BucketEdit
	case agent.KindRead:
		return BucketRead
	case agent.KindSearch:
		return BucketSearch
	case agent.KindWeb, agent.KindFetch:
		return BucketWeb
	case agent.KindMCP, agent.KindSkill:
		return BucketTool
	case agent.KindDesign:
		switch {
		case c.Tool() == "read_skill" || c.Tool() == "get_style":
			return BucketRead
		case !designEditTools[c.Tool()]:
			return bucketNone
		case docpath.IsLibrary(c.Detail):
			return BucketSystemEdit
		}
		return BucketDesignEdit
	}
	return BucketTool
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

// editClause names the file or files the calls edit: "Home.ble 4 times",
// "a.go and b.go" or "3 files". unknown is what edits that name no file change.
func editClause(calls []*agent.Call, many, unknown string) (past, running string) {
	names, unnamed := callTargets(calls)
	n := len(calls)
	switch {
	case unnamed == 0 && len(names) == 1:
		past, running = names[0], names[0]
		if n > 1 {
			past += " " + textfmt.Times(n)
		}
	case unnamed == 0 && len(names) == 2:
		past = textfmt.List(names)
		running = past
	case unnamed == 0:
		past = textfmt.Count(len(names), "file", many)
		running = past
	case unknown == "":
		past = textfmt.Count(n, "file", many)
		running = past
	default:
		past, running = unknown, unknown
		if n > 1 {
			past += " " + textfmt.Times(n)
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
		parts = append(parts, textfmt.Count(len(names)+unnamed, "skill", "skills"))
	}
	if names, unnamed := callTargets(files); len(files) > 0 {
		if len(skills) == 0 && !system && unnamed == 0 && len(names) <= 2 {
			return textfmt.List(names)
		}
		parts = append(parts, textfmt.Count(len(names)+unnamed, "file", "files"))
	}
	if system {
		parts = append(parts, "the design system")
	}
	return textfmt.List(parts)
}

func bucketClause(bucket int, calls []*agent.Call) FeedClause {
	n := len(calls)
	clause := func(past, running, what, whatRunning string) FeedClause {
		return FeedClause{Bucket: bucket, Text: past + " " + what, Running: running + " " + whatRunning, Calls: n}
	}
	same := func(past, running, what string) FeedClause { return clause(past, running, what, what) }
	switch bucket {
	case BucketCommand:
		return same("ran", "running", textfmt.Count(n, "command", "commands"))
	case BucketEdit:
		what, whatRunning := editClause(calls, "files", "")
		return clause("edited", "editing", what, whatRunning)
	case BucketDesignEdit:
		what, whatRunning := editClause(calls, "designs", "the design")
		return clause("edited", "editing", what, whatRunning)
	case BucketSystemEdit:
		what, whatRunning := editClause(calls, "design systems", "the design system")
		return clause("edited", "editing", what, whatRunning)
	case BucketRead:
		return same("read", "reading", readClause(calls))
	case BucketSearch:
		return clause("searched", "searching", "code"+repeated(n), "code")
	case BucketWeb:
		return clause("searched", "searching", "the web"+repeated(n), "the web")
	}
	return same("used", "using", textfmt.Count(n, "tool", "tools"))
}

// repeated is " twice" or " 5 times", and nothing for once.
func repeated(n int) string {
	if n < 2 {
		return ""
	}
	return " " + textfmt.Times(n)
}

// newFeedGroup summarises the calls among the steps in work.
func newFeedGroup(steps []Step, work []int) *FeedGroup {
	group := &FeedGroup{}
	var buckets [bucketCount][]*agent.Call
	latest := bucketNone
	for _, i := range work {
		if call := steps[i].Call; call != nil {
			group.Calls++
			group.Failed = group.Failed || call.Status == agent.ToolFailed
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
		if len(group.Clauses) < 2 {
			group.Clauses = append(group.Clauses, clause)
		}
		if bucket == latest {
			group.Latest = clause
		}
	}
	return group
}

// Summary is a finished group's label and how many of its calls the label
// leaves out, shown as "+N more". With twoClauses false it keeps only the
// first clause, for a row too narrow for both.
func (g *FeedGroup) Summary(twoClauses bool) (label string, more int) {
	clauses := g.Clauses
	if !twoClauses && len(clauses) > 1 {
		clauses = clauses[:1]
	}
	if len(clauses) == 0 {
		if g.Calls == 0 {
			return "Thought", 0
		}
		return "Used " + textfmt.Count(g.Calls, "tool", "tools"), 0
	}
	more = g.Calls
	texts := make([]string, len(clauses))
	for i, c := range clauses {
		texts[i] = c.Text
		more -= c.Calls
	}
	return textfmt.Capitalise(strings.Join(texts, ", ")), more
}

// RunningSummary is the label of the group the turn is working in: what it
// last turned to.
func (g *FeedGroup) RunningSummary() string {
	switch {
	case g.Latest.Running != "":
		return textfmt.Capitalise(g.Latest.Running)
	case g.Calls == 0:
		return "Thinking"
	}
	return "Using " + textfmt.Count(g.Calls, "tool", "tools")
}
