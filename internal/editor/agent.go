// Package editor is Blueline's design editor: the document canvas and its
// tools, the agent conversation, and the app shell that hosts them.
package editor

// The agent edits designs through Blueline's MCP tools. Each turn's edits are
// grouped per design by the tool host (see toolhost.Host).

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/applog"
	"blueline/internal/toolhost"
	"context"
	"fmt"
	"log/slog"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/markdown"
)

// agentConversation is a conversation as the panel shows it.
type agentConversation struct {
	agentchat.Conversation
	scroll *ui.ScrollState // made with the first view of the conversation
	token  string          // this run's tool host token for the conversation's turns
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
	skillShownQuery                    string      // query the highlight belongs to
	skillHover                         string      // key of the menu row under the pointer
	skillReveal                        bool        // the keys or a new query moved the highlight
	focusPrompt                        bool        // a menu action hands the keyboard back to the message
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
	usageOpen                          bool   // the usage popover behind the composer's meter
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
	turnID                             string         // tool host token of the running turn
	turn                               agentchat.Turn // the running turn
	escaped                            time.Time      // when Esc was last pressed in the message field of the running turn
	options                            agent.Options  // models and efforts of the selected provider
	optionsFor                         string         // provider whose options are loaded or loading
	loadingOptions                     bool           // the provider is still reporting its models
	closed                             bool
}

// turnToken identifies the conversation to the tool host. A kept agent session
// launches its MCP server once, so every turn of the conversation uses it.
func (c *agentConversation) turnToken() string {
	if c.token == "" {
		c.token = agentchat.NewID()
	}
	return c.token
}

// scrollState is where the conversation's transcript is scrolled, kept as the
// person switches between conversations.
func (c *agentConversation) scrollState() *ui.ScrollState {
	if c.scroll == nil {
		c.scroll = ui.NewScrollState()
	}
	return c.scroll
}

// endSession shuts down the agent session kept for the conversation; the
// provider can resume it later from its ID.
func (c *agentConversation) endSession() { closeAgentSession(c.ID) }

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
		if conversation.ID == id {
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
		if len(conversation.Messages) == 0 {
			p.selected = conversation.ID
			return
		}
	}
	conversation := &agentConversation{ID: agentchat.NewID(), Dir: p.scope, Created: time.Now()}
	conversation.Updated = conversation.Created
	p.conversations = append(p.conversations, conversation)
	p.selected = conversation.ID
}

func (a *editorApp) agentView() {
	p, colors := a.panel(), agentColors
	dragging := ui.NewSignal(false)
	panel := ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.Background(colors.bg))
	// Claiming the drop here keeps it from also reaching the window's import handler.
	panel.OnFileDrop(func(files []string) {
		if !p.running {
			p.notice = p.addAttachments(files)
		}
		changed()
	}).OnFileDragOver(dragging.Set)
	panel.Children(func() {
		current := live(func() string {
			a.syncAgentScope()
			return p.conversation().ID
		})
		ui.DynamicOn(current, func(string) {
			a.agentDesignSystem(colors)
			a.conversationMenu(colors)
			ui.Show(live(func() bool { return p.historyOpen }), func() {
				a.conversationList(colors)
			}, func() {
				a.agentTranscript(colors, p.conversation())
			})
			ui.Column().Style(style.Width(style.Fill), style.MinHeight(0), style.Gap(8), style.Padding(0, 8, 8)).Children(func() {
				ui.Show(live(func() bool { return !p.running && a.agentBusyElsewhere() }), func() {
					components.Text("An agent is already working in this project. Send is available when it finishes.").Style(style.FontSize(12), style.TextColor(colors.muted))
				})
				ui.Show(live(func() bool { return p.notice != "" }), func() {
					ui.Text(live(func() string { return p.notice })).Style(style.FontSize(12), style.TextColor(colors.muted))
				})
				a.agentComposer(colors, dragging)
				a.agentProviderRow(colors)
				ui.Show(live(func() bool { return p.discovering }), func() {
					components.Text("Looking for local agents…").Style(style.FontSize(12), style.TextColor(colors.muted))
				}, func() {
					ui.Show(live(func() bool { return p.discoveryNotice != "" }), func() {
						ui.Text(live(func() string { return p.discoveryNotice })).Style(style.FontSize(12), style.TextColor(colors.muted))
					})
				})
			})
		})
	})
}

