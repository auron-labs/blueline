// Package editor is Blueline's design editor: the document canvas and its
// tools, the agent conversation, and the app shell that hosts them.
package editor

// The agent edits designs through Blueline's MCP tools. Each turn's edits are
// grouped per design by the tool host (see toolhost.Host).

import (
	"blueline/internal/agent"
	"blueline/internal/applog"
	"blueline/internal/toolhost"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/logging"
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type agentMessage struct {
	Role  string      `json:"role"`
	Text  string      `json:"text"`
	Steps []agentStep `json:"-"` // what the agent said and did before its closing message
	// Changed holds the designs the turn changed. Only the latest turn keeps it.
	Changed []string      `json:"-"`
	took    time.Duration // how long the agent worked on the turn; zero when unknown
	open    bool          // the turn's steps are shown
	copied  time.Time     // when the message was last copied
	at      time.Time     // when the message was sent; zero in older saved conversations
}

// agentStep is one thing the agent did during a turn: say something (text),
// think (a thought) or call a tool.
type agentStep struct {
	text    string
	thought bool // text is the agent's reasoning
	call    *agent.Call
	// A thought is timed from the agent's previous activity until its next; a
	// sub-agent from when it started until it finished.
	started  time.Time
	took     time.Duration
	thinking bool // the thought is still arriving
	toggled  bool // the person flipped whether the step's details show
}
type agentConversation struct {
	id               string
	dir              string // where it is saved; empty when it is not kept
	created, updated time.Time
	messages         []agentMessage
	scroll           ui.ScrollState
	// session is the provider's session for the conversation, kept so that
	// the next turn continues it rather than starting over; sessionProvider
	// is the provider it belongs to.
	session, sessionProvider string
	token                    string // this run's tool host token for the conversation's turns
}
type agentPanel struct {
	prompt, selected, provider, notice string
	attachments                        []toolhost.Attachment
	pasting                            int         // pasted images still being prepared
	draft                              int         // counts discarded drafts, so a late paste is dropped
	droppedSelection                   string      // selectionKey the person removed from the composer
	skill                              *agentSkill // chosen for the next request
	skillMenu                          bool        // opened with the control rather than a typed "/"
	skillDismissed                     string      // prompt for which Esc closed the typed menu
	skillIndex                         int         // highlighted menu row
	mentions                           []string    // paths chosen from the @ menu for the next request
	mentionFiles                       []mentionCandidate
	mentionOpen                        bool
	mentionDismissed                   string // prompt for which Esc closed the @ menu
	mentionIndex                       int
	caret                              int // caret of the message field when it was last built, in runes
	recall                             promptRecall
	completion                         *promptEdit
	conversations                      []*agentConversation
	scope                              string // folder the conversations are saved in
	historyOpen                        bool
	modelOpen                          bool   // the model and reasoning menu
	modelFocus                         bool   // the menu moves the keyboard focus on its next build
	modelColumn                        int    // column of the menu that holds it
	modelQuery                         string // the menu's search text
	modelShownQuery                    string // modelQuery the highlight was last reset for
	modelCursor                        int    // index of the highlighted model among the listed ones, -1 to start at the chosen one
	modelHover                         string // row the pointer last entered, so resting on one does not fight the arrow keys
	modelReveal                        bool   // the highlighted row scrolls into view on the next build
	providers                          []agent.Provider
	discovering                        bool
	discoveryNotice                    string
	running                            bool
	cancel                             context.CancelFunc
	turn                               string             // tool host token of the running turn
	live                               []agentStep        // activity of the running turn so far
	started, activity                  time.Time          // when the running turn started and last reported activity
	escaped                            time.Time          // when Esc was last pressed in the message field of the running turn
	options                            agent.Options      // models and efforts of the selected provider
	optionsFor                         string             // provider whose options are loaded or loading
	loadingOptions                     bool               // the provider is still reporting its models
	pending                            []*agentPermission // questions the running turn waits on
	closed                             bool
}

// apply adds provider activity reported at the given time to the running
// turn: text continues the last message or thought, and a call updates the
// step with the same ID. Any other activity ends the thought in progress.
func (p *agentPanel) apply(event agent.Event, at time.Time) {
	last := len(p.live) - 1
	continues := event.Call == nil && !event.NewMessage && last >= 0 && p.live[last].call == nil && p.live[last].thought == event.Thought
	if !continues {
		p.endThought(at)
	}
	since := p.activity
	p.activity = at
	if call := event.Call; call != nil {
		for i := range p.live {
			if step := &p.live[i]; step.call != nil && step.call.ID == call.ID {
				step.call = step.call.Merge(*call)
				if step.call.Subagent && step.call.Status != agent.ToolRunning && step.took == 0 {
					step.took = at.Sub(step.started)
				}
				return
			}
		}
		p.live = append(p.live, agentStep{call: call, started: at})
		return
	}
	if continues {
		p.live[last].text += event.Text
		return
	}
	p.live = append(p.live, agentStep{text: event.Text, thought: event.Thought, thinking: event.Thought, started: since})
}

// endThought times the running turn's thought in progress, if any, as ending at.
func (p *agentPanel) endThought(at time.Time) {
	if last := len(p.live) - 1; last >= 0 && p.live[last].thinking {
		step := &p.live[last]
		// A finished thought starts collapsed, whatever was done to it while it arrived.
		step.thinking, step.took, step.toggled = false, at.Sub(step.started), false
	}
}

// turnToken identifies the conversation to the tool host. A kept agent session
// launches its MCP server once, so every turn of the conversation uses it.
func (c *agentConversation) turnToken() string {
	if c.token == "" {
		c.token = newConversationID()
	}
	return c.token
}

// sessionFor is the provider session to continue, if it is the provider's own.
func (c *agentConversation) sessionFor(provider string) string {
	if c.sessionProvider != provider {
		return ""
	}
	return c.session
}

// endSession shuts down the agent session kept for the conversation; the
// provider can resume it later from its ID.
func (c *agentConversation) endSession() { closeAgentSession(c.id) }

func (c *agentConversation) promptMessages() []toolhost.Message {
	messages := make([]toolhost.Message, len(c.messages))
	for i, m := range c.messages {
		messages[i] = toolhost.Message{Role: m.Role, Text: m.Text}
	}
	return messages
}

// endSession shuts down the selected conversation's agent session, for when
// the provider or model it was started with changes.
func (p *agentPanel) endSession() {
	if current := p.find(p.selected); current != nil {
		current.endSession()
	}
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
	p.endSession()
	discardPasted(p.attachments)
	p.draft++
	p.prompt, p.attachments, p.notice, p.skill, p.skillMenu, p.historyOpen = "", nil, "", nil, false, false
	p.mentions = nil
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
	p, colors := a.panel(), appAgentPalette(c)
	conversation := p.conversation()
	busy := !p.running && a.agentBusyElsewhere()
	panel := ui.Column(c).Grow(1).FillWidth().Background(colors.bg)
	// Claiming the drop here keeps it from also reaching the window's import handler.
	if dropped := panel.DroppedFiles(); len(dropped) > 0 && !p.running {
		p.notice = p.addAttachments(dropped)
	}
	fileOver := panel.FileDragOver()
	panel.Children(func() {
		a.agentDesignSystem(c, colors)
		a.conversationMenu(c, colors)
		if p.historyOpen {
			a.conversationList(c, colors)
		} else {
			a.agentTranscript(c, colors, conversation)
		}
		ui.Column(c).FillWidth().Padding(0, 8, 8).Gap(8).Children(func() {
			if busy {
				components.Text(c, "An agent is already working in this project. Send is available when it finishes.").Wrap().FontSize(12).TextColor(colors.muted)
			}
			if p.notice != "" {
				components.Text(c, p.notice).Wrap().FontSize(12).TextColor(colors.muted)
			}
			a.agentComposer(c, colors, fileOver)
			a.agentProviderRow(c, colors)
			if p.discovering {
				components.Text(c, "Looking for local agents…").Wrap().FontSize(12).TextColor(colors.muted)
			} else if p.discoveryNotice != "" {
				components.Text(c, p.discoveryNotice).Wrap().FontSize(12).TextColor(colors.muted)
			}
		})
	})
}

// agentSuggestions start an empty conversation; choosing one fills the
// composer.
var agentSuggestions = []struct {
	prompt string
	icon   func() *ui.SVG
}{
	{"Design a settings screen", lucide.LayoutDashboard},
	{"Review this design for issues", lucide.ScanSearch},
	{"Build a design system from code", lucide.Code},
}

// writeMessageText puts a message on the clipboard; tests replace it. Not
// c.WriteClipboard: on X11 that does not replace data written through
// mygo.Clipboard (Copy as PNG / HTML).
var writeMessageText = mygo.Clipboard.WriteText

// agentMessageFooter is a message's copy button and when it was sent, with the
// button on the side the message is aligned to.
func agentMessageFooter(c *ui.Context, colors agentPalette, message *agentMessage) {
	when := func() {
		if !message.at.IsZero() {
			components.Text(c, formatVersionTime(message.at, time.Now())).FontSize(12).TextColor(colors.muted).SingleLine()
		}
	}
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		if message.Role == "You" {
			when()
			agentCopyButton(c, colors, message)
		} else {
			agentCopyButton(c, colors, message)
			when()
		}
	})
}

