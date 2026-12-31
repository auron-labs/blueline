package editor

// The conversation as the Agent panel shows it: a chat turn for each request
// and its reply, whose steps are laid out as agentchat.Feed groups them.

import (
	"blueline/internal/agent"
	"blueline/internal/agentchat"
	"blueline/internal/projects"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/components/chat"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/auron-labs/mygo/ui/markdown"
)

// turnView is what the person opened and closed in one turn. The running turn
// and the reply it ends as share it.
type turnView struct {
	fold       chat.TurnState
	changed    chat.SummaryState
	groups     map[string]*chat.GroupState
	activities map[string]*chat.ActivityState
}

// openedKey sets apart the state of something that starts open, so that a call
// closed while it ran still opens on its failure.
func openedKey(key string, open bool) string {
	if open {
		return key + ":open"
	}
	return key
}

// group is the state of the group key, which starts open or closed.
func (v *turnView) group(key string, open bool) *chat.GroupState {
	key = openedKey(key, open)
	if v.groups[key] == nil {
		if v.groups == nil {
			v.groups = map[string]*chat.GroupState{}
		}
		v.groups[key] = chat.NewGroupState(open)
	}
	return v.groups[key]
}

// activity is the state of the row key, which starts open or closed.
func (v *turnView) activity(key string, open bool) *chat.ActivityState {
	key = openedKey(key, open)
	if v.activities[key] == nil {
		if v.activities == nil {
			v.activities = map[string]*chat.ActivityState{}
		}
		v.activities[key] = chat.NewActivityState(open)
	}
	return v.activities[key]
}

// transcript is what the views of one conversation's messages share.
type transcript struct {
	a            *editorApp
	p            *agentPanel
	conversation *agentConversation
	colors       agentPalette
	designs      func() []projects.Design // the project's, followed as their names change
	markdown     *markdown.Options
	quiet        *markdown.Options // for the agent's reasoning
	activity     *ui.Memo[turnActivity]
}

// turnActivity changes with the running turn's steps and questions, and not
// with text that only continues the last step.
type turnActivity struct {
	revision, steps, pending int
	stopping                 bool
	question                 *agentchat.Question
}

func (p *agentPanel) turnActivity() turnActivity {
	activity := turnActivity{revision: p.turn.Revision, steps: len(p.turn.Steps), pending: len(p.turn.Pending), stopping: p.stopping}
	if activity.pending > 0 {
		activity.question = p.turn.Pending[0]
	}
	return activity
}

// agentTranscript is the conversation so far and, while a turn runs, its live
// activity.
func (a *editorApp) agentTranscript(colors agentPalette, conversation *agentConversation) {
	p := a.panel()
	designs := ui.NewMemoFunc(live(func() []projects.Design { return a.nav.designs }), func(now, before []projects.Design) bool {
		return slices.EqualFunc(now, before, func(x, y projects.Design) bool { return x.Path == y.Path })
	}).Get
	t := &transcript{
		a: a, p: p, conversation: conversation, colors: colors, designs: designs, markdown: a.agentMarkdownOptions(designs),
		quiet:    &markdown.Options{ShareSelection: true, Theme: &markdown.Theme{FontSize: 13, LineHeight: 1.45, Text: colors.muted}},
		activity: ui.NewMemo(live(p.turnActivity)),
	}
	running := live(func() bool { return p.running })
	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		// The live bar leads back to the end of a running turn.
		chat.ConversationWith(&conversation.chat, chat.ConversationOptions{JumpLabel: "Jump to the latest message", JumpHidden: running, Compact: true}, func() {
			// One selection across the whole transcript, so text can be copied from any message.
			ui.Column().Style(s.Width(s.Fill), s.Gap(28)).Selectable().Children(func() {
				ui.Show(live(func() bool { return len(conversation.Messages)+len(conversation.queue) == 0 && !p.running }), func() { agentEmptyState(colors, p, a.agentStart()) })
				ui.For(live(t.rows), func(r turnRow) int { return r.first }, func(r turnRow) {
					conversation.chat.Build(func() { t.turn(r) })
				})
				t.queue()
			})
		})
		t.liveBar()
	})
}

