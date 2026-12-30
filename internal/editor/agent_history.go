package editor

import (
	"blueline/internal/agentchat"
	"blueline/internal/textfmt"
	"blueline/internal/toolhost"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo/framework/logging"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/dustin/go-humanize"
)

// agentHistoryDir is where the current project's (or standalone design's)
// conversations are saved, or "" when there is nowhere to keep them.
func (a *editorApp) agentHistoryDir() string {
	scope := ""
	if project := a.activeProject(); project != nil {
		scope = project.Path
	} else if a.doc != nil {
		scope = a.doc.Path()
	}
	if scope == "" {
		return ""
	}
	dir, err := agentchat.Dir(scope)
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "editorApp.agentHistoryDir", "editor", fmt.Errorf("agent: %w", err))
		return ""
	}
	return dir
}

// syncAgentScope shows the conversations of the project the panel now belongs
// to, which are read in the background and arrive through post. It waits while
// a turn runs so its output reaches the conversation that started it, and while
// the design's project is not known yet.
func (a *editorApp) syncAgentScope(post func(func())) {
	p := a.panel()
	if p.running || !a.projectKnown() {
		return
	}
	dir := a.agentHistoryDir()
	if dir == p.scope {
		return
	}
	for _, conversation := range p.conversations {
		conversation.endSession()
		for _, request := range conversation.queue {
			discardPasted(request.attachments)
		}
	}
	p.scope, p.conversations, p.selected = dir, nil, ""
	p.historyOpen, p.loadingHistory = false, dir != ""
	if dir == "" {
		return
	}
	conversationFiles.queue(post, "editorApp.syncAgentScope", func() func() {
		loaded := loadConversations(dir)
		return func() {
			if p.scope != dir {
				return
			}
			p.loadingHistory = false
			for _, conversation := range loaded {
				if p.find(conversation.ID) == nil {
					p.conversations = append(p.conversations, conversation)
				}
			}
		}
	})
}

// conversationQueue does the work on saved conversations off the UI thread, one
// piece at a time in the order it was queued, so that a save never overtakes a
// later one and a read sees the saves before it.
type conversationQueue struct {
	last chan struct{} // closed when the piece queued last is done
}

var conversationFiles conversationQueue

// queue is inBackground for work on saved conversations. Call it on the UI
// thread.
func (q *conversationQueue) queue(post func(func()), name string, work func() (done func())) {
	before, done := q.last, make(chan struct{})
	q.last = done
	inBackground(post, name, func() func() {
		defer close(done)
		if before != nil {
			<-before
		}
		return work()
	})
}

// wait returns once the work queued so far is done.
func (q *conversationQueue) wait() {
	if q.last != nil {
		<-q.last
	}
}

// loadConversations reads every saved conversation in dir. One that cannot be
// read is logged and skipped.
func loadConversations(dir string) []*agentConversation {
	loaded, err := agentchat.Load(dir)
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "loadConversations", "editor", fmt.Errorf("agent: %w", err))
	}
	conversations := make([]*agentConversation, len(loaded))
	for i, conversation := range loaded {
		conversations[i] = &agentConversation{Conversation: *conversation}
	}
	return conversations
}

// saveConversation saves the conversation as it is now, in the background. A
// failure is logged.
func saveConversation(ctx context.Context, c *agentConversation) {
	c.Updated = time.Now()
	saved := c.Conversation
	saved.Messages = slices.Clone(c.Messages)
	ctx = context.WithoutCancel(ctx)
	conversationFiles.queue(nil, "saveConversation", func() func() {
		if err := saved.Save(); err != nil {
			logging.ReportUnexpected(ctx, slog.Default(), "saveConversation", "editor", fmt.Errorf("agent: saving conversation: %w", err))
		}
		return nil
	})
}

