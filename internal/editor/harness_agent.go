//go:build harness

package editor

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/toolhost"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// harnessAgentSidebar builds the left sidebar on its Agent tab in one state:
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
// skill). The @ menu states are "mentions-loading" and "mentions". "queued" has
// messages waiting for the running turn and "queue-held" the same after it was
// stopped. "context" is a draft with layers, files and a skill, one file still
// being prepared. "models-loading", "models-none", "agents-looking" and
// "agents-none" open the model menu while there is nothing to choose yet or at
// all. "conversation" is empty and its agent answers what is sent to it, taking a
// few seconds.
func harnessAgentSidebar(state string) func(string) (func(), func(), error) {
	return func(fixtures string) (func(), func(), error) {
		_, view, cleanup, err := seedAgentSidebar(fixtures, state)
		return view, cleanup, err
	}
}

func seedAgentSidebar(fixtures, state string) (*editorApp, func(), func(), error) {
	a, cleanup, err := newHarnessAgentPanel(fixtures)
	if err != nil {
		return nil, nil, nil, err
	}
	p := a.panel()
	harnessAgentOptions(p)
	now := time.Now()
	conversation := func(id, title string, age time.Duration) *agentConversation {
		return &agentConversation{ID: id, Created: now.Add(-age), Updated: now.Add(-age), Messages: []agentchat.Message{{Role: agentchat.RolePerson, Text: title}, {Role: agentchat.RoleAgent, Text: "Done."}}}
	}
	current := conversation("current", "Add a settings page", time.Minute)
	current.Messages = []agentchat.Message{{Role: agentchat.RolePerson, Text: "Add a settings page to Project.ble"}}
	p.conversations, p.selected = []*agentConversation{current}, "current"
	switch state {
	case "new", "conversation":
		current.Messages = nil
	case "queued", "queue-held":
		harnessQueue(a, current, state, now)
	case "context":
		current.Messages = nil
		harnessContext(a, fixtures)
	case "mentions-loading", "mentions":
		current.Messages = nil
		p.prompt, p.caret = "Match @", len("Match @")
		if state == "mentions-loading" {
			p.mentionRoot, p.mentionScanning = a.agentWorkDir(), true
		}
	case "running":
		current.Messages[0].Text = "Add a settings window to the project"
		p.running = true
		p.turn.Steps = []agentchat.Step{
			{Thought: true, Text: "The project has a Sidebar component to reuse.", Took: 6 * time.Second},
			{Text: "Sure. I'll lay out the window with a sidebar of sections and a form, using the Blueline tokens."},
			{Call: &agent.Call{ID: "1", Name: "mcp__blueline__read_skill", Kind: agent.KindDesign, Detail: "execute.md", Status: agent.ToolDone}},
			{Call: &agent.Call{ID: "2", Name: "mcp__blueline__get_style", Detail: "Settings.ble", Status: agent.ToolDone}},
			{Call: &agent.Call{ID: "3", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add settings window", Detail: "Settings.ble", Status: agent.ToolRunning}},
		}
	case "thinking":
		current.Messages[0].Text = "Add a settings window to the project"
		p.running = true
		p.turn.Steps = []agentchat.Step{{Thought: true, Thinking: true, Started: now, Text: "The project already has a Sidebar component in Project.ble, so the settings window can reuse it for the section list. The form needs labelled fields, and Blueline has no text field component yet, so I'll check get_style before building one."}}
	case "failed":
		current.Messages[0].Text = "Add a profile screen with the account details"
		p.running = true
		p.turn.Steps = []agentchat.Step{
			{Thought: true, Text: "Start from the craft guide.", Took: 4 * time.Second},
			{Call: &agent.Call{ID: "1", Name: "mcp__blueline__read_skill", Kind: agent.KindDesign, Detail: "craft.md", Status: agent.ToolDone}},
			{Call: &agent.Call{ID: "2", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add profile screen", Detail: "Profile.ble", Status: agent.ToolFailed, Error: "Unknown token $Blueline:color.surface.card. Nothing was changed."}},
			{Text: "Blueline has no card surface token, so I'll use color.surface.panel and try again."},
			{Call: &agent.Call{ID: "3", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add profile screen", Detail: "Profile.ble", Status: agent.ToolRunning}},
		}
	case "finished":
		current.Messages = []agentchat.Message{
			{Role: agentchat.RolePerson, Text: "Add a settings window and a profile screen"},
			{
				Role: agentchat.RoleAgent, Text: "Added Settings.ble with the sections and form, and Profile.ble with the account details.", Took: 72 * time.Second,
				Steps:   []agentchat.Step{{Call: &agent.Call{ID: "1", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add settings window", Detail: "Settings.ble", Status: agent.ToolDone}}},
				Changed: []toolhost.Change{{Path: "/project/.blueline/Settings.ble", Screens: []string{"window"}}, {Path: "/project/.blueline/Profile.ble", Screens: []string{"account", "security"}}},
			},
		}
	case "permission":
		p.running = true
		p.turn.Steps = harnessAgentSteps(true)[:2]
		request := agent.Permission{Title: "Delete design", Kind: "delete", Detail: "~/Code/blueline/.blueline/Untitled.ble", ForTurn: true}
		for range 3 {
			p.turn.Pending = append(p.turn.Pending, agentchat.NewQuestion(request, agentchat.Allowance{}, time.Now()))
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
		current.Messages = nil
		harnessSkillMenu(a, state)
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
	case "models-loading", "models-none", "agents-looking", "agents-none":
		current.Messages = nil
		p.modelOpen, p.options, p.loadingOptions = true, agent.Options{}, state == "models-loading"
		switch state {
		case "agents-looking":
			p.providers, p.provider, p.discovering = nil, "", true
		case "agents-none":
			p.setProviders(a.cv.sh.prefs, nil, nil)
		}
	}
	if p.running {
		p.turn.Started = now.Add(-harnessElapsed)
		harnessTime(p.turn.Steps, p.turn.Started)
	}
	for _, message := range p.conversation().Messages {
		harnessTime(message.Steps, now.Add(-harnessElapsed))
	}
	view := inWindow(a.cv.sh.prefs, func() {
		a.cv.runOnMain = onContext(ui.Current())
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() { a.sidebar() })
	})
	return a, view, cleanup, nil
}

// harnessRun answers a request as an agent would, over a few seconds.
func harnessRun(ctx context.Context, _ agent.Provider, req agent.Request) (string, error) {
	call := agent.Call{ID: "style", Name: "mcp__blueline__get_style", Kind: agent.KindDesign, Description: "Read the design", Status: agent.ToolRunning}
	done := call
	done.Status = agent.ToolDone
	for _, event := range []agent.Event{{Text: "I'll look at the design first.", NewMessage: true}, {Call: &call}, {Call: &done}, {Text: "The design is ready.", NewMessage: true}} {
		req.OnEvent(event)
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("harness agent: %w", ctx.Err())
		case <-time.After(1500 * time.Millisecond):
		}
	}
	return "", nil
}

// harnessQueue leaves two messages waiting: for the running turn, or for the
// person after it was stopped.
func harnessQueue(a *editorApp, current *agentConversation, state string, now time.Time) {
	p := a.panel()
	current.Messages[0].Text = "Add a settings window to the project"
	current.queue = []*agentRequest{
		{from: a, text: "Give the profile section an avatar", layers: a.agentSelection()},
		{from: a, text: "Then check the contrast of every label"},
	}
	said := agentchat.Step{Text: "I'll lay out the window with a sidebar of sections and a form."}
	if state == "queued" {
		p.running = true
		p.turn.Steps = []agentchat.Step{said, {Call: &agent.Call{ID: "1", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add settings window", Detail: "Settings.ble", Status: agent.ToolRunning}}}
		return
	}
	current.held = true
	current.Messages = append(current.Messages, agentchat.Message{Role: agentchat.RoleAgent, Steps: []agentchat.Step{said}, Ended: agentchat.Stopped, Took: 40 * time.Second, At: now})
}

// harnessContext fills the composer with a message that carries everything one
// can.
func harnessContext(a *editorApp, fixtures string) {
	p := a.panel()
	harnessSelect(a)
	p.prompt = "Match this layout\nand keep the brand voice"
	p.skill = &agentSkill{name: "brand-voice", kind: addedSkill}
	p.attachments, _ = toolhost.AcceptAttachments([]string{filepath.Join(fixtures, "EXPECTED.md"), filepath.Join(fixtures, "rendered", "shadows.ble.png")})
	p.preparing = []*preparingFiles{{names: []string{"pasted-image-2"}}}
}

// harnessSelect selects two layers on the canvas.
func harnessSelect(a *editorApp) {
	if roots := a.cv.layout().Roots; len(roots) > 0 && len(roots[0].Children) > 1 {
		a.cv.Sel = []string{roots[0].Children[0].Path(), roots[0].Children[1].Path()}
	}
}

// harnessSkillMenu opens the / menu, with a skill the person added.
func harnessSkillMenu(a *editorApp, state string) {
	p := a.panel()
	a.cv.sh.prefs.Skills = []string{filepath.Join(os.Getenv("HOME"), "skills", "brand-voice", "SKILL.md")}
	p.prompt = "/"
	switch state {
	case "skills":
		harnessSelect(a)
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
}

// harnessElapsed is how long a harness turn has been running.
const harnessElapsed = 4*time.Minute + 12*time.Second

// harnessTime times the steps that have no times of their own as one after
// another from start.
func harnessTime(steps []agentchat.Step, start time.Time) {
	for i := range steps {
		if step := &steps[i]; (step.Call != nil || step.Thought) && step.Started.IsZero() {
			step.Started = start.Add(time.Duration(i) * 7 * time.Second)
			if step.Call != nil && step.Call.Status != agent.ToolRunning {
				step.Took = 6 * time.Second
			}
		}
	}
}

// harnessAgentOptions gives the panel the Claude Agent provider with its
// models and reasoning levels.
func harnessAgentOptions(p *agentPanel) {
	p.providers = []agent.Provider{{Name: "Claude Agent ACP"}, {Name: "Codex · CLI"}}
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
	current.Messages[0].Text = "Design the onboarding screens"
	// inside makes the calls a sub-agent has made; the last one is its latest step.
	inside := func(parent string, labels ...string) []agentchat.Step {
		steps := make([]agentchat.Step, len(labels))
		for i, label := range labels {
			steps[i] = agentchat.Step{Call: &agent.Call{ID: fmt.Sprintf("%s-%d", parent, i), Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: label, Parent: parent, Status: agent.ToolDone}}
		}
		if state != "subagents-done" {
			steps[len(steps)-1].Call.Status = agent.ToolRunning
		}
		return steps
	}
	started := func(took time.Duration) time.Time { return now.Add(-took) }
	welcome := agentchat.Step{Started: started(62 * time.Second), Took: 62 * time.Second, Call: &agent.Call{ID: "t1", Name: "Task", Subagent: true, Description: "Welcome screen", Status: agent.ToolDone}}
	permissions := agentchat.Step{Started: started(48 * time.Second), Call: &agent.Call{
		ID: "t2", Name: "Task", Subagent: true, Description: "Permissions screen", Status: agent.ToolRunning,
		Prompt: "Build the permissions screen in Onboarding 2.ble: camera and notifications, each with Allow and Not now.",
	}}
	first := agentchat.Step{Started: started(31 * time.Second), Call: &agent.Call{ID: "t3", Name: "Task", Subagent: true, Description: "First project screen", Status: agent.ToolRunning}}
	steps := make([]agentchat.Step, 0, 16)
	steps = append(steps,
		agentchat.Step{Text: "I'll give each screen to its own sub-agent so they build in parallel, then review them together."},
		agentchat.Step{Call: &agent.Call{ID: "1", Name: "mcp__blueline__read_skill", Kind: agent.KindDesign, Detail: "craft.md", Status: agent.ToolDone}},
		welcome, permissions, first)
	steps = append(steps, inside("t1", "Add hero", "Add value props", "Add Get started button")...)
	steps = append(steps, inside("t2", "Read the design skill", "Read the design system", "Add notifications card", "Add camera permission card")...)
	steps = append(steps, inside("t3", "Check the layout in a screenshot")...)
	if state != "subagents-done" {
		edit := func(id, label string, status agent.Status) agentchat.Step {
			return agentchat.Step{Call: &agent.Call{ID: id, Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: label, Detail: "Onboarding.ble", Status: status}}
		}
		steps = append(steps,
			agentchat.Step{Text: "While they run, I'm lining up the screens on one board."},
			edit("m1", "Order the onboarding screens", agent.ToolDone),
			edit("m2", "Label each screen", agent.ToolRunning))
	}
	for i := range steps {
		if c := steps[i].Call; c != nil && c.Parent == "t1" {
			c.Status = agent.ToolDone
		}
	}
	p.running = true
	p.turn.Steps = steps
	switch state {
	case "subagent-permission":
		p.turn.Pending = []*agentchat.Question{agentchat.NewQuestion(agent.Permission{Title: "Edit a file", Kind: "edit", Detail: ".blueline/Blueline.lib.ble", Parent: "t2", ForTurn: true}, agentchat.Allowance{}, time.Now())}
	case "subagents-done":
		p.running, p.turn.Steps = false, nil
		for _, i := range []int{3, 4} {
			steps[i].Call.Status, steps[i].Took = agent.ToolDone, 80*time.Second
		}
		steps[4].Call.Status, steps[4].Call.Error, steps[4].Took = agent.ToolFailed, "Couldn't save: file is open elsewhere", 44*time.Second
		current.Messages = append(current.Messages, agentchat.Message{
			Role: agentchat.RoleAgent, Took: 134 * time.Second, At: now, Steps: steps,
			Text: "Built the welcome and permissions screens in Onboarding 1 and 2. The first-project screen wasn't saved because Onboarding 3.ble is open in another window.",
		})
	}
}

// harnessPermissions seeds the panel with a turn that asked for permission:
// its answered requests, or one still running under enough of a transcript to
// scroll back through.
func harnessPermissions(p *agentPanel, current *agentConversation, state string, now time.Time) {
	history := strings.Repeat("History now opens a popover under its button: versions grouped by day on the left, the selected one's preview on the right.\n\n", 5)
	earlier := []agentchat.Message{{Role: agentchat.RolePerson, Text: "Design a versions popover"}, {Role: agentchat.RoleAgent, Text: history, At: now}}
	if state == "subagents-back" {
		harnessSubagents(p, current, "subagent-permission", now)
		current.Messages = append(earlier, current.Messages...)
		return
	}
	if state == "permission-back" {
		current.Messages = append(earlier, current.Messages...)
	}
	current.Messages[len(current.Messages)-1].Text = "Hook the History button up to the new versions popover, then run the editor tests."
	p.running = true
	p.turn.Steps = []agentchat.Step{
		{Call: &agent.Call{ID: "1", Name: "Read", Kind: agent.KindRead, Detail: "versions.go", Status: agent.ToolDone}},
		{Text: "The popover now opens under the History button and groups versions by day. I want to run the editor tests before I call it done."},
	}
	command := agent.Permission{Title: "Run a command", Kind: "execute", Detail: "go test ./internal/editor/...", ForTurn: true}
	if state == "permission-back" {
		p.turn.Pending = []*agentchat.Question{agentchat.NewQuestion(command, agentchat.Allowance{}, time.Now())}
		return
	}
	answered := func(decision agent.Decision, detail string, took time.Duration) agentchat.Step {
		return agentchat.Step{Permission: &agentchat.PermissionTrace{Title: command.Title, Detail: detail, Decision: decision, Took: took}}
	}
	p.turn.Steps = append(p.turn.Steps,
		answered(agent.Deny, ".blueline/Blueline.lib.ble", 91*time.Second),
		answered(agent.AllowTurn, "gofmt -l .", 4*time.Second),
		answered(agent.AllowOnce, command.Detail, 14*time.Second),
		agentchat.Step{Call: &agent.Call{ID: "2", Name: "Bash", Kind: agent.KindCommand, Detail: command.Detail, Status: agent.ToolRunning}})
}

// harnessFeed seeds the panel with a running turn whose activity feed shows
// one of the feed states.
func harnessFeed(p *agentPanel, current *agentConversation, state string, now time.Time) {
	done, running, failed := agent.ToolDone, agent.ToolRunning, agent.ToolFailed
	design := func(tool, label, detail string, status agent.Status) agentchat.Step {
		return agentchat.Step{Call: &agent.Call{ID: tool + detail, Name: "mcp__blueline__" + tool, Kind: agent.KindDesign, Description: label, Detail: detail, Status: status}}
	}
	code := func(name string, kind agent.Kind, detail string, status agent.Status) agentchat.Step {
		return agentchat.Step{Call: &agent.Call{ID: name + detail, Name: name, Kind: kind, Detail: detail, Status: status}}
	}
	say := func(text string) agentchat.Step { return agentchat.Step{Text: text} }
	p.running = true
	view := current.turn(0)
	switch state {
	case "feed-thinking":
		current.Messages[0].Text = "Add a settings page to Project.ble"
		p.turn.Steps = []agentchat.Step{{Thought: true, Thinking: true, Started: now, Text: "The settings page should match the sections the app really has. internal/settings defines General, Agent, Appearance and Shortcuts, so I'll use those as the sidebar and start with General selected. The form fields should use the Blueline input components and the body text style."}}
	case "feed-live":
		current.Messages[0].Text = "Build a design system from the code"
		p.turn.Steps = []agentchat.Step{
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
		current.Messages[0].Text = "Add a settings page to Project.ble"
		p.turn.Steps = []agentchat.Step{
			{Thought: true, Text: "Look at what the settings package already exposes.", Took: 4 * time.Second},
			code("Read", agent.KindRead, "internal/settings/settings.go", done),
			code("Grep", agent.KindSearch, "type Settings struct", done),
			code("Bash", agent.KindCommand, "go test ./internal/settings/...", done),
			{Call: &agent.Call{ID: "e1", Name: "Edit", Kind: agent.KindEdit, Detail: "settings.go", Status: done, Added: 12, Removed: 3}},
			{Call: &agent.Call{ID: "e2", Name: "Write", Kind: agent.KindEdit, Writes: true, Detail: "settings_page.go", Status: done, Added: 38}},
			code("WebSearch", agent.KindWeb, "settings window size", done),
			code("WebFetch", agent.KindFetch, "developer.apple.com", done),
			{Call: &agent.Call{ID: "f1", Name: "Bash", Kind: agent.KindCommand, Detail: "go vet ./...", Status: failed, Error: "page.go:31:2: unreachable code"}},
			code("Bash", agent.KindCommand, "go build ./...", running),
		}
		harnessOpen(view, "thought")
	case "feed-design":
		current.Messages[0].Text = "Add a settings page to Project.ble"
		p.turn.Steps = []agentchat.Step{
			design("read_skill", "Read the design skill", "execute.md", done),
			design("get_style", "Read the design system", "Blueline", done),
			design("execute", "Add settings sections", "Project.ble", done),
			design("execute", "Edit design", "Project.ble", done),
			design("get_screenshot", "Take screenshot", "Settings", done),
			design("check_design", "Check design", "Project.ble", done),
			{Call: &agent.Call{ID: "m1", Name: "mcp__github__search_issues", Kind: agent.KindMCP, Server: "github", Detail: "settings", Status: done}},
			code("Skill", agent.KindSkill, "design-review", done),
			{Call: &agent.Call{ID: "o1", Name: "lsp_hover", Detail: "lsp_hover", Status: done}},
			design("save", "Save", "Project.ble", done),
			design("get_screenshot", "Take screenshot", "Settings", running),
		}
		harnessOpen(view, "call-read_skillexecute.md")
	case "feed-output":
		current.Messages[0].Text = "Show token usage on finished turns"
		exit := 1
		p.turn.Steps = []agentchat.Step{
			{Call: &agent.Call{
				ID: "c1", Name: "Bash", Kind: agent.KindCommand, Detail: `rg -n "TurnDone" internal/agent`, Status: done,
				Output: "agent.go:96:  a.emit(TurnDone{})\nfeed.go:41:  case TurnDone:\nfeed_test.go:12:  TurnDone{},\n" + strings.Repeat("feed_test.go:30:  TurnDone{},\n", 42),
			}},
			{Call: &agent.Call{
				ID: "c2", Name: "Bash", Kind: agent.KindCommand, Detail: "go test ./internal/agent/...", Status: failed, ExitCode: &exit,
				Output: "--- FAIL: TestFeedGroups (0.00s)\n    feed_test.go:48: got 3, want 2\nFAIL  blueline/internal/agent\n" + strings.Repeat("FAIL\n", 6),
			}},
			say("The grouping test expects the old event order. Fixing it before adding usage."),
			{Call: &agent.Call{ID: "e1", Name: "Edit", Kind: agent.KindEdit, Detail: "feed.go", Status: done, Added: 4, Removed: 1}},
			code("Bash", agent.KindCommand, "go test ./internal/agent/...", running),
		}
		harnessOpen(view, "call-c1", "call-c1")
	case "feed-diff":
		current.Messages[0].Text = "Show token usage on finished turns"
		diff := "@@ -88,7 +88,16 @@\n   usage := turn.Usage()\n- a.emit(TurnDone{})\n+ a.emit(TurnDone{\n+   Tokens: usage.Total(),\n+   Cost:   usage.Cost,\n+ })\n" + strings.Repeat("+ // more\n", 9)
		p.turn.Steps = []agentchat.Step{
			say("I'll add the usage to the turn's end event, then show it in the footer."),
			code("Read", agent.KindRead, "internal/agent/agent.go", done),
			{Call: &agent.Call{ID: "e1", Name: "Edit", Kind: agent.KindEdit, Detail: "agent.go", Status: done, Added: 12, Removed: 3, Diff: diff}},
			{Call: &agent.Call{ID: "e2", Name: "Write", Kind: agent.KindEdit, Writes: true, Detail: "usage.go", Status: done, Added: 38}},
			{Call: &agent.Call{ID: "e3", Name: "Edit", Kind: agent.KindEdit, Detail: "feed.go", Status: done, Added: 4, Removed: 1, Diff: "+ x"}},
			code("Bash", agent.KindCommand, "go test ./internal/agent/...", running),
		}
		harnessOpen(view, "call-Readinternal/agent/agent.go", "call-e1")
	case "feed-args":
		current.Messages[0].Text = "Add a settings page to Project.ble"
		p.turn.Steps = []agentchat.Step{
			{Call: &agent.Call{
				ID: "d1", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Add settings sections", Detail: "Project.ble", Status: done,
				Input: "file: Project.ble\ndescription: Add settings sections\ncode: 38 lines", Output: "Created 14 layers in Settings / General",
			}},
			{Call: &agent.Call{
				ID: "m1", Name: "mcp__github__search_issues", Kind: agent.KindMCP, Server: "github", Detail: "settings", Status: done,
				Input: "repo: blueline\nquery: settings page", Output: "#142 Settings window\n#157 Remember panel widths\n#163 Shortcut editor",
			}},
			say("Created the sections and found three related issues."),
		}
		harnessOpen(view, "call-d1", "call-d1", "call-m1")
	case "feed-failed":
		current.Messages[0].Text = "Add a settings page to Project.ble"
		p.turn.Steps = []agentchat.Step{
			{Thought: true, Text: "General has four fields and the others have two or three, so one form column at 480px works for every section.", Took: 6 * time.Second},
			design("execute", "Add settings sections", "Project.ble", done),
			{Call: &agent.Call{ID: "s1", Name: "mcp__blueline__save", Kind: agent.KindDesign, Description: "Save", Detail: "Project.ble", Status: failed, Error: "Project.ble has unsaved changes in another window."}},
			design("get_screenshot", "Take screenshot", "Settings", done),
			say("Project.ble has unsaved changes in another window. Save or close it there and I'll save again."),
		}
		harnessOpen(view, "thought", "thought")
	}
}

// harnessOpen opens the group that starts with the step named group, and rows
// in it.
func harnessOpen(view *turnView, group string, rows ...string) {
	view.group(group, false).SetExpanded(true)
	for _, row := range rows {
		view.activity(row, false).SetExpanded(true)
	}
}

// harnessFeedItems seeds the panel with turns that show the plan, notices,
// answered permission requests and the ways a turn ends.
func harnessFeedItems(p *agentPanel, current *agentConversation, state string, now time.Time) {
	done, running, failed := agent.ToolDone, agent.ToolRunning, agent.ToolFailed
	design := func(tool, label, detail string, status agent.Status) agentchat.Step {
		return agentchat.Step{Call: &agent.Call{ID: tool + detail + label, Name: "mcp__blueline__" + tool, Kind: agent.KindDesign, Description: label, Detail: detail, Status: status}}
	}
	read := func(detail string) agentchat.Step {
		return agentchat.Step{Call: &agent.Call{ID: "read" + detail, Name: "Read", Kind: agent.KindRead, Detail: detail, Status: done}}
	}
	plan := func(statuses ...agent.PlanStatus) agentchat.Step {
		names := []string{"Collect colours and type from the code", "Build tokens and text styles", "Build buttons, inputs and menus", "Check against the editor screens", "Save the system"}
		entries := make([]agent.PlanEntry, len(statuses))
		for i, status := range statuses {
			entries[i] = agent.PlanEntry{Content: names[i], Status: status}
		}
		return agentchat.Step{Plan: entries}
	}
	const pending, active, complete = agent.PlanPending, agent.PlanActive, agent.PlanDone
	trace := func(decision agent.Decision) agentchat.Step {
		return agentchat.Step{Permission: &agentchat.PermissionTrace{Title: "Delete design", Detail: "Untitled.ble", Decision: decision}}
	}
	settings := []agentchat.Step{
		plan(complete, complete, complete, complete, complete),
		read("settings.go"), read("prefs.go"), read("window.go"),
		{Text: "Four sections: General, Agent, Appearance and Shortcuts. Building the page now."},
		design("execute", "Add settings page", "Project.ble", done), design("execute", "Edit design", "Project.ble", done), design("execute", "Edit design", "Project.ble", failed),
		design("save", "Save", "Project.ble", failed),
		trace(agent.AllowOnce),
	}
	settings[8].Call.Error = "Project.ble has unsaved changes in another window."
	settings[7].Call.Error = "Unknown token $Blueline:color.surface.card."
	finished := agentchat.Message{
		Role: agentchat.RoleAgent, Text: "Added the Settings page to Project.ble.", Steps: settings, Took: 134 * time.Second, At: now, Changed: []toolhost.Change{{Path: "/project/.blueline/Project.ble", Screens: []string{"settings"}}},
		Usage: agent.Usage{InputTokens: 33_000, OutputTokens: 8_200, ContextUsed: 76_400, ContextSize: 200_000, Cost: 0.31, Currency: "USD"},
	}
	switch state {
	case "feed-plan-done":
		current.Messages[0].Text = "Build a design system from the code"
		finished.Text, finished.Took = "Built App.lib.ble with 24 colour tokens, a 7-step type scale and 11 components.", 400*time.Second
		current.turn(0).fold.SetExpanded(true)
		finished.Steps = []agentchat.Step{
			plan(complete, complete, complete, complete, complete),
			read("theme.css"), read("type.css"), read("App.tsx"), read("tailwind.config.js"),
			design("update_design_system", "", "App.lib.ble", done), design("update_design_system", "", "App.lib.ble", done),
		}
		finished.Changed = nil
		current.Messages = append(current.Messages, finished)
	case "feed-plan-collapsed":
		current.Messages[0].Text = "Build a design system from the code"
		first := finished
		first.Text, first.Took, first.Steps, first.Changed = "Built App.lib.ble with 24 colour tokens, a 7-step type scale and 11 components.", 400*time.Second, []agentchat.Step{
			plan(complete, complete, complete, complete, complete), read("theme.css"), design("update_design_system", "", "App.lib.ble", done),
		}, nil
		current.Messages = append(current.Messages, first, agentchat.Message{Role: agentchat.RolePerson, Text: "Add dark mode to the system", At: now})
		p.running = true
		current.turn(2).activity("plan", true).SetExpanded(false)
		p.turn.Steps = []agentchat.Step{
			{Plan: []agent.PlanEntry{{Content: "Read the design system", Status: complete}, {Content: "Pick dark values", Status: active}, {Content: "Bind the tokens", Status: pending}, {Content: "Check the screens", Status: pending}}},
			design("get_style", "Read the design system", "", done),
			design("execute", "Add Dark mode", "App.lib.ble", running),
		}
	case "feed-notices":
		current.Messages[0].Text = "Build a design system from the code"
		p.running = true
		p.turn.Steps = []agentchat.Step{
			read("theme.css"), read("type.css"),
			{Call: &agent.Call{ID: "s1", Name: "Grep", Kind: agent.KindSearch, Detail: "color", Status: done}},
			{Notice: &agent.Notice{Kind: agent.NoticeCompacted}},
			trace(agent.AllowOnce),
			design("update_design_system", "", "App.lib.ble", done), design("update_design_system", "", "App.lib.ble", done),
			{Notice: &agent.Notice{Kind: agent.NoticeRetry, Text: "Rate limited, retry 2 of 10 in 8s"}},
			{Notice: &agent.Notice{Kind: agent.NoticeInfo, Text: "Reconnected to Claude Agent ACP"}},
			{Notice: &agent.Notice{Kind: agent.NoticeWarning, Text: "The context is nearly full."}},
			{Notice: &agent.Notice{Kind: agent.NoticeError, Text: "Anthropic's servers are overloaded: 529 overloaded_error: Overloaded"}},
		}
		p.turn.Pending = []*agentchat.Question{agentchat.NewQuestion(agent.Permission{Title: "Run a command", Kind: "execute", Detail: "npm run build:css", ForTurn: true}, agentchat.Allowance{}, time.Now())}
	case "feed-folded":
		current.Messages[0].Text = "Add a settings page to Project.ble"
		current.Messages = append(current.Messages, finished)
	case "feed-opened":
		current.Messages[0].Text = "Add a settings page to Project.ble"
		current.turn(0).fold.SetExpanded(true)
		current.Messages = append(current.Messages, finished)
	case "usage", "usage-tokens":
		current.Messages[0].Text, current.Messages[0].At = "Add a settings page to Project.ble", now
		// The earlier turn brings the conversation to 412.6k tokens in, 38.1k out.
		earlier := agentchat.Message{Role: agentchat.RoleAgent, Text: "Done.", Usage: agent.Usage{InputTokens: 379_600, OutputTokens: 29_900, Cost: 2.53, Currency: "USD"}}
		if state == "usage-tokens" {
			// Codex reports tokens only: no context window, no cost.
			earlier.Usage = agent.Usage{InputTokens: 381_900, OutputTokens: 29_900}
			finished.Usage = agent.Usage{InputTokens: 30_700, OutputTokens: 8_200}
		}
		finished.Steps = []agentchat.Step{design("execute", "Add settings page", "Project.ble", done), design("save", "Save", "Project.ble", done)}
		current.Messages = append([]agentchat.Message{earlier}, current.Messages...)
		current.Messages = append(current.Messages, finished)
		p.usageOpen = true
	case "feed-ended":
		current.Messages[0].Text = "Make the sidebar narrower"
		current.Messages = append(current.Messages,
			agentchat.Message{Role: agentchat.RoleAgent, Ended: agentchat.Stopped, Took: 48 * time.Second, At: now, Steps: []agentchat.Step{
				read("sidebar.go"), {Text: "Down to 240px. Checking the layer names still fit."}, design("get_screenshot", "Take screenshot", "Project", done),
			}},
			agentchat.Message{Role: agentchat.RolePerson, Text: "Try 280px instead", At: now},
			agentchat.Message{Role: agentchat.RoleAgent, Ended: agentchat.Failed, Error: "Anthropic's servers are overloaded\n529 overloaded_error", Took: 20 * time.Second, At: now, Steps: []agentchat.Step{
				design("execute", "Set sidebar width to 280px", "Project.ble", done),
			}},
		)
	}
}

// harnessChangedScreens builds a design opened from the list of what the
// agent's last turn changed: two of its three screens outlined.
func harnessChangedScreens(fixtures string) (view func(), cleanup func(), err error) {
	changed := []string{"find-screen-1", "find-screen-2"}
	a, cleanup, err := newHarnessFillEditor(fixtures, harnessFindDocument, func(cv *canvas) { cv.outlineChanged(changed) })
	if err != nil {
		return nil, nil, err
	}
	a.sidebarTab = "Agent"
	// The list opens designs of the window's workspace.
	w := &editorWindow{sh: a.cv.sh, dash: &dashboard{sh: a.cv.sh}}
	w.shown = func() documentHandle { return a.doc }
	a.space = w.openSpace(a.nav.current.Path, a.nav.current.Name)
	a.space.editors, a.space.last = []*editorApp{a}, a.doc
	p := a.panel()
	harnessAgentOptions(p)
	now := time.Now()
	p.conversations, p.selected, p.scope = []*agentConversation{{ID: "changed", Created: now, Updated: now, Messages: []agentchat.Message{
		{Role: agentchat.RolePerson, Text: "Clean up the other run screens and make them all cohesive.", At: now},
		{
			Role: agentchat.RoleAgent, Text: "The Runs list and Run detail now share one timeline.", Took: 760 * time.Second, At: now,
			Steps:   []agentchat.Step{{Call: &agent.Call{ID: "1", Name: "mcp__blueline__execute", Kind: agent.KindDesign, Description: "Align the run screens", Status: agent.ToolDone}}},
			Changed: []toolhost.Change{{Path: a.doc.Path(), Screens: changed}},
		},
	}}}, "changed", a.agentHistoryDir()
	return w.view, cleanup, nil
}