// turnRow is where a turn's messages are, and what else tells its view from
// what it was before.
type turnRow struct {
	first   int  // index of its first message
	asked   bool // the first message is the request
	reply   int  // index of the agent's reply, -1 without one
	running bool
	latest  bool
	changed int // designs listed under the reply
}

func (t *transcript) rows() []turnRow {
	var rows []turnRow
	for i, message := range t.conversation.Messages {
		if message.Role == agentchat.RolePerson {
			rows = append(rows, turnRow{first: i, asked: true, reply: -1})
			continue
		}
		if len(rows) == 0 || rows[len(rows)-1].reply >= 0 {
			rows = append(rows, turnRow{first: i})
		}
		last := &rows[len(rows)-1]
		last.reply, last.changed = i, len(message.Changed)
	}
	if t.p.running {
		if len(rows) == 0 || rows[len(rows)-1].reply >= 0 {
			rows = append(rows, turnRow{first: len(t.conversation.Messages), reply: -1})
		}
		rows[len(rows)-1].running = true
	}
	if len(rows) > 0 {
		rows[len(rows)-1].latest = true
	}
	return rows
}

// turn is one request and what the agent did, said and changed for it.
func (t *transcript) turn(row turnRow) {
	view := t.conversation.turn(row.first)
	options := chat.TurnOptions{ID: fmt.Sprintf("turn-%d", row.first), Status: chat.Completed}
	if row.asked {
		request := t.conversation.Messages[row.first]
		options.Prompt = func() { t.prompt(request.Text) }
		options.PromptActions = func() { t.messageActions(request) }
	}
	switch {
	case row.running:
		clock := turnClock(t.p.turn.Started)
		steps := turnSteps{transcript: t, view: view, clock: clock}
		options.Status = chat.Running
		options.StepsFunc = func() []chat.Step {
			t.activity.Get()
			return steps.live()
		}
		options.Progress = func() { t.status(clock) }
	case row.reply >= 0:
		t.reply(&options, view, t.conversation.Messages[row.reply])
		options.RevealActions = !row.latest
	}
	chat.Turn(&view.fold, options)
}

// reply fills in the turn of a finished reply.
func (t *transcript) reply(options *chat.TurnOptions, view *turnView, message agentchat.Message) {
	steps := turnSteps{transcript: t, view: view, steps: message.Steps, failed: message.Ended == agentchat.Failed}
	options.Steps = steps.build(false)
	switch message.Ended {
	case agentchat.Stopped:
		options.Status = chat.Cancelled
	case agentchat.Failed:
		options.Status = chat.Failed
	default:
		options.Summary = "Steps"
		if message.Took > 0 {
			options.Summary = "Worked for " + formatTook(message.Took)
		}
		if folded := steps.build(true); len(folded) > 0 {
			options.Folded = func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					for _, step := range folded {
						step.Message()
					}
				})
			}
		}
	}
	if message.Text != "" {
		options.Final = t.finished(message.Text)
		options.Actions = func() { t.messageActions(message) }
	}
	if message.Ended != "" || len(message.Changed) > 0 {
		options.Footer = func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				agentOutcome(message, t.colors)
				if len(message.Changed) > 0 {
					t.a.agentChanged(&view.changed, message.Changed, t.colors)
					t.a.reviewButton(t.conversation, message.Changed)
				}
			})
		}
	}
}

// prompt is a request as the person typed it, with the designs it names linked.
func (t *transcript) prompt(text string) {
	type shown struct {
		text   string
		linked bool
	}
	content := ui.NewMemo(func() shown {
		linked, found := linkDesigns(text, t.designs(), true)
		return shown{linked, found}
	})
	ui.Column().Style(s.MaxWidth(264), s.MinWidth(0)).Children(func() {
		ui.DynamicOn(content.Get, func(content shown) {
			if content.linked {
				markdown.View(content.text, t.markdown).Style(s.Width(s.Fill))
				return
			}
			components.Text(text).Style(s.FontSize(13), s.TextColor(t.colors.text))
		})
	})
}

