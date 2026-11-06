package editor

// The agent proposes a whole document through a local harness. Only the
// editor's UI thread can validate and commit that proposal as one undo step.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"

	"penpoc/internal/agent"
	"penpoc/internal/history"
	"penpoc/internal/pen"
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
				components.Text(c, "Describe a change to this document. Choose a local agent below; applied changes can be undone.").Wrap().TextColor(colors.muted)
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
				components.Text(c, "Generating and validating document changes…").Wrap().TextColor(colors.muted)
			}
		})
		ui.Column(c).Padding(12).Gap(8).Children(func() {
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
						components.Button(c, "↑", components.ButtonPrimary).Label("Send to agent").Disabled(strings.TrimSpace(p.prompt) == "" || a.win == nil || !hasProvider || p.discovering).OnClick(a.startAgent)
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
	snapshot, err := a.sess.doc.Bytes()
	if err != nil {
		p.notice = err.Error()
		return
	}
	if a.doc != nil {
		recordVersion(a.doc.Path(), snapshot, history.BeforeAgent)
	}
	conversation := p.conversation()
	request := strings.TrimSpace(p.prompt)
	prompt, err := buildAgentPrompt(a.sess.doc, snapshot, conversation.messages, request)
	if err != nil {
		p.notice = err.Error()
		return
	}
	shown := request
	if p.attachment != "" {
		shown += "\nReference: " + filepath.Base(p.attachment)
	}
	conversation.messages = append(conversation.messages, agentMessage{"You", shown})
	attachment, dir := p.attachment, a.sess.doc.Dir()
	original := a.sess.doc
	p.prompt, p.attachment, p.notice = "", "", ""
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel, p.running, p.started = cancel, true, time.Now()
	requestState := agentRequest{ctx, conversation, original, snapshot, dir}
	win := a.win
	go func() {
		reply, err := provider.Run(ctx, prompt, attachment)
		var candidate *pen.Document
		if err == nil {
			candidate, err = agent.ParseDocument(reply.Document, snapshot, dir)
		}
		win.Update(func() {
			defer cancel()
			a.finishAgent(requestState, reply, candidate, err)
		})
	}()
}

type agentRequest struct {
	ctx          context.Context
	conversation *agentConversation
	document     *pen.Document
	snapshot     []byte
	dir          string
}

// finishAgent runs on the UI thread; cancellation and reloads win over a result.
func (a *editorApp) finishAgent(request agentRequest, reply agent.Reply, candidate *pen.Document, err error) {
	p := &a.agent
	if p.closed {
		return
	}
	p.running, p.cancel = false, nil
	if request.ctx.Err() != nil {
		err = request.ctx.Err()
	}
	if err == nil && a.sess.doc != request.document {
		err = errors.New("The document was reloaded while the agent worked. No changes applied; send the request again.")
	}
	changed := false
	if err == nil {
		changed, err = agent.ApplyDocument(a.sess.ws, request.snapshot, request.dir, candidate)
	}
	text := reply.Summary
	if err != nil {
		if errors.Is(err, context.Canceled) {
			text = "Canceled. No document changes applied."
		} else {
			text = "Could not apply changes: " + err.Error()
		}
	} else {
		if changed {
			text += "\nApplied as one undo step."
		} else {
			text += "\nNo document changes were needed."
		}
		a.sess.refresh()
	}
	p.notice = ""
	request.conversation.messages = append(request.conversation.messages, agentMessage{"Agent", text})
}

func buildAgentPrompt(d *pen.Document, snapshot []byte, messages []agentMessage, request string) (string, error) {
	transcript, err := json.Marshal(messages)
	if err != nil {
		return "", err
	}
	catalogue, err := json.Marshal(d.DesignSystemContext())
	if err != nil {
		return "", err
	}
	prompt := agent.Instructions + "\nDesign system catalogue:\n" + string(catalogue) + "\nPrevious conversation:\n" + string(transcript) + "\nCurrent document:\n" + string(snapshot) + "\nUser request:\n" + request
	// Count the exact text shared by Codex and ACP, including instructions and catalogue.
	if len(prompt) > agent.Limit {
		return "", errors.New("Document, design system and conversation exceed the agent's 16 MiB input limit. Shorten the request or start a new conversation.")
	}
	return prompt, nil
}