// agentCopyButton copies a message's Markdown, showing a check for a moment.
func agentCopyButton(c *ui.Context, colors agentPalette, message *agentMessage) {
	const shown = 1500 * time.Millisecond
	icon, label := lucide.Copy(), "Copy message"
	if left := shown - time.Since(message.copied); left > 0 {
		icon, label = lucide.Check(), "Copied"
		c.After(left)
	}
	button := components.IconButton(c.Key("copy"), icon, label, components.IconButtonPlain).Size(24, 24).Radius(6).TextColor(colors.muted).Tooltip(label)
	if button.Clicked() {
		writeMessageText(message.Text)
		message.copied = time.Now()
	}
}

// agentTranscript is the conversation so far and, while a turn runs, its live
// activity.
func (a *editorApp) agentTranscript(c *ui.Context, colors agentPalette, conversation *agentConversation) {
	p := a.panel()
	// The transcript follows new activity unless the user scrolled up from its end.
	if conversation.scroll.Y >= conversation.scroll.MaxY {
		conversation.scroll.Y = math.MaxFloat32
	}
	ui.Scroll(c.Key("agent-transcript-"+conversation.id)).TrackScroll(&conversation.scroll).Grow(1).FillWidth().Padding(8, 16).Children(func() {
		// One selection across the whole transcript, so text can be copied from any message.
		markdownOptions := a.agentMarkdownOptions(c)
		ui.Column(c).FillWidth().Gap(16).Selectable().Children(func() {
			if len(conversation.messages) == 0 {
				ui.Column(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(24, 8, 0).Children(func() {
					ui.Row(c).Size(40, 40).Radius(10).Background(colors.raised).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						components.Icon(c, lucide.Sparkles()).Size(20, 20).TextColor(colors.accent)
					})
					components.Text(c, "Design with your agent").FontWeight(500).FontSize(14).TextColor(colors.text)
					components.Text(c, "Describe what to design. Changes can be undone.").FontSize(12).Wrap().TextAlign(ui.Center).TextColor(colors.muted)
					for _, suggestion := range agentSuggestions {
						chip := components.Button(c.Key("suggest-"+suggestion.prompt), "", components.ButtonGhost).Label(suggestion.prompt).FillWidth().Height(32).Padding(0, 12).Radius(6).Border(1, colors.outline).Justify(ui.Start)
						chip.Children(func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								components.Icon(c, suggestion.icon()).Size(14, 14).TextColor(colors.muted)
								components.Text(c, suggestion.prompt).FontSize(13).TextColor(colors.secondary).SingleLine()
							})
						})
						if chip.Clicked() {
							p.prompt = suggestion.prompt
						}
					}
				})
			}
			for i := range conversation.messages {
				message := &conversation.messages[i]
				ui.Column(c.Key(fmt.Sprintf("message-%d", i))).FillWidth().Gap(16).Children(func() {
					if message.Role == "You" {
						ui.Column(c).FillWidth().Gap(4).AlignItems(ui.End).Children(func() {
							ui.Column(c).MaxWidth(280).Padding(8, 12).Radius(10).Background(colors.raised).Children(func() {
								if text, linked := linkDesigns(message.Text, a.nav.designs, true); linked {
									markdown.View(c, text, markdownOptions).FillWidth()
								} else {
									components.Text(c, message.Text).FontSize(13).Wrap().TextColor(colors.text)
								}
							})
							agentMessageFooter(c, colors, message)
						})
					} else {
						if len(message.Steps) > 0 || message.took > 0 {
							agentWorked(c, message, colors)
						}
						// A closed turn still shows its sub-agents.
						a.agentSteps(c, message.Steps, fmt.Sprintf("message-%d", i), colors, markdownOptions, !message.open)
						// A turn that ended on a tool call has no closing message.
						if message.Text != "" {
							ui.Column(c).FillWidth().Gap(4).AlignItems(ui.Start).Children(func() {
								text, _ := linkDesigns(message.Text, a.nav.designs, false)
								markdown.View(c, text, markdownOptions).FillWidth()
								agentMessageFooter(c, colors, message)
							})
						}
						if len(message.Changed) > 0 {
							a.agentChanged(c, message.Changed, colors)
						}
					}
				})
			}
			if p.running {
				a.agentSteps(c, p.live, "live", colors, markdownOptions, false)
				a.agentPermissionCard(c, colors)
			}
		})
	})
}

