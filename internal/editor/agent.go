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

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/markdown"
)

type agentMessage struct {
	Role  string      `json:"role"`
	Text  string      `json:"text"`
	Steps []agentStep `json:"-"` // what the agent said and did before its closing message
	// Changed holds the designs the turn changed. Only the latest turn keeps it.
	Changed []toolhost.Change `json:"-"`
	took    time.Duration     // how long the agent worked on the turn; zero when unknown
	usage   agent.Usage       // tokens and cost of the turn
	ended   agentEnd          // how the turn ended when it did not finish
	endErr  string            // why a failed turn stopped
	open    bool              // the turn's steps are shown
	copied  time.Time         // when the message was last copied
	at      time.Time         // when the message was sent; zero in older saved conversations
}

// agentEnd is how a turn that did not finish ended.
type agentEnd string

const (
	endStopped agentEnd = "stopped" // the person stopped it
	endFailed  agentEnd = "failed"
)

// agentPermissionTrace records a permission request the person answered.
type agentPermissionTrace struct {
	Title    string         `json:"title"`
	Detail   string         `json:"detail,omitempty"`
	Parent   string         `json:"parent,omitempty"` // ID of the sub-agent call that asked
	Decision agent.Decision `json:"decision"`
	Took     time.Duration  `json:"took,omitempty"` // how long the request waited
}

// agentStep is one thing the agent did during a turn: say something (text),
// think (a thought), call a tool, update its plan, report a notice or have a
// permission request answered.
type agentStep struct {
	text       string
	thought    bool // text is the agent's reasoning
	call       *agent.Call
	plan       []agent.PlanEntry
	notice     *agent.Notice
	permission *agentPermissionTrace
	// A thought is timed from the agent's previous activity until its next; a
	// call from when it was first reported until it finished.
	started  time.Time
	took     time.Duration
	thinking bool // the thought is still arriving
	asking   bool // the call waits for the person to allow it
	toggled  bool // the person flipped whether the step's details show
	// groupOpen and groupClosed are set on the first step of a work group the
	// person opened or closed, overriding how the group starts.
	groupOpen, groupClosed bool
}

