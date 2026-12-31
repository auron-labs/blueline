// Package editor is Blueline's design editor: the document canvas and its
// tools, the agent conversation, and the app shell that hosts them.
package editor

// The agent edits designs through Blueline's MCP tools. Each turn's edits are
// grouped per design by the tool host (see toolhost.Host).

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/toolhost"
	"context"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/components/chat"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// agentConversation is a conversation as the panel shows it.
type agentConversation struct {
	agentchat.Conversation
	chat  chat.ConversationState // where the transcript is scrolled
	turns map[int]*turnView      // by the index of a turn's first message
	queue []*agentRequest        // written while a turn ran, still to be sent
	held  bool                   // the queue waits for Send now, whatever turn finishes
	token string                 // this run's tool host token for the conversation's turns
	// review is of the latest reply's changes, nil until it is started.
	review *changeReview
}

type agentPanel struct {
	prompt, selected, provider, notice string
	attachments                        []toolhost.Attachment
	preparing                          []*preparingFiles // files on their way to the draft
	draft                              int               // counts discarded drafts, so late files are dropped
	droppedSelection                   string            // selectionKey the person removed from the composer
	skill                              *agentSkill       // chosen for the next request
	skillMenu                          bool              // opened with the control rather than a typed "/"
	skillDismissed                     string            // prompt for which Esc closed the typed menu
	skillIndex                         int               // highlighted menu row
	skillShownQuery                    string            // query the highlight belongs to
	skillHover                         string            // key of the menu row under the pointer
	skillReveal                        bool              // the keys or a new query moved the highlight
	focusPrompt                        bool              // a menu action hands the keyboard back to the message
	mentions                           []string          // paths chosen from the @ menu for the next request
	mentionFiles                       []mentionCandidate
	mentionRoot                        string // folder mentionFiles are of
	mentionScanning                    bool   // the folder is being read
	guidedProject                      string // folder of the project last found to have guidance of its own
	mentionDismissed                   string // prompt for which Esc closed the @ menu
	mentionIndex                       int
	caret                              int // caret of the message field when it was last built, in runes
	recall                             promptRecall
	completion                         *promptEdit
	conversations                      []*agentConversation
	scope                              string // folder the conversations are saved in
	loadingHistory                     bool   // the saved conversations are still being read
	historyOpen                        bool
	modelOpen                          bool   // the model and reasoning menu
	usageOpen                          bool   // the usage popover behind the composer's meter
	modelFocus                         bool   // the menu moves the keyboard focus on its next build
	modelColumn                        int    // column of the menu that holds the keyboard focus
	modelQuery                         string // the menu's search text
	modelShownQuery                    string // modelQuery the highlight was last reset for
	modelCursor                        int    // index of the highlighted model among the listed ones, -1 to start at the chosen one
	modelHover                         string // row the pointer last entered, so resting on one does not fight the arrow keys
	modelReveal                        bool   // the highlighted row scrolls into view on the next build
	providers                          []agent.Provider
	discovering                        bool
	discoveryNotice                    string
	running                            bool
	stopping                           bool // the running turn was asked to stop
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

// turn is what the person opened in the turn whose first message is at index
// first.
func (c *agentConversation) turn(first int) *turnView {
	if c.turns[first] == nil {
		if c.turns == nil {
			c.turns = map[int]*turnView{}
		}
		c.turns[first] = &turnView{}
	}
	return c.turns[first]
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
	p.clearDraft()
	p.notice, p.historyOpen = "", false
	for _, conversation := range p.conversations {
		if len(conversation.Messages) == 0 && len(conversation.queue) == 0 {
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
	post := onContext(ui.Current())
	// Claiming the drop here keeps it from also reaching the window's import handler.
	panel.OnFileDrop(func(paths []string) { p.attachFiles(post, paths) }).OnFileDragOver(dragging.Set)
	panel.Children(func() {
		current := live(func() string {
			a.syncAgentScope(post)
			return p.conversation().ID
		})
		ui.DynamicOn(current, func(string) {
			a.agentHeader(colors)
			ui.Show(live(func() bool { return p.historyOpen }), func() {
				a.conversationList(colors)
			}, func() {
				a.agentTranscript(colors, p.conversation())
			})
			ui.Column().Style(style.Width(style.Fill), style.MinHeight(0), style.Gap(8), style.Padding(0, 8, 8)).Children(func() {
				a.systemErrorText()
				ui.Show(live(func() bool { return a.agentNotice() != "" }), func() {
					ui.Text(live(a.agentNotice)).Style(style.Padding(0, 6), style.FontSize(12), style.TextColor(colors.secondary))
				})
				a.agentComposer(colors, dragging)
			})
		})
	})
}

// agentNotice is what the person should know before they send: what went wrong
// last, and what keeps a turn from starting.
func (a *editorApp) agentNotice() string {
	p := a.panel()
	var lines []string
	if p.notice != "" {
		lines = append(lines, p.notice)
	}
	switch {
	case !p.running && a.agentBusyElsewhere():
		lines = append(lines, "An agent is already working in this project. You can send when it finishes.")
	case !p.discovering && p.discoveryNotice != "":
		lines = append(lines, p.discoveryNotice)
	}
	return strings.Join(lines, "\n")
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

// stopTurn asks the running turn to stop; its edits so far stay.
func (p *agentPanel) stopTurn() {
	if p.cancel != nil {
		p.cancel()
		p.turn.Pending = nil
		p.stopping = true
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
	removePasted(p.attachments)
	for _, conversation := range p.conversations {
		conversation.endSession()
		for _, request := range conversation.queue {
			removePasted(request.attachments)
		}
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

// turnBlocked reports whether no turn can start now: none of the agents is
// chosen, they are still being found, the design's project is not known yet, or
// it already has a turn running.
func (a *editorApp) turnBlocked() bool {
	p := a.panel()
	_, hasProvider := p.selectedProvider()
	return !hasProvider || p.discovering || p.running || !a.projectKnown() || a.agentBusyElsewhere()
}

// sendBlocked reports whether the draft cannot be sent now: it is empty, a file
// is not attached yet, or no turn can start. While the panel's own turn runs, a
// draft is sent to wait for it.
func (a *editorApp) sendBlocked() bool {
	p := a.panel()
	return strings.TrimSpace(p.prompt) == "" || len(p.preparing) > 0 || !p.running && a.turnBlocked()
}

// composerKey handles the keys the menus, recall and lists take before the
// composer sends on Enter. Cmd/Ctrl+Enter sends whatever is open. Shift+Enter
// breaks the line, continuing a list the line belongs to. Esc twice stops a
// running turn.
func (a *editorApp) composerKey(k ui.TextKey) bool {
	if k.Key == ui.KeyEnter && k.Mods&(ui.Cmd|ui.Ctrl) != 0 {
		a.sendDraft()
		return true
	}
	if a.skillMenuKey(k) || a.mentionMenuKey(k) {
		return true
	}
	switch {
	case k.Key == ui.KeyEscape && k.Mods == 0:
		return a.panel().escapeKey(time.Now())
	case k.Key == ui.KeyEnter && k.Mods == ui.Shift:
		return a.panel().continueList(k.Text())
	}
	return a.panel().recallKey(k)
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
	p.endTurn()
	reply.Changed = a.cv.sh.tools.EndTurn(token) //nolint:contextcheck // layout runs the design's scripts, which are time bounded rather than request scoped
	// Other windows in the project were waiting on this turn; nothing else
	// would redraw them to enable their Send.
	a.cv.sh.tools.InvalidateSessions()
	if reply.Ended == agentchat.Failed {
		logging.ReportUnexpected(ctx, slog.Default(), "editorApp.finishAgent", "editor", err)
	}
	a.space.markUnseenChanges(reply.Changed)
	for i := range conversation.Messages {
		conversation.Messages[i].Changed = nil
	}
	conversation.review = nil
	conversation.Messages = append(conversation.Messages, reply)
	saveConversation(ctx, conversation)
	if reply.Ended == agentchat.Stopped {
		conversation.hold()
		return
	}
	a.space.markUnseenReply()
	if reply.Ended == agentchat.Failed {
		conversation.hold()
		a.notifyAgent("The agent has finished", "The agent stopped: "+reply.Error)
		return
	}
	a.sendNext(conversation, func() { a.notifyAgent("The agent has finished", reply.Text) }) //nolint:contextcheck // the next turn has a context of its own
}