// finished is what the agent said, with the designs it names linked.
func (t *transcript) finished(text string) chat.View {
	return func() {
		markdown.View(func() string { return t.link(text) }, t.markdown).Style(s.Width(s.Fill))
	}
}

func (t *transcript) link(text string) string {
	linked, _ := linkDesigns(text, t.designs(), false)
	return linked
}

// messageActions are a message's copy button and when it was sent, with the
// tokens and cost of a reply, and the button on the side the message is
// aligned to.
func (t *transcript) messageActions(message agentchat.Message) {
	when := func() {
		if text := replyFooterText(&message, dateAndClock(message.At, time.Now())); text != "" {
			components.Text(text).Style(s.FontSize(12), s.TextColor(t.colors.muted), s.SingleLine(true))
		}
	}
	copyMessage := func() {
		components.CopyButton(func() string { return message.Text }, components.CopyButtonOptions{
			OnCopy: t.a.cv.sh.desktop.writeText, Label: "Copy message", IconSize: 14,
		}).Style(s.Width(24), s.Height(24), s.Radius(6), s.TextColor(t.colors.muted))
	}
	row := ui.Row().Style(s.Gap(4), s.Align(s.Center))
	if message.Role == agentchat.RoleAgent {
		row.Style(s.Margin(0, 0, 0, -5)) // the icon, not its button, lines up with the text
	}
	row.Children(func() {
		if message.Role == agentchat.RolePerson {
			when()
			copyMessage()
		} else {
			copyMessage()
			when()
		}
	})
}

// turnSteps lays out the steps of one turn.
type turnSteps struct {
	*transcript

	view   *turnView
	steps  []agentchat.Step
	keys   []string              // names each step, the same as the turn grows and once it finished
	clock  *ui.Signal[time.Time] // ticks while the turn runs, nil once it ended
	paused bool                  // the running agent waits for the person's answer
	failed bool                  // the turn ended in failure
}

func (t *turnSteps) running() bool { return t.clock != nil }

// live is the running turn's steps so far, and the question it waits on.
func (t turnSteps) live() []chat.Step {
	t.steps = t.p.turn.Steps
	t.paused = t.p.turnProgress().asked
	steps := t.build(false)
	if len(t.p.turn.Pending) > 0 {
		question := t.p.turn.Pending[0]
		from := subagentLabel(t.steps, question.Request.Parent)
		steps = append(steps, chat.Step{ID: fmt.Sprintf("question-%p", question), Message: func() { t.p.permissionCard(t.colors, question, from) }})
	}
	return steps
}

// stepKeys names each step after what it is: a call by its ID, and others by
// how many of their kind came before.
func stepKeys(steps []agentchat.Step) []string {
	keys, seen := make([]string, len(steps)), map[string]int{}
	for i, step := range steps {
		var key string
		switch {
		case step.Call != nil:
			key = "call-" + step.Call.ID
		case step.Plan != nil:
			key = "plan"
		case step.Notice != nil:
			key = "notice"
		case step.Permission != nil:
			key = "permission"
		case step.Thought:
			key = "thought"
		default:
			key = "said"
		}
		seen[key]++
		if n := seen[key]; n > 1 {
			key = fmt.Sprintf("%s-%d", key, n)
		}
		keys[i] = key
	}
	return keys
}

// version changes when a step among those at the indices does, or their number.
func (t *turnSteps) version(indices []int) uint64 {
	latest := 0
	for _, i := range indices {
		latest = max(latest, t.steps[i].Revision)
	}
	return uint64(latest)<<24 | uint64(len(indices))
}