// agentSuggestion is a request offered to start an empty conversation;
// choosing one fills the composer.
type agentSuggestion struct {
	prompt string
	icon   func() *ui.SVG
}

// agentStart is what an empty conversation shows.
type agentStart struct {
	title, body string
	suggestions []agentSuggestion
}

var (
	designStart = agentStart{"Design with your agent", "Describe what to design. Changes can be undone.", []agentSuggestion{
		{"Design a settings screen", lucide.LayoutDashboard},
		{"Review this design for issues", lucide.ScanSearch},
		{systemFromCodePrompt, lucide.Code},
	}}
	systemStart = agentStart{"Edit this system with your agent", "Ask for tokens, modes or notes. You can undo.", []agentSuggestion{
		{"Add a Light mode based on Dark", lucide.SunMoon},
		{"Check text colours for contrast", lucide.Contrast},
		{"Write usage notes for every token", lucide.NotebookPen},
	}}
)

// writeMessageText puts a message on the clipboard; tests replace it. Not
// c.WriteClipboard: on X11 that does not replace data written through
// mygo.Clipboard (Copy as PNG / HTML).
var writeMessageText = mygo.Clipboard.WriteText

// copiedFor is how long a message's copy button shows a check after a copy.
const copiedFor = 1500 * time.Millisecond

// agentMessageFooter is a message's copy button and when it was sent, with the
// tokens and cost of a reply, and the button on the side the message is aligned to.
func agentMessageFooter(colors agentPalette, message *agentchat.Message) {
	when := func() {
		if text := replyFooterText(message, dateAndClock(message.At, time.Now())); text != "" {
			components.Text(text).Style(style.FontSize(12), style.TextColor(colors.muted), style.SingleLine(true))
		}
	}
	ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
		if message.Role == agentchat.RolePerson {
			when()
			agentCopyButton(colors, message)
		} else {
			agentCopyButton(colors, message)
			when()
		}
	})
}

// agentCopyButton copies a message's Markdown, showing a check for a moment.
func agentCopyButton(colors agentPalette, message *agentchat.Message) {
	c := ui.Current()
	icon, label := lucide.Copy(), "Copy message"
	if time.Since(message.Copied) < copiedFor {
		icon, label = lucide.Check(), "Copied"
	}
	components.IconButton(icon, label, components.IconButtonPlain).Key("copy").Style(style.Width(24), style.Height(24), style.Radius(6), style.TextColor(colors.muted)).Tooltip(label).OnClick(func() {
		writeMessageText(message.Text)
		message.Copied = time.Now()
		c.After(copiedFor, changed)
	})
}

// agentTranscript is the conversation so far and, while a turn runs, its live
// activity.
func (a *editorApp) agentTranscript(colors agentPalette, conversation *agentConversation) {
	p := a.panel()
	scroll := conversation.scrollState()
	content := ui.NewMemo(live(a.liveContentKey))
	// One selection across the whole transcript, so text can be copied from any message.
	markdownOptions := a.agentMarkdownOptions()
	transcript := ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
	transcript.Children(func() {
		a.transcriptScroll(colors, conversation, scroll, markdownOptions)
		a.agentLiveBar(scroll, colors)
	})
	// The transcript follows new activity unless the user scrolled up from its end.
	type shown struct {
		messages, pending int
		content           uint64
	}
	ui.Watch(live(func() shown { return shown{len(conversation.Messages), len(p.turn.Pending), content.Get()} }), func(shown, shown) {
		if scroll.Y() >= scroll.MaxY() {
			scroll.ScrollTo(0, math.MaxFloat32)
		}
	})
}

// transcriptScroll is the transcript's scrolling content.
func (a *editorApp) transcriptScroll(colors agentPalette, conversation *agentConversation, scroll *ui.ScrollState, markdownOptions *markdown.Options) {
	p := a.panel()
	ui.ScrollView().Key("agent-transcript-"+conversation.ID).TrackScroll(scroll).Style(style.Grow(1), style.Width(style.Fill), style.Padding(8, 16)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(16)).Selectable().Children(func() {
			ui.Show(live(func() bool { return len(conversation.Messages) == 0 }), func() { agentEmptyState(colors, p, a.agentStart()) })
			ui.DynamicOn(live(func() int { return len(conversation.Messages) }), func(count int) {
				for i := range count {
					ui.DynamicOn(live(func() uint64 { return a.messageKey(&conversation.Messages[i]) }), func(uint64) {
						a.agentMessageView(colors, &conversation.Messages[i], i, markdownOptions)
					})
				}
			})
			ui.Show(live(func() bool { return p.running }), func() {
				clock := turnClock(p.turn.Started)
				a.liveTurnHeader(clock, colors)
				a.liveFeedView(clock, colors, markdownOptions)
				a.agentPermissionCard(colors)
			})
		})
	})
}

