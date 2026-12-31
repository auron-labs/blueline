package editor

// The message being written to the agent, with what it carries and its attach,
// skill and model controls.

import (
	"blueline/internal/toolhost"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/auron-labs/mygo/onevra/components/chat"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// agentComposer is the request being written: what it carries (selection,
// attachments, skill), the prompt, and the controls that shape and send it.
// dragging shows that files are being dragged over the panel.
func (a *editorApp) agentComposer(colors agentPalette, dragging *ui.Signal[bool]) {
	p := a.panel()
	c := ui.Current()
	post := onContext(c)
	ui.Show(live(func() bool {
		open := p.skillMenuOpen()
		if !open {
			p.skillIndex, p.skillHover = 0, ""
		}
		return open
	}), func() {
		a.findProjectGuidance(post)
		a.skillMenuView(colors)
	})
	ui.Show(live(p.mentionMenuOpen), func() {
		a.scanMentions(post)
		a.mentionMenuView(colors)
	})
	modelOpen := bound(func() bool { return p.modelOpen }, func(v bool) { p.modelOpen = v })
	// Writing on closes a menu opened with the control, so Enter sends.
	prompt := bound(func() string { return p.prompt }, func(v string) { p.prompt, p.skillMenu = v, false })
	composer := chat.Composer(prompt, chat.ComposerOptions{
		Label: "Message to agent", Placeholder: "Describe a change, or type / for commands", SendLabel: "Send", StopLabel: "Stop",
		Running: live(func() bool { return p.running }), SendDisabled: live(a.sendBlocked), StopDisabled: live(func() bool { return p.stopping }),
		HasAttachments: live(func() bool { return a.requestContextKey() != "" }), Attachments: a.requestContext,
		Accessory: func() {
			chat.IconAction("Attach files", lucide.Paperclip).Key("agent-attach").Disabled(live(func() bool { return a.win == nil })).OnClick(a.attachAgentFiles)
			chat.IconAction("Commands and skills", lucide.Slash).Key("agent-skills").OnClick(func() { p.skillMenu, p.focusPrompt = !p.skillMenu, true })
			a.modelChip(modelOpen)
		},
		Trailing: func() { a.usageMeter(colors) },
		OnKey:    a.composerKey, OnPaste: a.pasteIntoPrompt, OnSend: a.sendDraft, OnStop: p.stopTurn,
	})
	composer.Card.Key("agent-composer-card").Style(s.Background(colors.inset), s.When(dragging.Get, s.BorderColor(colors.accent)))
	composer.Input.Style(s.MinHeight(0)) // the message starts as one line
	// The menus and list continuation read the caret as of the last input.
	composer.Input.ObserveInput(func(ui.InputEvent) {
		c.Post(func() {
			_, p.caret = composer.Input.TextSelection()
			changed()
		})
	})
	ui.Watch(live(func() *promptEdit { return p.completion }), func(edit, _ *promptEdit) {
		if edit == nil {
			return
		}
		p.completion = nil
		composer.Input.ReplaceText(edit.start, edit.end, edit.text)
		_, p.caret = composer.Input.TextSelection()
	})
	ui.Watch(live(func() bool { return p.focusPrompt }), func(focus, _ bool) {
		if focus {
			p.focusPrompt = false
			composer.Input.Focus()
		}
	})
	a.modelMenu(composer.Card, modelOpen)
	p.usageMenu(composer.Card)
}

// requestContextKey changes with what the message carries, and is empty when it
// carries nothing.
func (a *editorApp) requestContextKey() string {
	p := a.panel()
	var key strings.Builder
	if layers := a.agentSelection(); len(layers) > 0 {
		fmt.Fprintf(&key, "selection %s\n", summarizeLayers(layers))
	}
	for _, attachment := range p.attachments {
		fmt.Fprintf(&key, "file %s\n", attachment.Path)
	}
	for _, batch := range p.preparing {
		fmt.Fprintf(&key, "preparing %p\n", batch)
	}
	if p.skill != nil {
		fmt.Fprintf(&key, "skill %s\n", p.skill.id())
	}
	return key.String()
}

// requestContext is what the message carries besides its text, each part with
// its own way to leave it out.
func (a *editorApp) requestContext() {
	p := a.panel()
	ui.DynamicOn(live(a.requestContextKey), func(string) {
		if layers := a.agentSelection(); len(layers) > 0 {
			chat.Attachment(chat.AttachmentOptions{Label: summarizeLayers(layers), Icon: lucide.SquareDashedMousePointer, RemoveLabel: "Remove selection from request", OnRemove: func() {
				p.droppedSelection = selectionKey(a.cv.Sel)
			}})
		}
		for _, attachment := range p.attachments {
			icon := lucide.FileText
			if attachment.IsImage() {
				icon = lucide.Image
			}
			chat.Attachment(chat.AttachmentOptions{Label: attachment.Name(), Icon: icon, RemoveLabel: "Remove " + attachment.Name(), OnRemove: func() {
				p.attachments = slices.DeleteFunc(slices.Clone(p.attachments), func(other toolhost.Attachment) bool { return other.Path == attachment.Path })
				discardPasted([]toolhost.Attachment{attachment})
			}})
		}
		for _, batch := range p.preparing {
			for _, name := range batch.names {
				chat.Attachment(chat.AttachmentOptions{Label: name, Preparing: true})
			}
		}
		if p.skill != nil {
			chat.Attachment(chat.AttachmentOptions{Label: p.skill.name, Icon: lucide.BookOpen, RemoveLabel: "Remove skill from request", OnRemove: func() { p.skill = nil }})
		}
	})
}

// listItem matches a bullet ("- ", "* ", "+ ") or numbered ("1. ", "1) ") list
// marker at the start of a line, after any indent.
var listItem = regexp.MustCompile(`^(\s*)(?:([-*+])|(\d+)([.)]))[ \t]+`)

// continueList handles Shift+Enter in a list item: it starts the next item
// with the following marker, or, when the item is empty, ends the list by
// removing its marker. It reports false when the caret's line is not a list
// item, so the field breaks the line itself.
func (p *agentPanel) continueList(text string) bool {
	runes := []rune(text)
	caret := min(max(p.caret, 0), len(runes))
	before := string(runes[:caret])
	line := before[strings.LastIndex(before, "\n")+1:]
	lineStart := caret - utf8.RuneCountInString(line)
	m := listItem.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	if strings.TrimSpace(line[len(m[0]):]) == "" {
		p.completion = &promptEdit{start: lineStart, end: caret}
		return true
	}
	marker := m[1] + m[2] + " "
	if m[3] != "" {
		n, err := strconv.Atoi(m[3])
		if err != nil {
			return false
		}
		marker = m[1] + strconv.Itoa(n+1) + m[4] + " "
	}
	p.completion = &promptEdit{start: caret, end: caret, text: "\n" + marker}
	return true
}