type agentConversation struct {
	id               string
	dir              string // where it is saved; empty when it is not kept
	created, updated time.Time
	messages         []agentMessage
	scroll           *ui.ScrollState // made with the first view of the conversation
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
	turn                               string             // tool host token of the running turn
	live                               []agentStep        // activity of the running turn so far
	usage                              agent.Usage        // tokens and cost of the running turn so far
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
	if event.Usage != nil {
		p.usage = p.usage.Merge(*event.Usage)
	}
	if event.Text == "" && !event.NewMessage && event.Call == nil && event.Plan == nil && event.Notice == nil {
		return
	}
	last := len(p.live) - 1
	continues := event.Text != "" && event.Call == nil && !event.NewMessage && last >= 0 && p.live[last].call == nil && !p.live[last].meta() && p.live[last].thought == event.Thought
	if !continues {
		p.endThought(at)
	}
	since := p.activity
	p.activity = at
	if event.Plan != nil {
		p.setPlan(event.Plan)
	}
	if event.Notice != nil {
		p.live = append(p.live, agentStep{notice: event.Notice})
	}
	if call := event.Call; call != nil {
		for i := range p.live {
			if step := &p.live[i]; step.call != nil && step.call.ID == call.ID {
				running := step.call.Status == agent.ToolRunning
				step.call = step.call.Merge(*call)
				if running && step.call.Status != agent.ToolRunning {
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
	if event.Text == "" && !event.NewMessage {
		return
	}
	p.live = append(p.live, agentStep{text: event.Text, thought: event.Thought, thinking: event.Thought, started: since})
}

// setPlan keeps the turn's single plan step: the first plan appends it, later
// ones replace its entries in place, and an empty one removes it.
func (p *agentPanel) setPlan(plan []agent.PlanEntry) {
	i := slices.IndexFunc(p.live, func(s agentStep) bool { return s.plan != nil })
	switch {
	case len(plan) == 0 && i >= 0:
		p.live = slices.Delete(p.live, i, i+1)
	case len(plan) == 0:
	case i >= 0:
		p.live[i].plan = plan
	default:
		p.live = append(p.live, agentStep{plan: plan})
	}
}

// endThought times the running turn's thought in progress, if any, as ending at.
func (p *agentPanel) endThought(at time.Time) {
	if last := len(p.live) - 1; last >= 0 && p.live[last].thinking {
		step := &p.live[last]
		// A finished thought starts collapsed, whatever was done to it while it arrived.
		step.thinking, step.took, step.toggled = false, at.Sub(step.started), false
	}
}

// endCalls times the calls still running when the turn ends at. None is
// waiting for an answer any more.
func (p *agentPanel) endCalls(at time.Time) {
	for i := range p.live {
		p.live[i].asking = false
		if step := &p.live[i]; step.call != nil && step.call.Status == agent.ToolRunning {
			step.took = at.Sub(step.started)
		}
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

func (a *editorApp) agentView() {
	p, colors := a.panel(), appAgentPalette()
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
			return p.conversation().id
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
func agentMessageFooter(colors agentPalette, message *agentMessage) {
	when := func() {
		if text := replyFooterText(message, formatVersionTime(message.at, time.Now())); text != "" {
			components.Text(text).Style(style.FontSize(12), style.TextColor(colors.muted), style.SingleLine(true))
		}
	}
	ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
		if message.Role == "You" {
			when()
			agentCopyButton(colors, message)
		} else {
			agentCopyButton(colors, message)
			when()
		}
	})
}

// agentCopyButton copies a message's Markdown, showing a check for a moment.
func agentCopyButton(colors agentPalette, message *agentMessage) {
	c := ui.Current()
	icon, label := lucide.Copy(), "Copy message"
	if time.Since(message.copied) < copiedFor {
		icon, label = lucide.Check(), "Copied"
	}
	components.IconButton(icon, label, components.IconButtonPlain).Key("copy").Style(style.Width(24), style.Height(24), style.Radius(6), style.TextColor(colors.muted)).Tooltip(label).OnClick(func() {
		writeMessageText(message.Text)
		message.copied = time.Now()
		c.After(copiedFor, changed)
	})
}

// agentTranscript is the conversation so far and, while a turn runs, its live
// activity.
func (a *editorApp) agentTranscript(colors agentPalette, conversation *agentConversation) {
	p := a.panel()
	scroll := conversation.scrollState()
	activity := ui.NewMemo(live(a.liveKey))
	content := ui.NewMemo(live(a.liveContentKey))
	// One selection across the whole transcript, so text can be copied from any message.
	markdownOptions := a.agentMarkdownOptions()
	transcript := ui.Column().Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0))
	transcript.Children(func() {
		a.transcriptScroll(colors, conversation, scroll, activity.Get, markdownOptions)
		a.agentLiveBar(scroll, colors)
	})
	// The transcript follows new activity unless the user scrolled up from its end.
	type shown struct {
		messages, pending int
		content           uint64
	}
	ui.Watch(live(func() shown { return shown{len(conversation.messages), len(p.pending), content.Get()} }), func(shown, shown) {
		if scroll.Y() >= scroll.MaxY() {
			scroll.ScrollTo(0, math.MaxFloat32)
		}
	})
}

// transcriptScroll is the transcript's scrolling content.
func (a *editorApp) transcriptScroll(colors agentPalette, conversation *agentConversation, scroll *ui.ScrollState, activity func() uint64, markdownOptions *markdown.Options) {
	p := a.panel()
	ui.ScrollView().Key("agent-transcript-"+conversation.id).TrackScroll(scroll).Style(style.Grow(1), style.Width(style.Fill), style.Padding(8, 16)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(16)).Selectable().Children(func() {
			ui.Show(live(func() bool { return len(conversation.messages) == 0 }), func() { agentEmptyState(colors, p, a.agentStart()) })
			ui.DynamicOn(live(func() int { return len(conversation.messages) }), func(count int) {
				for i := range count {
					ui.DynamicOn(live(func() uint64 { return a.messageKey(&conversation.messages[i]) }), func(uint64) {
						a.agentMessageView(colors, &conversation.messages[i], i, markdownOptions)
					})
				}
			})
			ui.Show(live(func() bool { return p.running }), func() {
				ui.DynamicOn(activity, func(uint64) {
					clock := turnClock(p.started)
					a.liveTurnHeader(clock, colors)
					a.agentFeedView(p.live, "live", clock, false, colors, markdownOptions)
				})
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
func (a *editorApp) agentMessageView(colors agentPalette, message *agentMessage, i int, markdownOptions *markdown.Options) {
	ui.Column().Key(fmt.Sprintf("message-%d", i)).Style(style.Width(style.Fill), style.Gap(16)).Children(func() {
		if message.Role == "You" {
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
		if message.ended == "" && (len(message.Steps) > 0 || message.took > 0) {
			agentWorked(message, colors)
		}
		a.agentFeedView(message.Steps, fmt.Sprintf("message-%d", i), nil, message.folded(), colors, markdownOptions)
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
	post := func(fn func()) { update(a.win, fn) }
	var token string
	token, req, err := appTools.StartTurn(ctx, toolhost.TurnStart{
		Project: project, Design: path, System: a.cv.Doc.DesignSystemContext(), Libraries: a.cv.Doc.LibraryContexts(), WorkDir: dir,
		Messages: conversation.promptMessages(), Request: request + attached + designReferences(mentionedDesigns), Selection: selectionPrompt(layers), Skill: skill,
		Images: images, Model: model, Effort: effort,
		Conversation: conversation.id, SessionID: conversation.sessionFor(provider.Name), Token: conversation.turnToken(),
		OnSession: func(id string) {
			post(func() {
				conversation.session, conversation.sessionProvider = id, provider.Name
				conversation.save(ctx)
			})
		},
		Permit: a.turnPermit(post, conversation.turnToken()),
		OnEvent: func(event agent.Event) {
			at := time.Now()
			post(func() {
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
	p.cancel, p.running, p.turn, p.live, p.usage = cancel, true, token, nil, agent.Usage{}
	p.started = time.Now()
	p.activity = p.started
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
	now := time.Now()
	p.endThought(now)
	p.endCalls(now)
	steps, took, usage := p.live, now.Sub(p.started), p.usage
	slog.Debug("agent turn finished", "turn", token, "took", took, "error", err, "summary", summary)
	p.running, p.cancel, p.turn, p.live, p.pending, p.usage = false, nil, "", nil, nil, agent.Usage{}
	changed := appTools.EndTurn(token) //nolint:contextcheck // layout runs the design's scripts, which are time bounded rather than request scoped
	// Other windows in the project were waiting on this turn; nothing else
	// would redraw them to enable their Send.
	appTools.InvalidateSessions()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	var ended agentEnd
	var endErr string
	switch {
	case errors.Is(err, context.Canceled):
		ended, summary = endStopped, ""
	case err != nil:
		logging.ReportUnexpected(ctx, slog.Default(), "editorApp.finishAgent", "editor", err)
		// The provider's process log is for the error report, not the transcript.
		shown := err
		if diagnostic := (*agent.DiagnosticError)(nil); errors.As(err, &diagnostic) {
			shown = diagnostic.Err
		}
		ended, endErr, summary = endFailed, shown.Error(), ""
	}
	// The agent's closing message is its last one; earlier ones stay with the steps.
	text, steps := closingMessage(steps, summary)
	if text == "" && ended == "" {
		text = "Done."
	}
	p.notice = ""
	for i := range conversation.messages {
		conversation.messages[i].Changed = nil
	}
	conversation.messages = append(conversation.messages, agentMessage{Role: "Agent", Text: text, Steps: steps, Changed: changed, took: took, usage: usage, ended: ended, endErr: endErr, at: now})
	conversation.save(ctx)
	if ended == endFailed {
		text = "The agent stopped: " + endErr
	}
	if ended != endStopped {
		a.notifyAgent("The agent has finished", text)
		a.space.markUnseenReply()
	}
}

// closingMessage splits a finished turn into its closing message and the
// steps before it. With no streamed text it is the provider's summary.
func closingMessage(steps []agentStep, summary string) (string, []agentStep) {
	// Plan, notice and permission steps may trail the closing message.
	last := len(steps) - 1
	for last >= 0 && steps[last].meta() {
		last--
	}
	if last >= 0 && steps[last].said() {
		return strings.TrimSpace(steps[last].text), slices.Delete(slices.Clone(steps), last, last+1)
	}
	for _, step := range steps {
		if step.said() {
			// The turn spoke but ended on a tool call; the summary would repeat it.
			return "", steps
		}
	}
	return summary, steps
}

// meta reports whether the step is a plan, notice or permission record rather
// than text or a call.
func (s agentStep) meta() bool { return s.plan != nil || s.notice != nil || s.permission != nil }

// said reports whether the step is a message to the person.
func (s agentStep) said() bool { return s.call == nil && !s.thought && !s.meta() }

// totalUsage is the conversation's token use and cost, counting the running
// turn's live usage. Context figures are the latest reported.
func (c *agentConversation) totalUsage(live agent.Usage) agent.Usage {
	var total agent.Usage
	add := func(u agent.Usage) {
		total.InputTokens += u.InputTokens
		total.OutputTokens += u.OutputTokens
		total.Cost += u.Cost
		if u.Currency != "" {
			total.Currency = u.Currency
		}
		if u.ContextUsed != 0 {
			total.ContextUsed = u.ContextUsed
		}
		if u.ContextSize != 0 {
			total.ContextSize = u.ContextSize
		}
	}
	for _, m := range c.messages {
		add(m.usage)
	}
	add(live)
	return total
}
