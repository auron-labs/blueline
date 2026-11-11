package editor

// The agent edits designs through Maquette's MCP tools. Each turn's edits are
// grouped per design by the tool host (see tools.Host).

import (
	"context"
	"errors"
	"fmt"
	"maquette/internal/agent"
	"maquette/internal/errreport"
	"maquette/internal/tools"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// agentMarkdown renders the agent's replies. Its selection belongs to the
// transcript, so text can be selected across messages.
var agentMarkdown = markdown.Options{ShareSelection: true}

type agentMessage struct {
	Role  string      `json:"role"`
	Text  string      `json:"text"`
	Steps []agentStep `json:"-"` // what the agent said and did before its closing message
}

// agentStep is one thing the agent did during a turn: say something (text) or call a tool.
type agentStep struct {
	text     string
	call     *agent.Call
	expanded bool // a failed call's full error is shown
}
type agentConversation struct {
	id               string
	dir              string // where it is saved; empty when it is not kept
	created, updated time.Time
	messages         []agentMessage
	scroll           ui.ScrollState
}
type agentPanel struct {
	prompt, selected, provider, notice string
	attachments                        []tools.Attachment
	droppedSelection                   string      // selectionKey the person removed from the composer
	skill                              *agentSkill // chosen for the next request
	skillMenu                          bool        // opened with the control rather than a typed "/"
	skillDismissed                     string      // prompt for which Esc closed the typed menu
	skillIndex                         int         // highlighted menu row
	conversations                      []*agentConversation
	scope                              string // folder the conversations are saved in
	historyOpen                        bool
	providers                          []agent.Provider
	discovering                        bool
	discoveryNotice                    string
	running                            bool
	started                            time.Time
	cancel                             context.CancelFunc
	turn                               string             // tool host token of the running turn
	live                               []agentStep        // activity of the running turn so far
	options                            agent.Options      // models and efforts of the selected provider
	optionsFor                         string             // provider whose options are loaded or loading
	pending                            []*agentPermission // questions the running turn waits on
	closed                             bool
}

// apply adds provider activity to the running turn: text continues the last
// message, and a call updates the step with the same ID.
func (p *agentPanel) apply(event agent.Event) {
	if call := event.Call; call != nil {
		for i := range p.live {
			if step := &p.live[i]; step.call != nil && step.call.ID == call.ID {
				step.call = step.call.Merge(*call)
				return
			}
		}
		p.live = append(p.live, agentStep{call: call})
		return
	}
	if last := len(p.live) - 1; last >= 0 && p.live[last].call == nil && !event.NewMessage {
		p.live[last].text += event.Text
		return
	}
	p.live = append(p.live, agentStep{text: event.Text})
}

func (c *agentConversation) promptMessages() []tools.Message {
	messages := make([]tools.Message, len(c.messages))
	for i, m := range c.messages {
		messages[i] = tools.Message{Role: m.Role, Text: m.Text}
	}
	return messages
}

func (p *agentPanel) conversation() *agentConversation {
	if conversation := p.find(p.selected); conversation != nil {
		return conversation
	}
	p.newConversation()
	return p.find(p.selected)
}

func (p *agentPanel) find(id string) *agentConversation {
	for _, conversation := range p.conversations {
		if conversation.id == id {
			return conversation
		}
	}
	return nil
}

func (p *agentPanel) newConversation() {
	discardPasted(p.attachments)
	p.prompt, p.attachments, p.notice, p.skill, p.skillMenu, p.historyOpen = "", nil, "", nil, false, false
	for _, conversation := range p.conversations {
		if len(conversation.messages) == 0 {
			p.selected = conversation.id
			return
		}
	}
	conversation := &agentConversation{id: newConversationID(), dir: p.scope, created: time.Now()}
	conversation.updated = conversation.created
	p.conversations = append(p.conversations, conversation)
	p.selected = conversation.id
}

func (a *editorApp) agentView(c *ui.Context) {
	a.syncAgentScope()
	p, colors := a.panel(), appPalette(c)
	conversation := p.conversation()
	busy := !p.running && a.agentBusyElsewhere()
	panel := ui.Column(c).Grow(1).FillWidth()
	// Claiming the drop here keeps it from also reaching the window's import handler.
	if dropped := panel.DroppedFiles(); len(dropped) > 0 && !p.running {
		p.notice = p.addAttachments(dropped)
	}
	fileOver := panel.FileDragOver()
	panel.Children(func() {
		if a.cv.Doc.DesignSystem() == nil {
			ui.Column(c).FillWidth().Padding(12, 12, 0).Children(func() { a.designSystemLink(c) })
		}
		a.conversationMenu(c, colors)
		// The transcript follows new activity unless the user scrolled up from its end.
		if conversation.scroll.Y >= conversation.scroll.MaxY {
			conversation.scroll.Y = math.MaxFloat32
		}
		ui.Scroll(c.Key("agent-transcript-" + conversation.id)).TrackScroll(&conversation.scroll).Grow(1).FillWidth().Padding(16).Children(func() {
			// One selection across the whole transcript, so text can be copied from any message.
			ui.Column(c).FillWidth().Gap(14).Selectable().Children(func() {
				if len(conversation.messages) == 0 {
					ui.Column(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(40, 8, 0).Children(func() {
						ui.Row(c).Size(48, 48).Radius(10).Background(colors.subtle).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
							components.Icon(c, lucide.Sparkles()).Size(24, 24).TextColor(colors.accent)
						})
						components.Text(c, "Design with your agent").Bold().FontSize(16)
						components.Text(c, "Describe what to design. The agent works in this project through Maquette's tools; every change can be undone.").FontSize(13).Wrap().TextAlign(ui.Center).TextColor(colors.muted)
					})
				}
				for i, message := range conversation.messages {
					ui.Column(c.Key(fmt.Sprintf("message-%d", i))).FillWidth().Gap(6).Children(func() {
						if message.Role == "You" {
							ui.Column(c).FillWidth().AlignItems(ui.End).Children(func() {
								ui.Column(c).MaxWidth(280).Padding(10).Radius(10).Background(colors.subtle).Border(1, colors.accent).Children(func() {
									components.Text(c, message.Text).FontSize(14).Wrap()
								})
							})
						} else {
							agentCaption(c, colors)
							agentSteps(c, message.Steps, fmt.Sprintf("message-%d", i), colors)
							markdown.View(c, message.Text, &agentMarkdown).FillWidth()
						}
					})
				}
				if p.running {
					c.After(time.Second)
					agentSteps(c, p.live, "live", colors)
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						components.Icon(c, lucide.Loader()).Size(14, 14).TextColor(colors.muted)
						components.Text(c, fmt.Sprintf("Working · %ds", int(time.Since(p.started).Seconds()))).FontSize(12).TextColor(colors.muted).Unselectable()
					})
				}
			})
		})
		ui.Column(c).Padding(12).Gap(8).Children(func() {
			// Pinned above the composer so the question stays in view while the transcript scrolls.
			a.agentPermissionCard(c, colors)
			if busy {
				components.Text(c, "An agent is already working in this project. Send is available when it finishes.").Wrap().FontSize(12).TextColor(colors.muted)
			}
			if p.notice != "" {
				components.Text(c, p.notice).Wrap().FontSize(12).TextColor(colors.muted)
			}
			if layers := a.agentSelection(); len(layers) > 0 && !p.running {
				ui.Row(c).Gap(6).Children(func() {
					components.Text(c, "Selected: "+summarizeLayers(layers)).Grow(1).Wrap().FontSize(12)
					components.Button(c, "×", components.ButtonSecondary).Label("Remove selection from request").OnClick(func() { p.droppedSelection = selectionKey(a.cv.Sel) })
				})
			}
			for _, attachment := range p.attachments {
				ui.Row(c.Key("attachment-" + attachment.Path)).Gap(6).Children(func() {
					components.Text(c, attachment.Name()).Grow(1).Wrap().FontSize(12)
					components.Button(c, "×", components.ButtonSecondary).Label("Remove " + attachment.Name()).Disabled(p.running).OnClick(func() {
						p.attachments = slices.DeleteFunc(p.attachments, func(other tools.Attachment) bool { return other.Path == attachment.Path })
						discardPasted([]tools.Attachment{attachment})
					})
				})
			}
			if p.skill != nil {
				ui.Row(c).Gap(6).Children(func() {
					components.Text(c, "Skill: "+p.skill.name).Grow(1).Wrap().FontSize(12)
					components.Button(c, "×", components.ButtonSecondary).Label("Remove skill from request").Disabled(p.running).OnClick(func() { p.skill = nil })
				})
			}
			if p.skillMenuOpen() {
				a.skillMenuView(c, colors)
			}
			composer := ui.Column(c).Padding(10).Radius(10).Gap(8).Background(colors.raised)
			if fileOver {
				composer.Border(2, colors.accent)
			} else {
				composer.Border(1, colors.border)
			}
			composer.Children(func() {
				ui.TextArea(c.Key("agent-prompt"), &p.prompt).Height(70).FillWidth().Placeholder("Ask the agent to design something, or type / for skills… (⌘/Ctrl+Enter to send)").Label("Message to agent").Disabled(p.running).OnTextKey(a.composerKey).OnPaste(p.pasteIntoPrompt)
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					outlinedIconButton(c.Key("attach"), colors, lucide.Plus(), "Attach files").Disabled(p.running || a.win == nil).OnClick(a.attachAgentFiles)
					outlinedIconButton(c.Key("skill"), colors, lucide.Slash(), "Choose skill").Disabled(p.running).OnClick(func() { p.skillMenu = !p.skillMenu })
					ui.Spacer(c).Grow(1)
					if p.running {
						components.Button(c, "Stop", components.ButtonSecondary).Label("Cancel agent").OnClick(func() {
							if p.cancel != nil {
								p.cancel()
								p.pending = nil
								p.notice = "Stopping…"
							}
						})
					} else {
						components.IconButton(c, lucide.ArrowUp(), "Send to agent", components.IconButtonPlain).Size(28, 28).Radius(6).Background(colors.accent).TextColor(c.Theme().AccentText).Disabled(a.win == nil || a.sendBlocked()).OnClick(a.startAgent)
					}
				})
			})
			names := make([]string, len(p.providers))
			for i, provider := range p.providers {
				names[i] = provider.Name
			}
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				ui.Select(c.Key("agent-provider"), &p.provider, names).Grow(1).MinWidth(0).Label("Local agent").Disabled(p.running || p.discovering || len(names) == 0).OnChange(a.loadAgentOptions)
				components.Button(c, "↻", components.ButtonSecondary).Label("Refresh local agents").Disabled(p.running || p.discovering || a.win == nil).OnClick(a.refreshAgentProviders)
			})
			a.agentOptionSelectors(c)
			if p.discovering {
				components.Text(c, "Looking for local agents…").Wrap().FontSize(12).TextColor(colors.muted)
			} else if p.discoveryNotice != "" {
				components.Text(c, p.discoveryNotice).Wrap().FontSize(12).TextColor(colors.muted)
			}
		})
	})
}