// stopTurn asks the running turn to stop; its edits so far stay.
func (p *agentPanel) stopTurn() {
	if p.cancel != nil {
		p.cancel()
		p.pending = nil
		p.notice = "Stopping…"
	}
}

// doubleEscape is how soon a second Esc in the message field must follow the
// first to stop the running turn.
const doubleEscape = 500 * time.Millisecond

// escapeKey stops the running turn when Esc is pressed twice in quick
// succession, reporting whether it handled the key.
func (p *agentPanel) escapeKey(now time.Time) bool {
	if !p.running {
		return false
	}
	if !p.escaped.IsZero() && now.Sub(p.escaped) <= doubleEscape {
		p.escaped = time.Time{}
		p.stopTurn()
		return true
	}
	p.escaped = now
	return true
}

// stop ends the panel's running turn when its window closes.
func (p *agentPanel) stop() {
	p.closed = true
	if p.cancel != nil {
		p.cancel()
	}
	for _, conversation := range p.conversations {
		conversation.endSession()
	}
	if p.turn != "" {
		appTools.EndTurn(p.turn)
		p.turn = ""
	}
}

// agentBusyElsewhere reports whether another window's agent is already
// working in this window's project; a project runs one agent at a time.
func (a *editorApp) agentBusyElsewhere() bool {
	return a.doc != nil && appTools.ProjectBusy(a.activeProject(), a.doc.Path())
}

