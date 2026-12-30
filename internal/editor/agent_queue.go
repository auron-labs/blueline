package editor

import (
	"slices"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/components/chat"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// queue lists the messages still to be sent, after the turns.
func (t *transcript) queue() {
	queue := live(func() []*agentRequest { return slices.Clone(t.conversation.queue) })
	ui.Show(live(func() bool { return len(t.conversation.queue) > 0 }), func() {
		ui.Column().Key("agent-queue").Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
			ui.For(queue, func(r *agentRequest) *agentRequest { return r }, t.queued)
		})
	})
}

// queued is one message waiting for the turns before it or, while the queue is
// held, for the person, who can send the first one.
func (t *transcript) queued(request *agentRequest) {
	a, p, conversation := t.a, t.p, t.conversation
	held := live(func() bool { return conversation.held })
	next := live(func() bool {
		return conversation.held && len(conversation.queue) > 0 && conversation.queue[0] == request
	})
	blocked := live(func() bool { return !p.running && !request.sendable() })
	chat.Message(true, func() {
		chat.Bubble(func() {
			components.Text(request.shown()).Style(s.MaxWidth(264), s.MinWidth(0), s.FontSize(13), s.TextColor(t.colors.secondary))
		}).Style(s.Background(s.Transparent), s.BorderWidth(1), s.BorderStyle(s.Dashed), s.BorderColor(t.colors.outline))
		ui.Row().Style(s.Margin(4, 0, 0), s.Height(24), s.Gap(4), s.Align(s.Center)).Children(func() {
			ui.Show(held, func() {
				components.Text("Not sent").Style(style12(t.colors.muted))
			}, func() {
				components.Text("Queued").Style(style12(t.colors.muted))
			})
			ui.Show(next, func() {
				components.Button("Send now", components.ButtonOutline).Style(s.Height(24), s.Padding(0, 8), s.Margin(0, 0, 0, 4), s.FontSize(12)).
					Disabled(blocked).OnClick(func() { p.releaseQueue(conversation) })
			})
			action := func(icon *ui.SVG, label string) ui.Element {
				return components.IconButton(icon, label, components.IconButtonPlain).Style(s.Width(24), s.Height(24), s.Radius(6), s.TextColor(t.colors.muted))
			}
			action(lucide.Pencil(), "Edit queued message").OnClick(func() { a.editQueued(conversation, request) })
			action(lucide.X(), "Remove queued message").OnClick(func() {
				if conversation.unqueue(request) {
					discardPasted(request.attachments)
				}
			})
		})
	})
}