// cancelAgent runs when a's window closes. The panel and its running turn
// are shared by the windows of a project, so they stop with the last one.
func (a *editorApp) cancelAgent() {
	for _, other := range editorApps {
		if other != a && other.panel() == a.panel() {
			return
		}
	}
	a.panel().closed = true
	if a.panel().cancel != nil {
		a.panel().cancel()
	}
	if a.panel().turn != "" {
		appTools.EndTurn(a.panel().turn)
		a.panel().turn = ""
	}
}

// agentBusyElsewhere reports whether another window's agent is already
// working in this window's project; a project runs one agent at a time.
func (a *editorApp) agentBusyElsewhere() bool {
	return a.doc != nil && appTools.ProjectBusy(a.activeProject(), a.doc.Path())
}

// sendBlocked reports whether the panel cannot start a turn now: the prompt is
// empty, no agent is chosen or still being found, or this project already has
// a turn running.
func (a *editorApp) sendBlocked() bool {
	p := a.panel()
	_, hasProvider := p.selectedProvider()
	return strings.TrimSpace(p.prompt) == "" || !hasProvider || p.discovering || p.running || a.agentBusyElsewhere()
}

// composerKey sends on Cmd/Ctrl+Enter with the same guards as the send
// button; plain Enter stays a newline (or picks a skill, see skillMenuKey).
func (a *editorApp) composerKey(k ui.TextKey) bool {
	if k.Key == ui.KeyEnter && k.Mods&(ui.Cmd|ui.Ctrl) != 0 {
		if a.win != nil && !a.sendBlocked() {
			a.startAgent()
		}
		return true
	}
	return a.skillMenuKey(k)
}