// sendBlocked reports whether the panel cannot start a turn now: the prompt is
// empty, a pasted image is not attached yet, no agent is chosen or still being
// found, or this project already has a turn running.
func (a *editorApp) sendBlocked() bool {
	p := a.panel()
	_, hasProvider := p.selectedProvider()
	return strings.TrimSpace(p.prompt) == "" || !hasProvider || p.pasting > 0 || p.discovering || p.running || a.agentBusyElsewhere()
}

// composerKey sends on Enter (or Cmd/Ctrl+Enter) with the same guards as the
// send button, unless Enter picks from the skill or @ menu. Shift+Enter breaks
// the line, continuing a list the line belongs to. Esc twice stops a running turn.
func (a *editorApp) composerKey(k ui.TextKey) bool {
	if k.Key == ui.KeyEscape && k.Mods == 0 && a.panel().escapeKey(time.Now()) {
		return true
	}
	if k.Key == ui.KeyEnter && k.Mods&(ui.Cmd|ui.Ctrl) != 0 {
		a.sendFromComposer()
		return true
	}
	if a.skillMenuKey(k) || a.mentionMenuKey(k) {
		return true
	}
	if k.Key == ui.KeyEnter {
		switch k.Mods { //nolint:exhaustive // other modifiers keep the field's own handling
		case 0:
			a.sendFromComposer()
			return true
		case ui.Shift:
			return a.panel().continueList(k.Text())
		}
	}
	return a.recallKey(k)
}

func (a *editorApp) sendFromComposer() {
	if a.win != nil && !a.sendBlocked() {
		a.startAgent()
	}
}