func (a *editorApp) agentStart() agentStart {
	if a.isSystem() {
		return systemStart
	}
	return designStart
}

// agentEmptyState is what an empty conversation shows: what the agent is for
// and a few requests to start from.
func agentEmptyState(colors agentPalette, p *agentPanel, start agentStart) {
	ui.Column().Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center), style.Padding(24, 8, 0)).Children(func() {
		ui.Row().Style(style.Width(40), style.Height(40), style.Radius(10), style.Background(colors.raised), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			components.Icon(lucide.Sparkles()).Style(style.Width(20), style.Height(20), style.TextColor(colors.accent))
		})
		components.Text(start.title).Style(style.FontWeight(500), style.FontSize(14), style.TextColor(colors.text))
		components.Text(start.body).Style(style.FontSize(12), style.TextAlign(style.Center), style.TextColor(colors.muted))
		for _, suggestion := range start.suggestions {
			chip := components.Button("", components.ButtonGhost).Key("suggest-"+suggestion.prompt).Label(suggestion.prompt).Style(style.Width(style.Fill), style.Height(32), style.Padding(0, 12), style.Radius(6), style.BorderWidth(1), style.BorderColor(colors.outline), style.Justify(style.Start))
			chip.Children(func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Icon(suggestion.icon()).Style(style.Width(14), style.Height(14), style.TextColor(colors.muted))
					components.Text(suggestion.prompt).Style(style.FontSize(13), style.TextColor(colors.secondary), style.SingleLine(true))
				})
			})
			chip.OnClick(func() { p.prompt = suggestion.prompt })
		}
	})
}

// agentMessageView is one message of the transcript: a person's request, or an
// agent's turn with what it did, said and changed.
func (a *editorApp) agentMessageView(colors agentPalette, message *agentchat.Message, i int, markdownOptions *markdown.Options) {
	ui.Column().Key(fmt.Sprintf("message-%d", i)).Style(style.Width(style.Fill), style.Gap(16)).Children(func() {
		if message.Role == agentchat.RolePerson {
			ui.Column().Style(style.Width(style.Fill), style.Gap(4), style.Align(style.End)).Children(func() {
				ui.Column().Style(style.MaxWidth(280), style.Padding(8, 12), style.Radius(10), style.Background(colors.raised)).Children(func() {
					if text, linked := linkDesigns(message.Text, a.nav.designs, true); linked {
						markdown.View(text, markdownOptions).Style(style.Width(style.Fill))
					} else {
						components.Text(message.Text).Style(style.FontSize(13), style.TextColor(colors.text))
					}
				})
				agentMessageFooter(colors, message)
			})
			return
		}
		if message.Ended == "" && (len(message.Steps) > 0 || message.Took > 0) {
			agentWorked(message, colors)
		}
		a.agentFeedView(message.Steps, fmt.Sprintf("message-%d", i), nil, message.Folded(), colors, markdownOptions)
		// A turn that ended on a tool call has no closing message.
		if message.Text != "" {
			text, _ := linkDesigns(message.Text, a.nav.designs, false)
			markdown.View(text, markdownOptions).Style(style.Width(style.Fill))
		}
		agentOutcome(message, colors)
		if message.Text != "" {
			agentMessageFooter(colors, message)
		}
		if len(message.Changed) > 0 {
			a.agentChanged(message.Changed, colors)
		}
	})
}