func (a *editorApp) startAgent() {
	p := a.panel()
	if p.running || p.discovering || p.closed || a.win == nil || strings.TrimSpace(p.prompt) == "" {
		return
	}
	a.syncAgentScope()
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
	project := a.activeProject()
	dir := a.agentWorkDir()
	conversation := p.conversation()
	request := strings.TrimSpace(p.prompt)
	layers := a.agentSelection()
	skill, err := a.skillPrompt(p.skill)
	if err != nil {
		p.notice = err.Error()
		return
	}
	images, attached, err := tools.ReadAttachments(p.attachments)
	if err != nil {
		p.notice = err.Error()
		return
	}
	model, effort := p.selection()
	ctx, cancel := context.WithCancel(context.Background())
	// The turn's windows share the panel; redraw them all, as the one that
	// started the turn may be hidden behind another tab or closed.
	update := func(fn func()) {
		a.win.Update(func() {
			fn()
			for w, other := range editorApps {
				if other.panel() == p {
					w.Invalidate()
				}
			}
		})
	}
	var token string
	token, req, err := appTools.StartTurn(ctx, tools.TurnStart{
		Project: project, Design: path, System: a.cv.Doc.DesignSystemContext(), Libraries: a.cv.Doc.LibraryContexts(), WorkDir: dir,
		Messages: conversation.promptMessages(), Request: request + attached, Selection: selectionPrompt(layers), Skill: skill,
		Images: images, Model: model, Effort: effort,
		Permit: func(ctx context.Context, request agent.Permission) (agent.Decision, error) {
			return a.askAgentPermission(ctx, update, token, request)
		},
		OnEvent: func(event agent.Event) {
			update(func() {
				if !p.closed && p.turn == token {
					p.apply(event)
				}
			})
		},
	})
	if err != nil {
		cancel()
		p.notice = err.Error()
		return
	}
	shown := request
	if len(layers) > 0 {
		shown += "\nSelection: " + summarizeLayers(layers)
	}
	if p.skill != nil {
		shown += "\nSkill: " + p.skill.name
	}
	if len(p.attachments) > 0 {
		shown += "\nAttached: " + attachmentNames(p.attachments)
	}
	conversation.messages = append(conversation.messages, agentMessage{Role: "You", Text: shown})
	conversation.save()
	sent := p.attachments
	p.prompt, p.attachments, p.notice, p.skill, p.skillMenu = "", nil, "", nil, false
	p.cancel, p.running, p.started, p.turn, p.live = cancel, true, time.Now(), token, nil
	go func() {
		defer errreport.Recover()
		defer discardPasted(sent)
		summary, err := provider.Run(ctx, req)
		update(func() {
			defer cancel()
			a.finishAgent(ctx, conversation, token, summary, err)
		})
	}()
}