func (a *editorApp) startAgent() {
	p := a.panel()
	if p.running || p.pasting > 0 || p.discovering || p.closed || a.win == nil || strings.TrimSpace(p.prompt) == "" {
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
	mentionedFiles, mentionedDesigns := referencedMentions(dir, p.mentions, request, p.attachments)
	images, attached, err := toolhost.ReadAttachments(append(slices.Clone(p.attachments), mentionedFiles...))
	if err != nil {
		p.notice = err.Error()
		return
	}
	model, effort := p.selection()
	ctx, cancel := context.WithCancel(context.Background())
	update := a.win.Update
	var token string
	token, req, err := appTools.StartTurn(ctx, toolhost.TurnStart{
		Project: project, Design: path, System: a.cv.Doc.DesignSystemContext(), Libraries: a.cv.Doc.LibraryContexts(), WorkDir: dir,
		Messages: conversation.promptMessages(), Request: request + attached + designReferences(mentionedDesigns), Selection: selectionPrompt(layers), Skill: skill,
		Images: images, Model: model, Effort: effort,
		Conversation: conversation.id, SessionID: conversation.sessionFor(provider.Name), Token: conversation.turnToken(),
		OnSession: func(id string) {
			update(func() {
				conversation.session, conversation.sessionProvider = id, provider.Name
				conversation.save(ctx)
			})
		},
		Permit: func(ctx context.Context, request agent.Permission) (agent.Decision, error) {
			return a.askAgentPermission(ctx, update, token, request)
		},
		OnEvent: func(event agent.Event) {
			at := time.Now()
			update(func() {
				shown := !p.closed && p.turn == token
				slog.Debug("agent event", "turn", token, "shown", shown, "event", applog.JSON{V: event})
				if shown {
					p.apply(event, at)
				}
			})
		},
	})
	if err != nil {
		cancel()
		p.notice = err.Error()
		return
	}
	slog.Debug("agent turn started", "turn", token, "provider", provider.Name, "model", model, "effort", effort, "session", conversation.sessionFor(provider.Name), "request", request)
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
	conversation.messages = append(conversation.messages, agentMessage{Role: "You", Text: shown, at: time.Now()})
	conversation.save(ctx)
	sent := p.attachments
	// The turn shows in the transcript, where it may ask for permission.
	p.prompt, p.attachments, p.notice, p.skill, p.skillMenu, p.historyOpen = "", nil, "", nil, false, false
	p.mentions = nil
	p.cancel, p.running, p.turn, p.live = cancel, true, token, nil
	p.started = time.Now()
	p.activity = p.started
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.startAgent", "editor")
		defer discardPasted(sent)
		summary, err := runAgent(ctx, provider, req)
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
	now := time.Now()
	p.endThought(now)
	steps, took := p.live, now.Sub(p.started)
	slog.Debug("agent turn finished", "turn", token, "took", took, "error", err, "summary", summary)
	p.running, p.cancel, p.turn, p.live, p.pending = false, nil, "", nil, nil
	changed := appTools.EndTurn(token)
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
		logging.ReportUnexpected(ctx, slog.Default(), "editorApp.finishAgent", "editor", err)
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
	for i := range conversation.messages {
		conversation.messages[i].Changed = nil
	}
	conversation.messages = append(conversation.messages, agentMessage{Role: "Agent", Text: text, Steps: steps, Changed: changed, took: took, at: now})
	conversation.save(ctx)
	if !errors.Is(err, context.Canceled) {
		a.notifyAgent("The agent has finished", text)
		a.space.markUnseenReply()
	}
}

// closingMessage splits a finished turn into its closing message and the
// steps before it. With no streamed text it is the provider's summary.
func closingMessage(steps []agentStep, summary string) (string, []agentStep) {
	if last := len(steps) - 1; last >= 0 && steps[last].said() {
		return strings.TrimSpace(steps[last].text), steps[:last]
	}
	for _, step := range steps {
		if step.said() {
			// The turn spoke but ended on a tool call; the summary would repeat it.
			return "", steps
		}
	}
	return summary, steps
}

// said reports whether the step is a message to the person.
func (s agentStep) said() bool { return s.call == nil && !s.thought }
