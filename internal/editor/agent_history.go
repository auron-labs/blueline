package editor

import (
	"blueline/internal/agentchat"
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

// syncAgentScope loads the saved conversations of the project the panel now
// belongs to. It waits while a turn runs so its output reaches the
// conversation that started it.
func (a *editorApp) syncAgentScope() {
	p := a.panel()
	dir := a.agentHistoryDir()
	if p.running || dir == p.scope {
		return
	}
	for _, conversation := range p.conversations {
		conversation.endSession()
	}
	p.scope, p.conversations, p.selected = dir, loadConversations(dir), ""
	p.historyOpen = false
}

// loadConversations reads every saved conversation in dir. One that cannot be
// read is logged and skipped.
func loadConversations(dir string) []*agentConversation {
	if dir == "" {
		return nil
	}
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

// saveConversation saves the conversation, logging a failure.
func saveConversation(ctx context.Context, c *agentConversation) {
	if err := c.Save(); err != nil {
		logging.ReportUnexpected(context.WithoutCancel(ctx), slog.Default(), "saveConversation", "editor", fmt.Errorf("agent: saving conversation: %w", err))
	}
}

// removeConversation deletes a saved conversation; removing the current one
// leaves an empty panel.
func (a *editorApp) removeConversation(id string) {
	p := a.panel()
	conversation := p.find(id)
	if p.running || conversation == nil {
		return
	}
	if err := conversation.Remove(); err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "editorApp.removeConversation", "editor", fmt.Errorf("agent: %w", err))
		p.notice = "Could not remove the conversation."
		return
	}
	conversation.endSession()
	p.conversations = slices.DeleteFunc(p.conversations, func(c *agentConversation) bool { return c.ID == id })
	if p.selected == id {
		p.selected = ""
		p.newConversation()
	}
}

func relativeTime(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
	}
	return t.Format("Jan 2, 2006")
}

// conversationMenu is the row at the top of the panel: the current
// conversation, opening the earlier ones, and New.
func (a *editorApp) conversationMenu(colors agentPalette) {
	p := a.panel()
	running := live(func() bool { return p.running })
	ui.Row().Key("agent-history").Style(s.Width(s.Fill), s.Height(44), s.Padding(0, 8, 0, 16), s.Gap(6), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colors.line)).Children(func() {
		components.Button("", components.ButtonGhost).Key("toggle").Label("Agent conversations").Disabled(running).Style(s.MinWidth(0), s.Shrink(1), s.Height(28), s.Padding(0, 6, 0, 0), s.Radius(6), s.Justify(s.Start)).
			OnClick(func() { p.historyOpen = !p.historyOpen }).Children(func() {
			ui.Row().Style(s.MinWidth(0), s.Gap(6), s.Align(s.Center)).Children(func() {
				components.Icon(lucide.Sparkles()).Style(s.Width(16), s.Height(16), s.TextColor(colors.muted))
				ui.Text(live(func() string {
					if p.historyOpen {
						return "Conversations"
					}
					return p.conversation().Title()
				})).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.MinWidth(0), s.Shrink(1), s.SingleLine(true))
				ui.Show(live(func() bool { return p.historyOpen }), func() {
					components.Icon(lucide.ChevronUp()).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
				}, func() {
					components.Icon(lucide.ChevronDown()).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
				})
			})
		})
		ui.Row().Style(s.Grow(1))
		agentIconButton(colors, lucide.SquarePen(), "New conversation").Disabled(running).OnClick(p.newConversation)
	})
}

// conversationListKey changes with what the conversation list shows.
func (p *agentPanel) conversationListKey() string {
	var key strings.Builder
	key.WriteString(p.conversation().ID)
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
				current := p.conversation()
				ordered := slices.Clone(p.conversations)
				slices.SortStableFunc(ordered, func(x, y *agentConversation) int { return y.Updated.Compare(x.Updated) })
				now := time.Now()
				today := func(t time.Time) bool { return sameDay(t, now) }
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

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Local().Date()
	by, bm, bd := b.Local().Date()
	return ay == by && am == bm && ad == bd
}

func (a *editorApp) conversationRow(colors agentPalette, conversation *agentConversation, current bool, now time.Time) {
	p := a.panel()
	row := ui.Row().Key("conversation-"+conversation.ID).Style(s.Width(s.Fill), s.Height(32), s.Radius(6), s.Align(s.Center)).Group()
	titleColor, weight := colors.secondary, 400
	if current {
		row.Style(s.Background(colors.raised))
		titleColor, weight = colors.text, 500
	}
	remove := func() ui.Element {
		return components.IconButton(lucide.X(), "Remove conversation "+conversation.Title(), components.IconButtonPlain).Key("remove").Style(s.Width(28), s.Height(28), s.TextColor(colors.muted)).OnClick(func() { a.removeConversation(conversation.ID) })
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

// conversationAge is how long ago a conversation was last active, compactly:
// "now", "12m", "3h", "2d", then the date.
func conversationAge(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
	case t.Year() == now.Year():
		return t.Local().Format("Jan 2")
	}
	return t.Local().Format("Jan 2, 2006")
}

// agentIconButton is a 28pt icon button of the agent panel's header.
func agentIconButton(colors agentPalette, icon *ui.SVG, label string) ui.Element {
	return components.IconButton(icon, label, components.IconButtonPlain).Style(s.Width(28), s.Height(28), s.Radius(6), s.TextColor(colors.secondary))
}

// outlinedIconButton is a 28pt icon button with an outlined face.
func outlinedIconButton(colors chromePalette, icon *ui.SVG, label string) ui.Element {
	return components.IconButton(icon, label, components.IconButtonPlain).Style(s.Width(28), s.Height(28), s.Radius(6), s.BorderWidth(1), s.BorderColor(colors.border))
}
