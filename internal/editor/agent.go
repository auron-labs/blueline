package editor

// The agent edits designs through Penpoc's MCP tools. Each turn's edits are
// grouped per design by the tool host (see agent_turn.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	"penpoc/internal/agent"
	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

type agentMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}
type agentConversation struct {
	title    string
	messages []agentMessage
}
type agentPanel struct {
	prompt, attachment, selected, provider, notice string
	conversations                                  []*agentConversation
	providers                                      []agent.Provider
	discovering                                    bool
	discoveryNotice                                string
	running                                        bool
	started                                        time.Time
	cancel                                         context.CancelFunc
	turn                                           string // tool host token of the running turn
	closed                                         bool
}

func (p *agentPanel) conversation() *agentConversation {
	for _, conversation := range p.conversations {
		if conversation.title == p.selected {
			return conversation
		}
	}
	p.newConversation()
	return p.conversations[len(p.conversations)-1]
}
func (p *agentPanel) newConversation() {
	title := fmt.Sprintf("Conversation %d", len(p.conversations)+1)
	p.conversations = append(p.conversations, &agentConversation{title: title})
	p.selected, p.prompt, p.attachment, p.notice = title, "", "", ""
}

func (a *editorApp) agentView(c *ui.Context) {
	p, colors := &a.agent, appPalette(c)
	conversation := p.conversation()
	_, hasProvider := p.selectedProvider()
	busy := !p.running && a.agentBusyElsewhere()
	ui.Column(c).Grow(1).FillWidth().Children(func() {
		ui.Row(c).Padding(12).Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(colors.border).Children(func() {
			titles := make([]string, len(p.conversations))
			for i, conversation := range p.conversations {
				titles[i] = conversation.title
			}
			ui.Select(c.Key("agent-conversation"), &p.selected, titles).Grow(1).MinWidth(0).Label("Agent conversation").Disabled(p.running)
			components.Button(c, "+", components.ButtonSecondary).Label("New conversation").Disabled(p.running).OnClick(p.newConversation)
		})
		ui.Scroll(c.Key("agent-transcript-" + conversation.title)).Grow(1).FillWidth().Padding(16).Gap(14).Children(func() {
			if len(conversation.messages) == 0 {
				components.Text(c, "Design with your agent").Bold().FontSize(15)
				components.Text(c, "Describe what to design. The agent works in this project through Penpoc's tools; every change can be undone.").Wrap().TextColor(colors.muted)
			}
			for i, message := range conversation.messages {
				ui.Column(c.Key(fmt.Sprintf("message-%d", i))).FillWidth().Gap(6).Children(func() {
					if message.Role == "You" {
						ui.Column(c).Padding(12).Radius(10).Background(colors.raised).FillWidth().Children(func() { components.Text(c, message.Text).Wrap() })
					} else {
						components.Text(c, "● Agent").FontSize(12).TextColor(colors.muted)
						components.Text(c, message.Text).Wrap().TextColor(colors.text)
					}
				})
			}
			if p.running {
				c.After(time.Second)
				components.Text(c, fmt.Sprintf("Working · %ds", int(time.Since(p.started).Seconds()))).TextColor(colors.accent)
				components.Text(c, "Changes appear in the editor as the agent works.").Wrap().TextColor(colors.muted)
			}
		})
		ui.Column(c).Padding(12).Gap(8).Children(func() {
			if busy {
				components.Text(c, "An agent is already working in this project. Send is available when it finishes.").Wrap().FontSize(12).TextColor(colors.muted)
			}
			if p.notice != "" {
				components.Text(c, p.notice).Wrap().FontSize(12).TextColor(colors.muted)
			}
			if p.attachment != "" {
				ui.Row(c).Gap(6).Children(func() {
					components.Text(c, filepath.Base(p.attachment)).Grow(1).Wrap().FontSize(12)
					components.Button(c, "×", components.ButtonSecondary).Label("Remove reference image").Disabled(p.running).OnClick(func() { p.attachment = "" })
				})
			}
			ui.Column(c).Padding(10).Radius(10).Border(1, colors.border).Gap(8).Children(func() {
				ui.TextArea(c.Key("agent-prompt"), &p.prompt).Height(70).FillWidth().Placeholder("Ask the agent to design something…").Label("Message to agent").Disabled(p.running)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					components.Button(c, "+ Image", components.ButtonSecondary).Label("Attach reference image").Disabled(p.running || a.win == nil).OnClick(a.attachAgentImage)
					ui.Spacer(c).Grow(1)
					if p.running {
						components.Button(c, "Stop", components.ButtonSecondary).Label("Cancel agent").OnClick(func() {
							if p.cancel != nil {
								p.cancel()
								p.notice = "Stopping…"
							}
						})
					} else {
						components.Button(c, "↑", components.ButtonPrimary).Label("Send to agent").Disabled(strings.TrimSpace(p.prompt) == "" || a.win == nil || !hasProvider || p.discovering || busy).OnClick(a.startAgent)
					}
				})
			})
			names := make([]string, len(p.providers))
			for i, provider := range p.providers {
				names[i] = provider.Name
			}
			ui.Select(c.Key("agent-provider"), &p.provider, names).FillWidth().Label("Local agent").Disabled(p.running || p.discovering || len(names) == 0)
			components.Button(c, "Refresh agents", components.ButtonSecondary).Label("Refresh local agents").Disabled(p.running || p.discovering || a.win == nil).OnClick(a.refreshAgentProviders)
			if p.discovering {
				components.Text(c, "Looking for local agents…").Wrap().FontSize(12).TextColor(colors.muted)
			} else if p.discoveryNotice != "" {
				components.Text(c, p.discoveryNotice).Wrap().FontSize(12).TextColor(colors.muted)
			}
		})
	})
}