// stopTurn asks the running turn to stop; its edits so far stay.
func (p *agentPanel) stopTurn() {
	if p.cancel != nil {
		p.cancel()
		p.turn.Pending = nil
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
func (p *agentPanel) stop(tools *toolhost.Host) {
	p.closed = true
	if p.cancel != nil {
		p.cancel()
	}
	for _, conversation := range p.conversations {
		conversation.endSession()
	}
	if p.turnID != "" {
		tools.EndTurn(p.turnID)
		p.turnID = ""
	}
}

// agentBusyElsewhere reports whether another window's agent is already
// working in this window's project; a project runs one agent at a time.
func (a *editorApp) agentBusyElsewhere() bool {
	return a.doc != nil && a.cv.sh.tools.ProjectBusy(a.activeProject(), a.doc.Path())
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
	var skill *toolhost.Skill
	if p.skill != nil {
		chosen, err := a.chosenSkill(*p.skill)
		if err != nil {
			p.notice = err.Error()
			return
		}
		skill = &chosen
	}
	mentionedFiles, mentionedDesigns := referencedMentions(dir, p.mentions, request, p.attachments)
	images, attached, err := toolhost.ReadAttachments(append(slices.Clone(p.attachments), mentionedFiles...))
	if err != nil {
		p.notice = err.Error()
		return
	}
	model, effort := p.selection(a.cv.sh.prefs)
	ctx, cancel := context.WithCancel(context.Background())
	post := func(fn func()) { update(a.win, fn) }
	var token string
	token, req, err := a.cv.sh.tools.StartTurn(ctx, toolhost.TurnStart{
		Project: project, Design: path, System: a.cv.Doc.DesignSystemContext(), Libraries: a.cv.Doc.LibraryContexts(), WorkDir: dir,
		Messages: conversation.PromptMessages(), Request: request + attached, Selection: layers, Skill: skill, Designs: mentionedDesigns,
		Images: images, Model: model, Effort: effort,
		Conversation: conversation.ID, SessionID: conversation.SessionFor(provider.Name), Token: conversation.turnToken(),
		OnSession: func(id string) {
			post(func() {
				conversation.Session, conversation.SessionProvider = id, provider.Name
				saveConversation(ctx, conversation)
			})
		},
		Permit: a.turnPermit(post, conversation.turnToken()),
		OnEvent: func(event agent.Event) {
			at := time.Now()
			post(func() {
				shown := !p.closed && p.turnID == token
				slog.Debug("agent event", "turn", token, "shown", shown, "event", applog.JSON{V: event})
				if shown {
					p.turn.Apply(event, at)
				}
			})
		},
	})
	if err != nil {
		cancel()
		p.notice = err.Error()
		return
	}
	slog.Debug("agent turn started", "turn", token, "provider", provider.Name, "model", model, "effort", effort, "session", conversation.SessionFor(provider.Name), "request", request)
	var carried agentchat.RequestContext
	if len(layers) > 0 {
		carried.Selection = summarizeLayers(layers)
	}
	if p.skill != nil {
		carried.Skill = p.skill.name
	}
	if len(p.attachments) > 0 {
		carried.Attached = attachmentNames(p.attachments)
	}
	conversation.Messages = append(conversation.Messages, agentchat.Message{Role: agentchat.RolePerson, Text: agentchat.RequestText(request, carried), At: time.Now()})
	saveConversation(ctx, conversation)
	sent := p.attachments
	// The turn shows in the transcript, where it may ask for permission.
	p.prompt, p.attachments, p.notice, p.skill, p.skillMenu, p.historyOpen = "", nil, "", nil, false, false
	p.mentions = nil
	p.cancel, p.running, p.turnID, p.turn = cancel, true, token, agentchat.NewTurn(time.Now())
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("editorApp.startAgent", "editor")
		defer discardPasted(sent)
		summary, err := runAgent(ctx, provider, req)
		post(func() {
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
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	reply := p.turn.Finish(time.Now(), summary, err)
	slog.Debug("agent turn finished", "turn", token, "took", reply.Took, "error", err, "summary", summary)
	p.running, p.cancel, p.turnID, p.turn = false, nil, "", agentchat.Turn{}
	reply.Changed = a.cv.sh.tools.EndTurn(token) //nolint:contextcheck // layout runs the design's scripts, which are time bounded rather than request scoped
	// Other windows in the project were waiting on this turn; nothing else
	// would redraw them to enable their Send.
	a.cv.sh.tools.InvalidateSessions()
	if reply.Ended == agentchat.Failed {
		logging.ReportUnexpected(ctx, slog.Default(), "editorApp.finishAgent", "editor", err)
	}
	p.notice = ""
	for i := range conversation.Messages {
		conversation.Messages[i].Changed = nil
	}
	conversation.Messages = append(conversation.Messages, reply)
	saveConversation(ctx, conversation)
	text := reply.Text
	if reply.Ended == agentchat.Failed {
		text = "The agent stopped: " + reply.Error
	}
	if reply.Ended != agentchat.Stopped {
		a.notifyAgent("The agent has finished", text)
		a.space.markUnseenReply()
	}
}
