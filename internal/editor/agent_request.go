package editor

// A message to the agent on its way: taken out of the composer, queued while a
// turn runs, prepared off the UI thread and started as a turn.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/applog"
	"blueline/internal/toolhost"
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// agentRequest is a message with what went with it when the person sent it.
type agentRequest struct {
	from        *editorApp // the design it was written over
	text        string
	attachments []toolhost.Attachment
	skill       *agentSkill
	mentions    []string // paths the text may still name
	layers      []toolhost.Layer
	about       string // path of the design it was written over, once that has closed
}

// shown is the request as the transcript shows it.
func (r *agentRequest) shown() string {
	var carried agentchat.RequestContext
	if len(r.layers) > 0 {
		carried.Selection = summarizeLayers(r.layers)
	}
	if r.skill != nil {
		carried.Skill = r.skill.name
	}
	if len(r.attachments) > 0 {
		carried.Attached = attachmentNames(r.attachments)
	}
	return agentchat.RequestText(r.text, carried)
}

func (p *agentPanel) clearDraft() {
	p.prompt, p.attachments, p.skill, p.skillMenu, p.mentions = "", nil, nil, false, nil
}

// sendDraft sends what the composer holds: at once, or after the turn that is
// running.
func (a *editorApp) sendDraft() {
	if a.sendBlocked() {
		return
	}
	a.syncAgentScope(a.cv.runOnMain)
	p := a.panel()
	request := &agentRequest{from: a, text: strings.TrimSpace(p.prompt), attachments: p.attachments, skill: p.skill, mentions: p.mentions, layers: a.agentSelection()}
	p.clearDraft()
	p.notice, p.historyOpen = "", false
	conversation := p.conversation()
	conversation.chat.JumpToLatest()
	if p.running {
		conversation.queue = append(conversation.queue, request)
		return
	}
	a.startTurn(conversation, request, func() { p.takeBack(request) })
}

// sender is the editor to send the request from: the one it was written in or,
// once that has closed, the one its project shows. It is nil while the project
// has no design open.
func (r *agentRequest) sender() *editorApp {
	s := r.from.space
	if s == nil || slices.Contains(s.editors, r.from) {
		return r.from
	}
	return s.lastEditor()
}

// sendable reports whether a turn on the request can start now.
func (r *agentRequest) sendable() bool {
	sender := r.sender()
	return sender != nil && !sender.turnBlocked()
}

// sendFrom moves the request to the editor a. The layers it is about are of the
// design it was written over, which it names instead.
func (r *agentRequest) sendFrom(a *editorApp) {
	if a == r.from {
		return
	}
	if r.about == "" {
		r.about = r.from.doc.Path()
	}
	r.from, r.layers = a, nil
}

// takeBack puts a request into the composer again, ahead of what was written
// there since.
func (p *agentPanel) takeBack(request *agentRequest) {
	texts := []string{request.text}
	if p.prompt != "" {
		texts = append(texts, p.prompt)
	}
	p.prompt = strings.Join(texts, "\n")
	written := p.attachments
	p.attachments = slices.Clone(request.attachments)
	for _, attachment := range written {
		if !slices.ContainsFunc(p.attachments, func(other toolhost.Attachment) bool { return other.Path == attachment.Path }) {
			p.attachments = append(p.attachments, attachment)
		}
	}
	p.mentions = append(slices.Clone(request.mentions), p.mentions...)
	if p.skill == nil {
		p.skill = request.skill
	}
}

// startTurn shows request in the conversation and starts a turn on it once the
// files that go with it are read. A request that cannot be sent leaves the
// conversation again: the notice says why, giveBack returns it to where the
// person sent it from, and what waits behind it is held. While a turn runs none
// starts.
func (a *editorApp) startTurn(conversation *agentConversation, request *agentRequest, giveBack func()) {
	p := a.panel()
	if p.closed || p.running || p.discovering || !a.projectKnown() {
		giveBack()
		return
	}
	provider, ok := p.selectedProvider()
	path := ""
	if ok {
		path = a.doc.Path()
	}
	switch {
	case !ok:
		p.notice = "Choose a local agent, or refresh to detect installed agents."
	case path == "":
		p.notice = "Save this design before asking the agent to change it."
	}
	if path == "" {
		giveBack()
		conversation.hold()
		return
	}
	post, tools := a.cv.runOnMain, a.cv.sh.tools
	model, effort := p.selection(a.cv.sh.prefs)
	ctx, cancel := context.WithCancel(context.Background())
	token := conversation.turnToken()
	over := false // read and set on the UI thread
	start := toolhost.TurnStart{
		Project: a.activeProject(), Design: path, System: a.cv.Doc.DesignSystemContext(), Libraries: a.cv.Doc.LibraryContexts(), WorkDir: a.agentWorkDir(),
		Messages: conversation.PromptMessages(), Selection: request.layers, Model: model, Effort: effort,
		Conversation: conversation.ID, SessionID: conversation.SessionFor(provider.Name), Token: token,
		OnSession: func(id string) {
			post(func() {
				conversation.Session, conversation.SessionProvider = id, provider.Name
				saveConversation(ctx, conversation)
			})
		},
		Permit: a.turnPermit(post, token),
		OnEvent: func(event agent.Event) {
			at := time.Now()
			post(func() {
				// The agent may still report on this turn once the next one
				// runs, with the same token.
				shown := !p.closed && !over
				slog.Debug("agent event", "turn", token, "shown", shown, "event", applog.JSON{V: event})
				if shown {
					p.turn.Apply(event, at)
				}
			})
		},
	}
	a.endReview() // the turn may change what is being reviewed
	asked := len(conversation.Messages)
	conversation.Messages = append(conversation.Messages, agentchat.Message{Role: agentchat.RolePerson, Text: request.shown(), At: time.Now()})
	p.notice, p.modelOpen = "", false
	p.cancel, p.running, p.turnID, p.turn = cancel, true, token, agentchat.NewTurn(time.Now())
	inBackground(post, "editorApp.startTurn", func() func() {
		prepared, err := request.prepare(start) //nolint:contextcheck // does bounded file IO without a request context
		return func() {
			var req agent.Request
			if err == nil && ctx.Err() == nil {
				_, req, err = tools.BeginTurn(ctx, prepared)
			}
			switch {
			case p.closed || ctx.Err() != nil: // stopped before it began
				cancel()
				discardPasted(request.attachments)
				a.finishAgent(ctx, conversation, token, "", err)
				return
			case err != nil:
				cancel()
				slog.Info("agent request not sent", "turn", token, "error", err)
				p.endTurn()
				conversation.Messages = slices.Delete(conversation.Messages, asked, asked+1)
				p.notice = err.Error()
				giveBack()
				conversation.hold()
				return
			}
			slog.Debug("agent turn started", "turn", token, "provider", provider.Name, "model", model, "effort", effort, "session", req.SessionID, "request", request.text)
			saveConversation(ctx, conversation)
			inBackground(post, "editorApp.startTurn", func() func() {
				defer removePasted(request.attachments)
				summary, err := a.cv.sh.runAgent(ctx, provider, req)
				return func() {
					defer cancel()
					over = true
					a.finishAgent(ctx, conversation, token, summary, err)
				}
			})
		}
	})
}