// removeConversation takes a conversation off the list and deletes it in the
// background; one that cannot be deleted comes back. Removing the current one
// leaves an empty panel.
func (p *agentPanel) removeConversation(post func(func()), id string) {
	conversation := p.find(id)
	if p.running || conversation == nil {
		return
	}
	conversation.endSession()
	p.conversations = slices.DeleteFunc(p.conversations, func(c *agentConversation) bool { return c.ID == id })
	if p.selected == id {
		p.selected = ""
		p.newConversation()
	}
	saved := agentchat.Conversation{ID: conversation.ID, Dir: conversation.Dir}
	var attachments []toolhost.Attachment
	for _, request := range conversation.queue {
		attachments = append(attachments, request.attachments...)
	}
	conversationFiles.queue(post, "agentPanel.removeConversation", func() func() {
		err := saved.Remove()
		if err == nil {
			removePasted(attachments)
			return nil
		}
		logging.ReportUnexpected(context.Background(), slog.Default(), "agentPanel.removeConversation", "editor", fmt.Errorf("agent: %w", err))
		return func() {
			if p.scope == conversation.Dir {
				p.conversations = append(p.conversations, conversation)
			}
			p.notice = "Could not remove the conversation."
		}
	})
}

// agentHeader is the row at the top of the panel: the current conversation,
// opening the earlier ones, the design system the design is linked to, and New.
// The title gives way to the rest.
func (a *editorApp) agentHeader(colors agentPalette) {
	p := a.panel()
	running := live(func() bool { return p.running })
	ui.Row().Key("agent-history").Style(s.Width(s.Fill), s.Height(44), s.NoShrink(true), s.Padding(0, 8, 0, 10), s.Gap(4), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colors.line)).Children(func() {
		components.Button("", components.ButtonGhost).Key("toggle").Label("Agent conversations").Disabled(running).Style(s.MinWidth(0), s.Shrink(1), s.Height(28), s.Padding(0, 6), s.Radius(6), s.Justify(s.Start)).
			OnClick(func() { p.historyOpen = !p.historyOpen }).Children(func() {
			ui.Row().Style(s.MinWidth(0), s.Gap(4), s.Align(s.Center)).Children(func() {
				ui.Text(live(func() string {
					if p.historyOpen {
						return "Conversations"
					}
					return p.conversation().Title()
				})).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.Ellipsis("…"))
				ui.Show(live(func() bool { return p.historyOpen }), func() {
					components.Icon(lucide.ChevronUp()).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
				}, func() {
					components.Icon(lucide.ChevronDown()).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
				})
			})
		})
		ui.Row().Style(s.Grow(1))
		a.designSystemChip(colors)
		components.IconButton(lucide.SquarePen(), "New conversation", components.IconButtonPlain).Style(s.Width(28), s.Height(28), s.NoShrink(true), s.Radius(6), s.TextColor(colors.secondary)).Disabled(running).OnClick(p.newConversation)
	})
}

// conversationListKey changes with what the conversation list shows.
func (p *agentPanel) conversationListKey() string {
	var key strings.Builder
	fmt.Fprintf(&key, "%s|%t", p.conversation().ID, p.loadingHistory)
	for _, conversation := range p.conversations {
		fmt.Fprintf(&key, "|%s|%d|%s", conversation.ID, conversation.Updated.UnixNano(), conversation.Title())
	}
	return key.String()
}