func (a *editorApp) attachAgentImage() {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "Attach reference image", Filters: []mygo.FileFilter{{Name: "Images", Extensions: []string{"png", "jpg", "jpeg"}}}})
		win.Update(func() {
			if a.agent.closed {
				return
			}
			if err != nil {
				a.agent.notice = err.Error()
			} else if len(paths) > 0 && !a.agent.running {
				a.agent.attachment = paths[0]
			}
		})
	}()
}

func (a *editorApp) cancelAgent() {
	a.agent.closed = true
	if a.agent.cancel != nil {
		a.agent.cancel()
	}
	if a.agent.turn != "" {
		appTools.endTurn(a.agent.turn)
		a.agent.turn = ""
	}
}

// agentBusyElsewhere reports whether another window's agent is already
// working in this window's project; a project runs one agent at a time.
func (a *editorApp) agentBusyElsewhere() bool {
	return a.doc != nil && appTools.projectBusy(a.activeProject(), a.doc.Path())
}

func (a *editorApp) startAgent() {
	p := &a.agent
	if p.running || p.discovering || p.closed || a.win == nil || strings.TrimSpace(p.prompt) == "" {
		return
	}
	provider, ok := p.selectedProvider()
	if !ok {
		p.notice = "Choose a local agent, or refresh to detect installed agents."
		return
	}
	path := a.doc.Path()
	if path == "" {
		p.notice = "Save this design before asking the agent to change it."
		return
	}
	executable, err := os.Executable()
	if err != nil {
		p.notice = err.Error()
		return
	}
	project := a.activeProject()
	dir := filepath.Dir(path)
	if project != nil {
		dir = project.Path
	}
	conversation := p.conversation()
	request := strings.TrimSpace(p.prompt)
	prompt, err := buildAgentPrompt(path, project, a.sess.doc.DesignSystemContext(), conversation.messages, request)
	if err != nil {
		p.notice = err.Error()
		return
	}
	token, err := appTools.beginTurn(project, path)
	if err != nil {
		p.notice = err.Error()
		return
	}
	shown := request
	if p.attachment != "" {
		shown += "\nReference: " + filepath.Base(p.attachment)
	}
	conversation.messages = append(conversation.messages, agentMessage{"You", shown})
	attachment := p.attachment
	p.prompt, p.attachment, p.notice = "", "", ""
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel, p.running, p.started, p.turn = cancel, true, time.Now(), token
	req := agent.Request{Prompt: prompt, Attachment: attachment, Dir: dir, Tools: agent.ToolServer{
		Command: executable, Args: []string{"mcp"}, Env: map[string]string{agentTurnEnv: token},
	}}
	win := a.win
	go func() {
		summary, err := provider.Run(ctx, req)
		win.Update(func() {
			defer cancel()
			a.finishAgent(ctx, conversation, token, summary, err)
		})
	}()
}

// finishAgent runs on the UI thread; cancellation wins over a result. Edits the
// agent made before it stopped stay in their designs and remain undoable.
func (a *editorApp) finishAgent(ctx context.Context, conversation *agentConversation, token, summary string, err error) {
	p := &a.agent
	if p.closed {
		return
	}
	p.running, p.cancel, p.turn = false, nil, ""
	changed := appTools.endTurn(token)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	text := summary
	switch {
	case errors.Is(err, context.Canceled):
		text = "Stopped before finishing."
	case err != nil:
		text = "The agent stopped: " + err.Error()
	case text == "":
		text = "Done."
	}
	if len(changed) > 0 {
		names := make([]string, len(changed))
		for i, path := range changed {
			names[i] = filepath.Base(path)
		}
		text += "\nChanged " + strings.Join(names, ", ") + ". Undo reverts each design's changes in one step."
	}
	p.notice = ""
	conversation.messages = append(conversation.messages, agentMessage{"Agent", text})
	a.sess.refresh()
}

func buildAgentPrompt(path string, project *projects.Project, system *pen.DesignSystemContext, messages []agentMessage, request string) (string, error) {
	transcript, err := json.Marshal(messages)
	if err != nil {
		return "", err
	}
	var info strings.Builder
	fmt.Fprintf(&info, "Current design: %s\n", path)
	if project != nil {
		fmt.Fprintf(&info, "Project: %s (%s)\n", project.Name, project.Path)
	} else {
		info.WriteString("Project: none. This design is outside a Penpoc project, so create_design is unavailable.\n")
	}
	if system != nil && system.Title != "" {
		fmt.Fprintf(&info, "Design system: %q. Pass it as designSystem to create_design.\n", system.Title)
	}
	prompt := agent.Instructions + "\n\n" + info.String() + "Previous conversation:\n" + string(transcript) + "\nUser request:\n" + request
	if len(prompt) > agent.Limit {
		return "", errors.New("The conversation exceeds the agent's 16 MiB input limit. Shorten the request or start a new conversation.")
	}
	return prompt, nil
}