// prepare reads what goes with the request and builds the turn. It does file
// IO, so it runs off the UI thread.
func (r *agentRequest) prepare(start toolhost.TurnStart) (toolhost.PreparedTurn, error) {
	if r.skill != nil {
		chosen, err := chosenSkill(start.Project, *r.skill)
		if err != nil {
			return toolhost.PreparedTurn{}, err
		}
		start.Skill = &chosen
	}
	files, designs := referencedMentions(start.WorkDir, r.mentions, r.text, r.attachments)
	images, attached, err := toolhost.ReadAttachments(append(slices.Clone(r.attachments), files...))
	if err != nil {
		return toolhost.PreparedTurn{}, err
	}
	text := r.text
	if r.about != "" && r.about != start.Design {
		text += "\n\nThe user wrote this request about another design than the current one: " + r.about + ". Open it with open_design, or pass its path as filePath."
	}
	start.Request, start.Images, start.Designs = text+attached, images, designs
	return toolhost.PrepareTurn(start)
}

// endTurn puts the panel between turns.
func (p *agentPanel) endTurn() {
	p.running, p.stopping, p.cancel, p.turnID, p.turn = false, false, nil, "", agentchat.Turn{}
}

// hold keeps the messages that wait, if any, until the person sends them.
func (c *agentConversation) hold() { c.held = len(c.queue) > 0 }

// sendQueued starts a turn on the conversation's first queued request. One that
// cannot be sent takes its place again, and then failed runs.
func (p *agentPanel) sendQueued(conversation *agentConversation, failed func()) {
	request := conversation.queue[0]
	sender := request.sender()
	request.sendFrom(sender)
	conversation.queue = conversation.queue[1:]
	sender.startTurn(conversation, request, func() {
		conversation.queue = slices.Insert(conversation.queue, 0, request)
		failed()
	})
}

// sendNext goes on with the conversation's queue after a turn of it finished,
// unless the queue is held. idle runs when that starts no turn.
func (a *editorApp) sendNext(conversation *agentConversation, idle func()) {
	p := a.panel()
	a.syncAgentScope(a.cv.runOnMain)
	if len(conversation.queue) == 0 || conversation.held || p.selected != conversation.ID || !conversation.queue[0].sendable() {
		conversation.hold()
		idle()
		return
	}
	p.sendQueued(conversation, idle)
}

// releaseQueue is Send now: the messages that wait follow the running turn or,
// when none runs, the first is sent at once.
func (p *agentPanel) releaseQueue(conversation *agentConversation) {
	if len(conversation.queue) == 0 || !p.running && !conversation.queue[0].sendable() {
		return
	}
	conversation.chat.JumpToLatest()
	conversation.held = false
	if !p.running {
		p.sendQueued(conversation, func() {})
	}
}

// unqueue takes a request out of the conversation's queue, reporting whether it
// was still there.
func (c *agentConversation) unqueue(request *agentRequest) bool {
	i := slices.Index(c.queue, request)
	if i < 0 {
		return false
	}
	c.queue = slices.Delete(slices.Clone(c.queue), i, i+1)
	c.held = c.held && len(c.queue) > 0
	return true
}

// editQueued takes a queued request back into the composer, with the layers it
// is about selected again.
func (a *editorApp) editQueued(conversation *agentConversation, request *agentRequest) {
	if !conversation.unqueue(request) {
		return
	}
	p := a.panel()
	p.takeBack(request)
	p.focusPrompt = true
	if request.from != a {
		return
	}
	if len(request.layers) == 0 {
		p.droppedSelection = selectionKey(a.cv.Sel)
		return
	}
	ids := make([]string, len(request.layers))
	for i, layer := range request.layers {
		ids[i] = layer.ID
	}
	p.droppedSelection = ""
	if err := a.cv.SelectByID(ids); err != nil {
		slog.Info("layers of a queued request are gone", "error", err)
	}
}