// conversationList lists the saved conversations, newest first and grouped by
// day, in place of the transcript.
func (a *editorApp) conversationList(colors agentPalette) {
	p := a.panel()
	ui.ScrollView().Key("agent-conversations").Style(s.Grow(1), s.Width(s.Fill), s.Padding(8, 16)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
			ui.DynamicOn(live(p.conversationListKey), func(string) {
				if p.loadingHistory {
					ui.Row().Key("loading").Style(s.Width(s.Fill), s.Padding(0, 8), s.Gap(8), s.Align(s.Center)).Children(func() {
						agentSpinner("Loading conversations", 14)
						components.Text("Loading conversations…").Style(s.FontSize(13), s.TextColor(colors.muted))
					})
				}
				current := p.conversation()
				ordered := slices.Clone(p.conversations)
				slices.SortStableFunc(ordered, func(x, y *agentConversation) int { return y.Updated.Compare(x.Updated) })
				now := time.Now()
				today := func(t time.Time) bool { return textfmt.SameDay(t, now) }
				for _, group := range []struct {
					title string
					match func(*agentConversation) bool
				}{
					{"Today", func(x *agentConversation) bool { return today(x.Updated) }},
					{"Earlier", func(x *agentConversation) bool { return !today(x.Updated) }},
				} {
					var rows []*agentConversation
					for _, conversation := range ordered {
						if group.match(conversation) {
							rows = append(rows, conversation)
						}
					}
					if len(rows) == 0 {
						continue
					}
					ui.Column().Key(group.title).Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
						components.Text(group.title).Style(s.FontSize(12), s.TextColor(colors.muted), s.Padding(0, 8, 4))
						for _, conversation := range rows {
							a.conversationRow(colors, conversation, conversation.ID == current.ID, now)
						}
					})
				}
			})
		})
	})
}

func (a *editorApp) conversationRow(colors agentPalette, conversation *agentConversation, current bool, now time.Time) {
	p, post := a.panel(), onContext(ui.Current())
	row := ui.Row().Key("conversation-"+conversation.ID).Style(s.Width(s.Fill), s.Height(32), s.Radius(6), s.Align(s.Center)).Group()
	titleColor, weight := colors.secondary, 400
	if current {
		row.Style(s.Background(colors.raised))
		titleColor, weight = colors.text, 500
	}
	remove := func() ui.Element {
		return components.IconButton(lucide.X(), "Remove conversation "+conversation.Title(), components.IconButtonPlain).Key("remove").Style(s.Width(28), s.Height(28), s.TextColor(colors.muted)).OnClick(func() { p.removeConversation(post, conversation.ID) })
	}
	row.Children(func() {
		components.Button("", components.ButtonGhost).Key("open").Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.Padding(0, 8), s.TextAlign(s.Start)).Label("Open conversation " + conversation.Title()).OnClick(func() {
			if p.selected != conversation.ID {
				p.endSession()
			}
			p.selected, p.historyOpen = conversation.ID, false
		}).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				components.Text(conversation.Title()).Style(s.FontSize(13), s.FontWeight(s.Weight(weight)), s.TextColor(titleColor), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
				// Remove shows on the current row and the one under the pointer; the
				// others show their age in its place.
				if !current {
					components.Text(conversationAge(conversation.Updated, now)).Style(s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true), s.GroupHover(s.Opacity(0)))
				}
			})
		})
		switch {
		case current:
			remove()
		default:
			remove().Style(s.Position(s.Absolute), s.Top(2), s.Right(0), s.Opacity(0), s.GroupHover(s.Opacity(1)), s.FocusVisible(s.Opacity(1)))
		}
	})
}

// conversationAges word how long ago a conversation was last active,
// compactly: "now", "12m", "3h", "2d".
var conversationAges = []humanize.RelTimeMagnitude{
	{D: time.Minute, Format: "now"},
	{D: time.Hour, Format: "%dm", DivBy: time.Minute},
	{D: humanize.Day, Format: "%dh", DivBy: time.Hour},
	{D: humanize.Week, Format: "%dd", DivBy: humanize.Day},
}

// conversationAge is how long ago a conversation was last active, then the
// date.
func conversationAge(t, now time.Time) string {
	if ago, ok := textfmt.Ago(t, now, conversationAges); ok {
		return ago
	}
	return textfmt.Date(t, now)
}

// outlinedIconButton is a 28pt icon button with an outlined face.
func outlinedIconButton(colors chromePalette, icon *ui.SVG, label string) ui.Element {
	return components.IconButton(icon, label, components.IconButtonPlain).Style(s.Width(28), s.Height(28), s.Radius(6), s.BorderWidth(1), s.BorderColor(colors.border))
}
