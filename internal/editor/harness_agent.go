package editor

import (
	"blueline/internal/agent"
	"fmt"
	"time"

	"github.com/auron-labs/mygo/ui"
)

// HarnessAgentSidebar builds the left sidebar on its Agent tab in one state:
// "new" (empty conversation), "running" (tool activity), "thinking" (a thought
// arriving), "failed" (a failed tool call), "finished" (a finished turn that
// changed designs), "permission" (a question with others waiting), "history"
// (saved conversations of several ages), "subagents" (three sub-agents
// working), "subagent-open" (one of them opened), "subagent-permission" (one
// waiting for an OK), "subagents-done" (a finished turn with one failed
// sub-agent), "levels" (model menu open, the agent
// reports reasoning levels) or "models" (model menu open, models only).
func HarnessAgentSidebar(state string) func(string) (func(*ui.Context), func(), error) {
	return func(fixtures string) (func(*ui.Context), func(), error) {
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
				{call: &agent.Call{ID: "1", Name: "mcp__blueline__read_skill", Detail: "execute.md", Status: agent.ToolDone}},
				{call: &agent.Call{ID: "2", Name: "mcp__blueline__get_style", Detail: "Settings.ble", Status: agent.ToolDone}},
				{call: &agent.Call{ID: "3", Name: "mcp__blueline__execute", Description: "Add settings window", Detail: "Settings.ble", Status: agent.ToolRunning}},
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
				{call: &agent.Call{ID: "1", Name: "mcp__blueline__read_skill", Detail: "craft.md", Status: agent.ToolDone}},
				{call: &agent.Call{ID: "2", Name: "mcp__blueline__execute", Description: "Add profile screen", Detail: "Profile.ble", Status: agent.ToolFailed, Error: "Unknown token $Blueline:color.surface.card. Nothing was changed."}},
				{text: "Blueline has no card surface token, so I'll use color.surface.panel and try again."},
				{call: &agent.Call{ID: "3", Name: "mcp__blueline__execute", Description: "Add profile screen", Detail: "Profile.ble", Status: agent.ToolRunning}},
			}
		case "finished":
			current.messages = []agentMessage{
				{Role: "You", Text: "Add a settings window and a profile screen"},
				{
					Role: "Agent", Text: "Added Settings.ble with the sections and form, and Profile.ble with the account details.", took: 72 * time.Second,
					Steps:   []agentStep{{call: &agent.Call{ID: "1", Name: "mcp__blueline__execute", Description: "Add settings window", Detail: "Settings.ble", Status: agent.ToolDone}}},
					Changed: []string{"/project/.blueline/Settings.ble", "/project/.blueline/Profile.ble"},
				},
			}
		case "permission":
			p.running = true
			p.live = harnessAgentSteps(true)[:2]
			request := agent.Permission{Title: "Delete design", Kind: "delete", Detail: "~/Code/blueline/.blueline/Untitled.ble", CanAlways: true}
			for range 3 {
				p.pending = append(p.pending, &agentPermission{request: request, reply: make(chan agent.Decision, 1)})
			}
		case "subagents", "subagent-open", "subagent-permission", "subagents-done":
			harnessSubagents(p, current, state, now)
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
		view := func(c *ui.Context) {
			applyAppearance(c)
			ui.Row(c).Fill().Background(appPalette(c).bg).Children(func() { a.sidebar(c) })
		}
		return view, cleanup, nil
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
			steps[i] = agentStep{call: &agent.Call{ID: fmt.Sprintf("%s-%d", parent, i), Name: "mcp__blueline__execute", Description: label, Parent: parent, Status: agent.ToolDone}}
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
		agentStep{call: &agent.Call{ID: "1", Name: "mcp__blueline__read_skill", Detail: "craft.md", Status: agent.ToolDone}},
		welcome, permissions, first)
	steps = append(steps, inside("t1", "Add hero", "Add value props", "Add Get started button")...)
	steps = append(steps, inside("t2", "Read the design skill", "Read the design system", "Add notifications card", "Add camera permission card")...)
	steps = append(steps, inside("t3", "Check the layout in a screenshot")...)
	for i := range steps {
		if c := steps[i].call; c != nil && c.Parent == "t1" {
			c.Status = agent.ToolDone
		}
	}
	p.running = true
	p.live = steps
	switch state {
	case "subagent-open":
		p.live[3].toggled = true
	case "subagent-permission":
		p.pending = []*agentPermission{{request: agent.Permission{Title: "Delete design", Kind: "delete", Detail: ".blueline/Onboarding 2 old.ble", Parent: "t2", CanAlways: true}, reply: make(chan agent.Decision, 1)}}
	case "subagents-done":
		p.running, p.live = false, nil
		for _, i := range []int{3, 4} {
			steps[i].call.Status, steps[i].took = agent.ToolDone, 80*time.Second
		}
		steps[4].call.Status, steps[4].call.Error, steps[4].took = agent.ToolFailed, "Couldn't save: file is open elsewhere", 44*time.Second
		current.messages = append(current.messages, agentMessage{
			Role: "Agent", took: 134 * time.Second, Steps: steps,
			Text: "Built the welcome and permissions screens in Onboarding 1 and 2. The first-project screen wasn't saved because Onboarding 3.ble is open in another window.",
		})
	}
}