func (a *editorApp) agentWorkDir() string {
	if project := a.activeProject(); project != nil {
		return project.Path
	}
	return filepath.Dir(a.doc.Path())
}

// finishAgent runs on the UI thread; cancellation wins over a result. Edits the
// agent made before it stopped stay in their designs and remain undoable.
func (a *editorApp) finishAgent(ctx context.Context, conversation *agentConversation, token, summary string, err error) {
	p := a.panel()
	if p.closed {
		return
	}
	steps := p.live
	p.running, p.cancel, p.turn, p.live, p.pending = false, nil, "", nil, nil
	appTools.EndTurn(token)
	// Other windows in the project were waiting on this turn; nothing else
	// would redraw them to enable their Send.
	appTools.InvalidateSessions()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	text := summary
	if err == nil {
		// The agent's closing message is its last one; earlier ones stay with the steps.
		text, steps = closingMessage(steps, summary)
	}
	switch {
	case errors.Is(err, context.Canceled):
		text = "Stopped before finishing."
	case err != nil:
		errreport.Capture(err)
		// The provider's process log is for the error report, not the transcript.
		shown := err
		if diagnostic := (*agent.DiagnosticError)(nil); errors.As(err, &diagnostic) {
			shown = diagnostic.Err
		}
		text = "The agent stopped: " + shown.Error()
	case text == "":
		text = "Done."
	}
	p.notice = ""
	conversation.messages = append(conversation.messages, agentMessage{Role: "Agent", Text: text, Steps: steps})
	conversation.save()
	if !errors.Is(err, context.Canceled) {
		p.notifyAgent("The agent has finished", text)
	}
}

// closingMessage splits a finished turn into its closing message and the
// steps before it. With no streamed text it is the provider's summary.
func closingMessage(steps []agentStep, summary string) (string, []agentStep) {
	if last := len(steps) - 1; last >= 0 && steps[last].call == nil {
		return strings.TrimSpace(steps[last].text), steps[:last]
	}
	for _, step := range steps {
		if step.call == nil {
			// The turn spoke but ended on a tool call; the summary would repeat it.
			return "", steps
		}
	}
	return summary, steps
}
