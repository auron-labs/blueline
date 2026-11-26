package editor

import (
	"blueline/internal/agent"
	"time"

	"github.com/egoist/mygo/ui"
)

// HarnessAgentSidebar builds the left sidebar on its Agent tab in one state:
// "new" (empty conversation), "running" (tool activity), "thinking" (a thought
// arriving), "failed" (a failed tool call), "finished" (a finished turn that
// changed designs), "permission" (a question with others waiting), "history"
// (saved conversations of several ages), "levels" (model menu open, the agent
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
