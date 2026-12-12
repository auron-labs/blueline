package editor

import (
	"blueline/internal/agent"
	"blueline/internal/toolhost"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// HarnessAgentSidebar builds the left sidebar on its Agent tab in one state:
// "new" (empty conversation), "running" (tool activity), "thinking" (a thought
// arriving), "failed" (a failed tool call), "finished" (a finished turn that
// changed designs), "permission" (a question with others waiting), "history"
// (saved conversations of several ages), "subagents" (three sub-agents
// working beside the agent's own edits), "subagent-permission" (one
// waiting for an OK), "subagents-done" (a finished turn with one failed
// sub-agent), "feed-thinking" (a thought arriving), "feed-live" (a group with
// its latest step), "feed-code" and "feed-design" (a live group opened on code
// and design tools), "feed-output", "feed-diff" and "feed-args" (rows opened
// on command output, a file change, and a tool's input and result),
// "feed-failed" (an opened thought and failed call), "feed-plan-done" (an opened
// turn with its finished plan), "feed-plan-collapsed" (plans in their one-line
// form), "feed-notices" (notices, an answered request and a live question),
// "feed-folded" and "feed-opened" (a finished turn folded and opened),
// "feed-ended" (a stopped turn and a failed turn), "permission-done" (answered
// requests), "permission-back" and "subagents-back" (a request or working
// sub-agents under a transcript to scroll back through, for the live bar), "usage"
// and "usage-tokens"
// (the usage popover open, for an agent that reports cost and context, and for
// one that reports tokens only), "levels" (model menu open, the agent
// reports reasoning levels) or "models" (model menu open, models only). The /
// menu states are "skills" (every row, two layers selected), "skills-filtered",
// "skills-none" (nothing matches) and "skills-added" (the pointer on an added
// skill).
func HarnessAgentSidebar(state string) func(string) (func(), func(), error) {
	return func(fixtures string) (func(), func(), error) {
		a, cleanup, err := newHarnessAgentPanel(fixtures)
		if err != nil {
			return nil, nil, err
		}
		p := a.panel()
		harnessAgentOptions(p)
		now := time.Now()
		conversation := func(id, title string, age time.Duration) *agentConversation {
			return &agentConversation{id: id, created: now.Add(-age), updated: now.Add(-age), messages: []agentMessage{{Role: "You", Text: title}, {Role: "Agent", Text: "Done."}}}
		}
		current := conversation("current", "Add a settings page", time.Minute)
		current.messages = []agentMessage{{Role: "You", Text: "Add a settings page to Project.ble"}}
		p.conversations, p.selected = []*agentConversation{current}, "current"
		switch state {
		case "new":
			current.messages = nil
		case "running":
			current.messages[0].Text = "Add a settings window to the project"
			p.running = true
			p.live = []agentStep{
				{thought: true, text: "The project has a Sidebar component to reuse.", took: 6 * time.Second},
				{text: "Sure. I'll lay out the window with a sidebar of sections and a form, using the Blueline tokens."},
				{call: &agent.Call{ID: "1", Name: "mcp__blueline__read_skill", Kind: agent.KindDesign, Detail: "execute.md", Status: agent.ToolDone}},
				{call: &agent.Call{ID: "2", Name: "mcp__blueline__get_style", Detail: "Settings.ble", Status: agent.ToolDone}},
				{call: &agent.Call{ID: "3", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add settings window", Detail: "Settings.ble", Status: agent.ToolRunning}},
			}
		case "thinking":
			current.messages[0].Text = "Add a settings window to the project"
			p.running = true
			p.live = []agentStep{{thought: true, thinking: true, started: now, text: "The project already has a Sidebar component in Project.ble, so the settings window can reuse it for the section list. The form needs labelled fields, and Blueline has no text field component yet, so I'll check get_style before building one."}}
		case "failed":
			current.messages[0].Text = "Add a profile screen with the account details"
			p.running = true
			p.live = []agentStep{
				{thought: true, text: "Start from the craft guide.", took: 4 * time.Second},
				{call: &agent.Call{ID: "1", Name: "mcp__blueline__read_skill", Kind: agent.KindDesign, Detail: "craft.md", Status: agent.ToolDone}},
				{call: &agent.Call{ID: "2", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add profile screen", Detail: "Profile.ble", Status: agent.ToolFailed, Error: "Unknown token $Blueline:color.surface.card. Nothing was changed."}},
				{text: "Blueline has no card surface token, so I'll use color.surface.panel and try again."},
				{call: &agent.Call{ID: "3", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add profile screen", Detail: "Profile.ble", Status: agent.ToolRunning}},
			}
		case "finished":
			current.messages = []agentMessage{
				{Role: "You", Text: "Add a settings window and a profile screen"},
				{
					Role: "Agent", Text: "Added Settings.ble with the sections and form, and Profile.ble with the account details.", took: 72 * time.Second,
					Steps:   []agentStep{{call: &agent.Call{ID: "1", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add settings window", Detail: "Settings.ble", Status: agent.ToolDone}}},
					Changed: []toolhost.Change{{Path: "/project/.blueline/Settings.ble", Screens: []string{"window"}}, {Path: "/project/.blueline/Profile.ble", Screens: []string{"account", "security"}}},
				},
			}
		case "permission":
			p.running = true
			p.live = harnessAgentSteps(true)[:2]
			request := agent.Permission{Title: "Delete design", Kind: "delete", Detail: "~/Code/blueline/.blueline/Untitled.ble", ForTurn: true}
			for range 3 {
				p.pending = append(p.pending, newAgentPermission(request, turnAllowance{}))
			}
		case "subagents", "subagent-permission", "subagents-done":
			harnessSubagents(p, current, state, now)
		case "permission-done", "permission-back", "subagents-back":
			harnessPermissions(p, current, state, now)
		case "feed-thinking", "feed-live", "feed-code", "feed-design", "feed-output", "feed-diff", "feed-args", "feed-failed":
			harnessFeed(p, current, state, now)
		case "feed-plan-done", "feed-plan-collapsed", "feed-notices", "feed-folded", "feed-opened", "feed-ended", "usage", "usage-tokens":
			harnessFeedItems(p, current, state, now)
		case "skills", "skills-filtered", "skills-none", "skills-added":
			current.messages = nil
			cleanup = harnessSkillMenu(a, state, cleanup)
		case "history":
			p.conversations = append(p.conversations,
				conversation("a", "Fix the switch project menu", 12*time.Minute),
				conversation("b", "Design the model menu", 3*time.Hour),
				conversation("c", "Build the design system from code", 48*time.Hour),
				conversation("d", "Home dashboard", 7*24*time.Hour),
			)
			p.historyOpen = true
		case "levels":
			p.modelOpen, p.modelFocus, p.modelCursor = true, true, -1
		case "models":
			p.options.Efforts = agent.Efforts{}
			p.options.DefaultModel = "haiku"
			p.modelOpen, p.modelFocus, p.modelCursor = true, true, -1
		}
		if p.running {
			p.started = now.Add(-harnessElapsed)
			harnessTime(p.live, p.started)
		}
		for _, message := range p.conversation().messages {
			harnessTime(message.Steps, now.Add(-harnessElapsed))
		}
		view := inWindow(func() {
			ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.sidebar() })
		})
		return view, cleanup, nil
	}
}

// harnessSkillMenu opens the / menu, with a skill the person added. It returns
// the cleanup that also puts the preferences back.
func harnessSkillMenu(a *editorApp, state string, cleanup func()) func() {
	p := a.panel()
	added, home := appPrefs.Skills, os.Getenv("HOME")
	appPrefs.Skills = []string{filepath.Join(home, "skills", "brand-voice", "SKILL.md")}
	p.prompt = "/"
	switch state {
	case "skills":
		if roots := a.cv.layout().Roots; len(roots) > 0 && len(roots[0].Children) > 1 {
			a.cv.Sel = []string{roots[0].Children[0].Path(), roots[0].Children[1].Path()}
		}
		p.skillIndex = len(a.availableSkills(""))
	case "skills-filtered":
		p.prompt = "/de"
	case "skills-none":
		p.prompt = "/brandvoice"
	case "skills-added":
		skills := a.availableSkills("")
		p.skillIndex = len(skills) - 1
		p.skillHover = "skill-" + skills[p.skillIndex].id()
	}
	p.skillShownQuery, _ = p.slashQuery()
	return func() {
		appPrefs.Skills = added
		cleanup()
	}
}

// harnessElapsed is how long a harness turn has been running.
const harnessElapsed = 4*time.Minute + 12*time.Second

// harnessTime times the steps that have no times of their own as one after
// another from start.
func harnessTime(steps []agentStep, start time.Time) {
	for i := range steps {
		if step := &steps[i]; (step.call != nil || step.thought) && step.started.IsZero() {
			step.started = start.Add(time.Duration(i) * 7 * time.Second)
			if step.call != nil && step.call.Status != agent.ToolRunning {
				step.took = 6 * time.Second
			}
		}
	}
}

// harnessAgentOptions gives the panel the Claude Agent provider with its
// models and reasoning levels.
func harnessAgentOptions(p *agentPanel) {
	p.providers = []agent.Provider{{Name: "Claude Agent ACP"}}
	p.provider, p.optionsFor = "Claude Agent ACP", "Claude Agent ACP"
	models := []agent.Choice{
		{ID: "opus", Name: "Opus 5.5", Group: "Anthropic"},
		{ID: "sonnet", Name: "Sonnet 5.5", Group: "Anthropic"},
		{ID: "haiku", Name: "Haiku 5.5", Group: "Anthropic"},
		{ID: "gpt-sol", Name: "GPT-6.1 Sol", Group: "OpenAI"},
		{ID: "gpt-astra", Name: "GPT-6 Astra", Group: "OpenAI"},
		{ID: "o4-mini", Name: "o4-mini", Group: "OpenAI"},
	}
	p.options = agent.Options{Models: models, DefaultModel: "sonnet", Efforts: agent.Efforts{
		Choices: []agent.Choice{{ID: "low", Name: "Low"}, {ID: "medium", Name: "Medium"}, {ID: "high", Name: "High"}, {ID: "xhigh", Name: "Extra high"}},
	}}
}

// harnessSubagents seeds the panel with a turn that gave each onboarding screen
// to its own sub-agent.
func harnessSubagents(p *agentPanel, current *agentConversation, state string, now time.Time) {
	current.messages[0].Text = "Design the onboarding screens"
	// inside makes the calls a sub-agent has made; the last one is its latest step.
	inside := func(parent string, labels ...string) []agentStep {
		steps := make([]agentStep, len(labels))
		for i, label := range labels {
			steps[i] = agentStep{call: &agent.Call{ID: fmt.Sprintf("%s-%d", parent, i), Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: label, Parent: parent, Status: agent.ToolDone}}
		}
		if state != "subagents-done" {
			steps[len(steps)-1].call.Status = agent.ToolRunning
		}
		return steps
	}
	started := func(took time.Duration) time.Time { return now.Add(-took) }
	welcome := agentStep{started: started(62 * time.Second), took: 62 * time.Second, call: &agent.Call{ID: "t1", Name: "Task", Subagent: true, Description: "Welcome screen", Status: agent.ToolDone}}
	permissions := agentStep{started: started(48 * time.Second), call: &agent.Call{
		ID: "t2", Name: "Task", Subagent: true, Description: "Permissions screen", Status: agent.ToolRunning,
		Prompt: "Build the permissions screen in Onboarding 2.ble: camera and notifications, each with Allow and Not now.",
	}}
	first := agentStep{started: started(31 * time.Second), call: &agent.Call{ID: "t3", Name: "Task", Subagent: true, Description: "First project screen", Status: agent.ToolRunning}}
	steps := make([]agentStep, 0, 16)
	steps = append(steps,
		agentStep{text: "I'll give each screen to its own sub-agent so they build in parallel, then review them together."},
		agentStep{call: &agent.Call{ID: "1", Name: "mcp__blueline__read_skill", Kind: agent.KindDesign, Detail: "craft.md", Status: agent.ToolDone}},
		welcome, permissions, first)
	steps = append(steps, inside("t1", "Add hero", "Add value props", "Add Get started button")...)
	steps = append(steps, inside("t2", "Read the design skill", "Read the design system", "Add notifications card", "Add camera permission card")...)
	steps = append(steps, inside("t3", "Check the layout in a screenshot")...)
	if state != "subagents-done" {
		edit := func(id, label string, status agent.Status) agentStep {
			return agentStep{call: &agent.Call{ID: id, Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: label, Detail: "Onboarding.ble", Status: status}}
		}
		steps = append(steps,
			agentStep{text: "While they run, I'm lining up the screens on one board."},
			edit("m1", "Order the onboarding screens", agent.ToolDone),
			edit("m2", "Label each screen", agent.ToolRunning))
	}
	for i := range steps {
		if c := steps[i].call; c != nil && c.Parent == "t1" {
			c.Status = agent.ToolDone
		}
	}
	p.running = true
	p.live = steps
	switch state {
	case "subagent-permission":
		p.pending = []*agentPermission{newAgentPermission(agent.Permission{Title: "Edit a file", Kind: "edit", Detail: ".blueline/Blueline.lib.ble", Parent: "t2", ForTurn: true}, turnAllowance{})}
	case "subagents-done":
		p.running, p.live = false, nil
		for _, i := range []int{3, 4} {
			steps[i].call.Status, steps[i].took = agent.ToolDone, 80*time.Second
		}
		steps[4].call.Status, steps[4].call.Error, steps[4].took = agent.ToolFailed, "Couldn't save: file is open elsewhere", 44*time.Second
		current.messages = append(current.messages, agentMessage{
			Role: "Agent", took: 134 * time.Second, at: now, Steps: steps,
			Text: "Built the welcome and permissions screens in Onboarding 1 and 2. The first-project screen wasn't saved because Onboarding 3.ble is open in another window.",
		})
	}
}

// harnessPermissions seeds the panel with a turn that asked for permission:
// its answered requests, or one still running under enough of a transcript to
// scroll back through.
func harnessPermissions(p *agentPanel, current *agentConversation, state string, now time.Time) {
	history := strings.Repeat("History now opens a popover under its button: versions grouped by day on the left, the selected one's preview on the right.\n\n", 5)
	earlier := []agentMessage{{Role: "You", Text: "Design a versions popover"}, {Role: "Agent", Text: history, at: now}}
	if state == "subagents-back" {
		harnessSubagents(p, current, "subagent-permission", now)
		current.messages = append(earlier, current.messages...)
		return
	}
	if state == "permission-back" {
		current.messages = append(earlier, current.messages...)
	}
	current.messages[len(current.messages)-1].Text = "Hook the History button up to the new versions popover, then run the editor tests."
	p.running = true
	p.live = []agentStep{
		{call: &agent.Call{ID: "1", Name: "Read", Kind: agent.KindRead, Detail: "versions.go", Status: agent.ToolDone}},
		{text: "The popover now opens under the History button and groups versions by day. I want to run the editor tests before I call it done."},
	}
	command := agent.Permission{Title: "Run a command", Kind: "execute", Detail: "go test ./internal/editor/...", ForTurn: true}
	if state == "permission-back" {
		p.pending = []*agentPermission{newAgentPermission(command, turnAllowance{})}
		return
	}
	answered := func(decision agent.Decision, detail string, took time.Duration) agentStep {
		return agentStep{permission: &agentPermissionTrace{Title: command.Title, Detail: detail, Decision: decision, Took: took}}
	}
	p.live = append(p.live,
		answered(agent.Deny, ".blueline/Blueline.lib.ble", 91*time.Second),
		answered(agent.AllowTurn, "gofmt -l .", 4*time.Second),
		answered(agent.AllowOnce, command.Detail, 14*time.Second),
		agentStep{call: &agent.Call{ID: "2", Name: "Bash", Kind: agent.KindCommand, Detail: command.Detail, Status: agent.ToolRunning}})
}

// harnessFeed seeds the panel with a running turn whose activity feed shows
// one of the feed states.
func harnessFeed(p *agentPanel, current *agentConversation, state string, now time.Time) {
	done, running, failed := agent.ToolDone, agent.ToolRunning, agent.ToolFailed
	design := func(tool, label, detail string, status agent.Status) agentStep {
		return agentStep{call: &agent.Call{ID: tool + detail, Name: "mcp__blueline__" + tool, Kind: agent.KindDesign, Description: label, Detail: detail, Status: status}}
	}
	code := func(name string, kind agent.Kind, detail string, status agent.Status) agentStep {
		return agentStep{call: &agent.Call{ID: name + detail, Name: name, Kind: kind, Detail: detail, Status: status}}
	}
	say := func(text string) agentStep { return agentStep{text: text} }
	p.running = true
	switch state {
	case "feed-thinking":
		current.messages[0].Text = "Add a settings page to Project.ble"
		p.live = []agentStep{{thought: true, thinking: true, started: now, text: "The settings page should match the sections the app really has. internal/settings defines General, Agent, Appearance and Shortcuts, so I'll use those as the sidebar and start with General selected. The form fields should use the Blueline input components and the body text style."}}
	case "feed-live":
		current.messages[0].Text = "Build a design system from the code"
		p.live = []agentStep{
			code("Bash", agent.KindCommand, "ls frontend/src", done),
			code("Bash", agent.KindCommand, "wc -l frontend/src/*.css", done),
			code("Read", agent.KindRead, "frontend/src/theme.css", done),
			code("Read", agent.KindRead, "frontend/src/type.css", done),
			code("Read", agent.KindRead, "frontend/tailwind.config.js", done),
			code("Read", agent.KindRead, "frontend/src/App.tsx", done),
			say("The frontend uses 24 colours on three surfaces and one type scale. Building the tokens now."),
			design("update_design_system", "", "Blueline.lib.ble", done),
			design("update_design_system", "", "Blueline.lib.ble", done),
			code("Bash", agent.KindCommand, `rg -c "rounded-" frontend/src`, running),
		}
	case "feed-code":
		current.messages[0].Text = "Add a settings page to Project.ble"
		p.live = []agentStep{
			{thought: true, text: "Look at what the settings package already exposes.", took: 4 * time.Second},
			code("Read", agent.KindRead, "internal/settings/settings.go", done),
			code("Grep", agent.KindSearch, "type Settings struct", done),
			code("Bash", agent.KindCommand, "go test ./internal/settings/...", done),
			{call: &agent.Call{ID: "e1", Name: "Edit", Kind: agent.KindEdit, Detail: "settings.go", Status: done, Added: 12, Removed: 3}},
			{call: &agent.Call{ID: "e2", Name: "Write", Kind: agent.KindEdit, Detail: "settings_page.go", Status: done, Added: 38}},
			code("WebSearch", agent.KindWeb, "settings window size", done),
			code("WebFetch", agent.KindWeb, "developer.apple.com", done),
			{call: &agent.Call{ID: "f1", Name: "Bash", Kind: agent.KindCommand, Detail: "go vet ./...", Status: failed, Error: "page.go:31:2: unreachable code"}},
			code("Bash", agent.KindCommand, "go build ./...", running),
		}
		p.live[0].groupOpen = true
	case "feed-design":
		current.messages[0].Text = "Add a settings page to Project.ble"
		p.live = []agentStep{
			design("read_skill", "Read the design skill", "execute.md", done),
			design("get_style", "Read the design system", "Blueline", done),
			design("execute", "Add settings sections", "Project.ble", done),
			design("execute", "Edit design", "Project.ble", done),
			design("get_screenshot", "Take screenshot", "Settings", done),
			design("check_design", "Check design", "Project.ble", done),
			{call: &agent.Call{ID: "m1", Name: "mcp__github__search_issues", Kind: agent.KindMCP, Server: "github", Detail: "settings", Status: done}},
			code("Skill", agent.KindSkill, "design-review", done),
			{call: &agent.Call{ID: "o1", Name: "lsp_hover", Detail: "lsp_hover", Status: done}},
			design("save", "Save", "Project.ble", done),
			design("get_screenshot", "Take screenshot", "Settings", running),
		}
		p.live[0].groupOpen = true
	case "feed-output":
		current.messages[0].Text = "Show token usage on finished turns"
		exit := 1
		p.live = []agentStep{
			{call: &agent.Call{
				ID: "c1", Name: "Bash", Kind: agent.KindCommand, Detail: `rg -n "TurnDone" internal/agent`, Status: done,
				Output: "agent.go:96:  a.emit(TurnDone{})\nfeed.go:41:  case TurnDone:\nfeed_test.go:12:  TurnDone{},\n" + strings.Repeat("feed_test.go:30:  TurnDone{},\n", 42),
			}, toggled: true},
			{call: &agent.Call{
				ID: "c2", Name: "Bash", Kind: agent.KindCommand, Detail: "go test ./internal/agent/...", Status: failed, ExitCode: &exit,
				Output: "--- FAIL: TestFeedGroups (0.00s)\n    feed_test.go:48: got 3, want 2\nFAIL  blueline/internal/agent\n" + strings.Repeat("FAIL\n", 6),
			}},
			say("The grouping test expects the old event order. Fixing it before adding usage."),
			{call: &agent.Call{ID: "e1", Name: "Edit", Kind: agent.KindEdit, Detail: "feed.go", Status: done, Added: 4, Removed: 1}},
			code("Bash", agent.KindCommand, "go test ./internal/agent/...", running),
		}
		p.live[0].groupOpen = true
	case "feed-diff":
		current.messages[0].Text = "Show token usage on finished turns"
		diff := "@@ -88,7 +88,16 @@\n   usage := turn.Usage()\n- a.emit(TurnDone{})\n+ a.emit(TurnDone{\n+   Tokens: usage.Total(),\n+   Cost:   usage.Cost,\n+ })\n" + strings.Repeat("+ // more\n", 9)
		p.live = []agentStep{
			say("I'll add the usage to the turn's end event, then show it in the footer."),
			code("Read", agent.KindRead, "internal/agent/agent.go", done),
			{call: &agent.Call{ID: "e1", Name: "Edit", Kind: agent.KindEdit, Detail: "agent.go", Status: done, Added: 12, Removed: 3, Diff: diff}, toggled: true},
			{call: &agent.Call{ID: "e2", Name: "Write", Kind: agent.KindEdit, Detail: "usage.go", Status: done, Added: 38}},
			{call: &agent.Call{ID: "e3", Name: "Edit", Kind: agent.KindEdit, Detail: "feed.go", Status: done, Added: 4, Removed: 1, Diff: "+ x"}},
			code("Bash", agent.KindCommand, "go test ./internal/agent/...", running),
		}
		p.live[1].groupOpen = true
	case "feed-args":
		current.messages[0].Text = "Add a settings page to Project.ble"
		p.live = []agentStep{
			{call: &agent.Call{
				ID: "d1", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add settings sections", Detail: "Project.ble", Status: done,
				Input: "file: Project.ble\ndescription: Add settings sections\ncode: 38 lines", Output: "Created 14 layers in Settings / General",
			}, toggled: true},
			{call: &agent.Call{
				ID: "m1", Name: "mcp__github__search_issues", Kind: agent.KindMCP, Server: "github", Detail: "settings", Status: done,
				Input: "repo: blueline\nquery: settings page", Output: "#142 Settings window\n#157 Remember panel widths\n#163 Shortcut editor",
			}, toggled: true},
			say("Created the sections and found three related issues."),
		}
		p.live[0].groupOpen = true
	case "feed-failed":
		current.messages[0].Text = "Add a settings page to Project.ble"
		p.live = []agentStep{
			{thought: true, text: "General has four fields and the others have two or three, so one form column at 480px works for every section.", took: 6 * time.Second, toggled: true},
			design("execute", "Add settings sections", "Project.ble", done),
			{call: &agent.Call{ID: "s1", Name: "mcp__blueline__save", Kind: agent.KindDesign, Description: "Save", Detail: "Project.ble", Status: failed, Error: "Project.ble has unsaved changes in another window."}},
			design("get_screenshot", "Take screenshot", "Settings", done),
			say("Project.ble has unsaved changes in another window. Save or close it there and I'll save again."),
		}
		p.live[0].groupOpen = true
	}
}

// harnessFeedItems seeds the panel with turns that show the plan, notices,
// answered permission requests and the ways a turn ends.
func harnessFeedItems(p *agentPanel, current *agentConversation, state string, now time.Time) {
	done, running, failed := agent.ToolDone, agent.ToolRunning, agent.ToolFailed
	design := func(tool, label, detail string, status agent.Status) agentStep {
		return agentStep{call: &agent.Call{ID: tool + detail + label, Name: "mcp__blueline__" + tool, Kind: agent.KindDesign, Description: label, Detail: detail, Status: status}}
	}
	read := func(detail string) agentStep {
		return agentStep{call: &agent.Call{ID: "read" + detail, Name: "Read", Kind: agent.KindRead, Detail: detail, Status: done}}
	}
	plan := func(statuses ...agent.PlanStatus) agentStep {
		names := []string{"Collect colours and type from the code", "Build tokens and text styles", "Build buttons, inputs and menus", "Check against the editor screens", "Save the system"}
		entries := make([]agent.PlanEntry, len(statuses))
		for i, status := range statuses {
			entries[i] = agent.PlanEntry{Content: names[i], Status: status}
		}
		return agentStep{plan: entries}
	}
	const pending, active, complete = agent.PlanPending, agent.PlanActive, agent.PlanDone
	trace := func(decision agent.Decision) agentStep {
		return agentStep{permission: &agentPermissionTrace{Title: "Delete design", Detail: "Untitled.ble", Decision: decision}}
	}
	settings := []agentStep{
		plan(complete, complete, complete, complete, complete),
		read("settings.go"), read("prefs.go"), read("window.go"),
		{text: "Four sections: General, Agent, Appearance and Shortcuts. Building the page now."},
		design("execute", "Add settings page", "Project.ble", done), design("execute", "Edit design", "Project.ble", done), design("execute", "Edit design", "Project.ble", failed),
		design("save", "Save", "Project.ble", failed),
		trace(agent.AllowOnce),
	}
	settings[8].call.Error = "Project.ble has unsaved changes in another window."
	settings[7].call.Error = "Unknown token $Blueline:color.surface.card."
	finished := agentMessage{
		Role: "Agent", Text: "Added the Settings page to Project.ble.", Steps: settings, took: 134 * time.Second, at: now, Changed: []toolhost.Change{{Path: "/project/.blueline/Project.ble", Screens: []string{"settings"}}},
		usage: agent.Usage{InputTokens: 33_000, OutputTokens: 8_200, ContextUsed: 76_400, ContextSize: 200_000, Cost: 0.31, Currency: "USD"},
	}
	switch state {
	case "feed-plan-done":
		current.messages[0].Text = "Build a design system from the code"
		finished.Text, finished.took, finished.open = "Built App.lib.ble with 24 colour tokens, a 7-step type scale and 11 components.", 400*time.Second, true
		finished.Steps = []agentStep{
			plan(complete, complete, complete, complete, complete),
			read("theme.css"), read("type.css"), read("App.tsx"), read("tailwind.config.js"),
			design("update_design_system", "", "App.lib.ble", done), design("update_design_system", "", "App.lib.ble", done),
		}
		finished.Changed = nil
		current.messages = append(current.messages, finished)
	case "feed-plan-collapsed":
		current.messages[0].Text = "Build a design system from the code"
		first := finished
		first.Text, first.took, first.Steps, first.Changed = "Built App.lib.ble with 24 colour tokens, a 7-step type scale and 11 components.", 400*time.Second, []agentStep{
			plan(complete, complete, complete, complete, complete), read("theme.css"), design("update_design_system", "", "App.lib.ble", done),
		}, nil
		current.messages = append(current.messages, first, agentMessage{Role: "You", Text: "Add dark mode to the system", at: now})
		p.running = true
		p.live = []agentStep{
			{plan: []agent.PlanEntry{{Content: "Read the design system", Status: complete}, {Content: "Pick dark values", Status: active}, {Content: "Bind the tokens", Status: pending}, {Content: "Check the screens", Status: pending}}, toggled: true},
			design("get_style", "Read the design system", "", done),
			design("execute", "Add Dark mode", "App.lib.ble", running),
		}
	case "feed-notices":
		current.messages[0].Text = "Build a design system from the code"
		p.running = true
		p.live = []agentStep{
			read("theme.css"), read("type.css"),
			{call: &agent.Call{ID: "s1", Name: "Grep", Kind: agent.KindSearch, Detail: "color", Status: done}},
			{notice: &agent.Notice{Kind: agent.NoticeCompacted}},
			trace(agent.AllowOnce),
			design("update_design_system", "", "App.lib.ble", done), design("update_design_system", "", "App.lib.ble", done),
			{notice: &agent.Notice{Kind: agent.NoticeRetry, Text: "Rate limited, retry 2 of 10 in 8s"}},
			{notice: &agent.Notice{Kind: agent.NoticeInfo, Text: "Reconnected to Claude Agent ACP"}},
			{notice: &agent.Notice{Kind: agent.NoticeWarning, Text: "The context is nearly full."}},
			{notice: &agent.Notice{Kind: agent.NoticeError, Text: "Anthropic's servers are overloaded: 529 overloaded_error: Overloaded"}},
		}
		p.pending = []*agentPermission{newAgentPermission(agent.Permission{Title: "Run a command", Kind: "execute", Detail: "npm run build:css", ForTurn: true}, turnAllowance{})}
	case "feed-folded":
		current.messages[0].Text = "Add a settings page to Project.ble"
		current.messages = append(current.messages, finished)
	case "feed-opened":
		current.messages[0].Text = "Add a settings page to Project.ble"
		finished.open = true
		current.messages = append(current.messages, finished)
	case "usage", "usage-tokens":
		current.messages[0].Text, current.messages[0].at = "Add a settings page to Project.ble", now
		// The earlier turn brings the conversation to 412.6k tokens in, 38.1k out.
		earlier := agentMessage{Role: "Agent", Text: "Done.", usage: agent.Usage{InputTokens: 379_600, OutputTokens: 29_900, Cost: 2.53, Currency: "USD"}}
		if state == "usage-tokens" {
			// Codex reports tokens only: no context window, no cost.
			earlier.usage = agent.Usage{InputTokens: 381_900, OutputTokens: 29_900}
			finished.usage = agent.Usage{InputTokens: 30_700, OutputTokens: 8_200}
		}
		finished.Steps = []agentStep{design("execute", "Add settings page", "Project.ble", done), design("save", "Save", "Project.ble", done)}
		current.messages = append([]agentMessage{earlier}, current.messages...)
		current.messages = append(current.messages, finished)
		p.usageOpen = true
	case "feed-ended":
		current.messages[0].Text = "Make the sidebar narrower"
		current.messages = append(current.messages,
			agentMessage{Role: "Agent", ended: endStopped, took: 48 * time.Second, at: now, Steps: []agentStep{
				read("sidebar.go"), {text: "Down to 240px. Checking the layer names still fit."}, design("get_screenshot", "Take screenshot", "Project", done),
			}},
			agentMessage{Role: "You", Text: "Try 280px instead", at: now},
			agentMessage{Role: "Agent", ended: endFailed, endErr: "Anthropic's servers are overloaded\n529 overloaded_error", took: 20 * time.Second, at: now, Steps: []agentStep{
				design("execute", "Set sidebar width to 280px", "Project.ble", done),
			}},
		)
	}
}

// HarnessChangedScreens builds a design opened from the list of what the
// agent's last turn changed: two of its three screens outlined.
func HarnessChangedScreens(fixtures string) (view func(), cleanup func(), err error) {
	changed := []string{"find-screen-1", "find-screen-2"}
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessFindDocument, func(cv *canvas) { cv.outlineChanged(changed) })
	if err != nil {
		return nil, nil, err
	}
	a.sidebarTab = "Agent"
	// The list opens designs of the window's workspace.
	w := &editorWindow{dash: &dashboard{}}
	w.shown = func() documentHandle { return a.doc }
	a.space = w.openSpace(a.nav.current.Path, a.nav.current.Name)
	a.space.editors, a.space.last = []*editorApp{a}, a.doc
	p := a.panel()
	harnessAgentOptions(p)
	now := time.Now()
	p.conversations, p.selected, p.scope = []*agentConversation{{id: "changed", created: now, updated: now, messages: []agentMessage{
		{Role: "You", Text: "Clean up the other run screens and make them all cohesive.", at: now},
		{
			Role: "Agent", Text: "The Runs list and Run detail now share one timeline.", took: 760 * time.Second, at: now,
			Steps:   []agentStep{{call: &agent.Call{ID: "1", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Align the run screens", Status: agent.ToolDone}}},
			Changed: []toolhost.Change{{Path: a.doc.Path(), Screens: changed}},
		},
	}}}, "changed", a.agentHistoryDir()
	return w.view, cleanup, nil
}