// build maps the turn's feed onto the steps of a chat turn.
func (t turnSteps) build(folded bool) []chat.Step {
	t.keys = stepKeys(t.steps)
	items := agentchat.Feed(t.steps, t.running() && !t.paused, folded)
	steps := make([]chat.Step, len(items))
	for i, item := range items {
		first := item.Steps[0]
		// What ended the turn shows without being asked for.
		ended := t.failed && i == len(items)-1
		step := chat.Step{ID: t.keys[first], Version: t.version(item.Steps)}
		switch item.Kind {
		case agentchat.FeedMessage:
			step.Message = t.said(first)
		case agentchat.FeedWork:
			t.work(&step, item, ended)
		case agentchat.FeedCall:
			row := t.callRow(first, ended && t.steps[first].Call.Status == agent.ToolFailed)
			step.Message = func() { chat.ActivityRow(row) }
		case agentchat.FeedSubagents:
			var inside []int
			for _, parent := range item.Steps {
				inside = append(inside, t.inside(parent)...)
			}
			step.Version = t.version(append(inside, item.Steps...))
			step.Message = t.subagents(item.Steps)
		case agentchat.FeedUnfinished:
			row := t.unfinishedRow(first)
			step.Message = func() { chat.ActivityRow(row) }
		case agentchat.FeedPlan:
			plan, state, running := t.steps[first].Plan, t.view.activity(t.keys[first], true), t.running()
			step.Message = func() { t.plan(plan, state, running) }
		case agentchat.FeedNotice:
			notice := t.steps[first].Notice
			step.Message = func() { agentNotice(notice, t.colors) }
		case agentchat.FeedPermission:
			trace := t.steps[first].Permission
			from := subagentLabel(t.steps, trace.Parent)
			step.Message = func() { agentPermissionDone(t.keys[first], trace, from, t.colors) }
		}
		steps[i] = step
	}
	return steps
}

// growing reports whether text may still be added to the step at index i: the
// turn runs and nothing follows the step but the plan, which can go again.
func (t *turnSteps) growing(i int) bool {
	return t.running() && !slices.ContainsFunc(t.steps[i+1:], func(step agentchat.Step) bool { return step.Plan == nil })
}

// said is the message at index i, which follows the text while it is still
// being written.
func (t *turnSteps) said(i int) chat.View {
	if !t.growing(i) {
		return t.finished(t.steps[i].Text)
	}
	return func() {
		writing := t.p.writing(i)
		markdown.Stream(func() string {
			w := writing.Get()
			if w.done {
				// Names are linked once they are whole.
				return t.link(w.text)
			}
			return w.text
		}, func() bool { return writing.Get().done }, t.markdown).Style(s.Width(s.Fill))
	}
}

// reasoning is the text of the thought at index i.
func (t *turnSteps) reasoning(i int) chat.View {
	if text := t.steps[i].Text; !t.growing(i) {
		return func() { markdown.View(strings.TrimSpace(text), t.quiet).Style(s.Width(s.Fill)) }
	}
	return func() {
		writing := t.p.writing(i)
		markdown.Stream(func() string { return strings.TrimSpace(writing.Get().text) }, func() bool { return writing.Get().done }, t.quiet).Style(s.Width(s.Fill))
	}
}

// writtenText is the text of a step as far as it has arrived.
type writtenText struct {
	text string
	done bool
}

// writing follows the text of the running turn's step at index i, a message or
// a thought. It is done while another step follows it.
func (p *agentPanel) writing(i int) *ui.Memo[writtenText] {
	isText := func(step agentchat.Step) bool { return step.Call == nil && !step.Meta() }
	// Steps inserted before it move the step, but never another text past it.
	before := 0
	for _, step := range p.turn.Steps[:i] {
		if isText(step) {
			before++
		}
	}
	latest := writtenText{text: p.turn.Steps[i].Text}
	return ui.NewMemo(func() writtenText {
		revision.Get()
		texts := 0
		at := slices.IndexFunc(p.turn.Steps, func(step agentchat.Step) bool {
			if !isText(step) {
				return false
			}
			texts++
			return texts > before
		})
		if at < 0 { // the turn ended
			latest.done = true
			return latest
		}
		latest = writtenText{text: p.turn.Steps[at].Text, done: at < len(p.turn.Steps)-1}
		return latest
	})
}
