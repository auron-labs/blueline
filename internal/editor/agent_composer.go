package editor

// The Agent panel's footer: the message card with its attach, skill and model
// controls, and the row below it that picks the local agent.

import (
	"blueline/internal/toolhost"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// The prompt field's height bounds, in lines of its text.
const (
	composerMinLines = 3
	composerMaxLines = 10
)

// agentComposer is the request being written: what it carries (selection,
// attachments, skill), the prompt, and the controls that shape and send it.
// dragging shows that files are being dragged over the panel.
func (a *editorApp) agentComposer(colors agentPalette, dragging *ui.Signal[bool]) {
	p := a.panel()
	c := ui.Current()
	running := live(func() bool { return p.running })
	selected := live(func() string {
		if layers := a.agentSelection(); len(layers) > 0 && !p.running {
			return summarizeLayers(layers)
		}
		return ""
	})
	ui.DynamicOn(selected, func(summary string) {
		if summary == "" {
			return
		}
		ui.Row().Style(s.Gap(6)).Children(func() {
			components.Text("Selected: "+summary).Style(s.Grow(1), s.FontSize(12))
			components.Button("×", components.ButtonSecondary).Label("Remove selection from request").OnClick(func() { p.droppedSelection = selectionKey(a.cv.Sel) })
		})
	})
	attached := live(func() string {
		paths := make([]string, len(p.attachments))
		for i, attachment := range p.attachments {
			paths[i] = attachment.Path
		}
		return strings.Join(paths, "\n")
	})
	ui.DynamicOn(attached, func(string) {
		for _, attachment := range p.attachments {
			ui.Row().Key("attachment-" + attachment.Path).Style(s.Gap(6)).Children(func() {
				components.Text(attachment.Name()).Style(s.Grow(1), s.FontSize(12))
				components.Button("×", components.ButtonSecondary).Label("Remove " + attachment.Name()).Disabled(running).OnClick(func() {
					p.attachments = slices.DeleteFunc(p.attachments, func(other toolhost.Attachment) bool { return other.Path == attachment.Path })
					discardPasted([]toolhost.Attachment{attachment})
				})
			})
		}
	})
	ui.DynamicOn(live(func() string {
		if p.skill == nil {
			return ""
		}
		return p.skill.name
	}), func(name string) {
		if name == "" {
			return
		}
		ui.Row().Style(s.Gap(6)).Children(func() {
			components.Text("Skill: "+name).Style(s.Grow(1), s.FontSize(12))
			components.Button("×", components.ButtonSecondary).Label("Remove skill from request").Disabled(running).OnClick(func() { p.skill = nil })
		})
	})
	ui.Show(live(func() bool {
		open := p.skillMenuOpen()
		if !open {
			p.skillIndex, p.skillHover = 0, ""
		}
		return open
	}), func() { a.skillMenuView(colors) })
	ui.Show(live(func() bool {
		open := a.panel().mentionMenuOpen()
		if open && !p.mentionOpen {
			p.mentionFiles = mentionCandidates(a.agentWorkDir(), a.activeProject())
		}
		p.mentionOpen = open
		return open
	}), func() { a.mentionMenuView(colors) })
	card := ui.Column().Key("agent-composer-card").Style(s.Width(s.Fill), s.Padding(12), s.Radius(10), s.Gap(12), s.Background(colors.inset),
		s.Dynamic(func() s.Attr {
			if dragging.Get() {
				return s.Of(s.BorderWidth(2), s.BorderColor(colors.accent))
			}
			return s.Of(s.BorderWidth(1), s.BorderColor(colors.outline))
		}))
	card.Children(func() {
		// Writing on closes a menu opened with the control, so Enter sends.
		prompt := bound(func() string { return p.prompt }, func(v string) { p.prompt, p.skillMenu = v, false })
		field := ui.TextAreaBase(prompt).Lines(composerMinLines, composerMaxLines).Placeholder("Describe a change, or type / for commands").OnTextKey(a.composerKey).OnPaste(a.pasteIntoPrompt).ReadOnly(running)
		field.Style(s.Width(s.Fill), s.Padding(0), s.FontSize(13), s.TextColor(colors.text)).Label("Message to agent").Key("agent-prompt")
		// The menus and list continuation read the caret as of the last input.
		field.ObserveInput(func(ui.InputEvent) {
			c.Post(func() {
				_, p.caret = field.TextSelection()
				changed()
			})
		})
		ui.Watch(live(func() *promptEdit { return p.completion }), func(edit, _ *promptEdit) {
			if edit == nil {
				return
			}
			p.completion = nil
			field.ReplaceText(edit.start, edit.end, edit.text)
			_, p.caret = field.TextSelection()
		})
		ui.Watch(live(func() bool { return p.focusPrompt }), func(focus, _ bool) {
			if focus {
				p.focusPrompt = false
				field.Focus()
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center)).Children(func() {
			composerIconButton(colors, lucide.Paperclip(), "Attach files").Key("agent-attach").Disabled(live(func() bool { return p.running || a.win == nil })).OnClick(a.attachAgentFiles)
			composerIconButton(colors, lucide.Slash(), "Commands and skills").Key("agent-skills").Disabled(running).OnClick(func() { p.skillMenu, p.focusPrompt = !p.skillMenu, true })
			ui.Spacer().Style(s.Grow(1))
			a.modelChip(colors, card)
			a.usageMeter(colors, card)
			ui.Show(running, func() {
				stop := components.Button("", components.ButtonGhost).Label("Cancel agent").Style(s.Height(28), s.Padding(0, 10), s.NoShrink(true), s.Radius(14), s.BorderWidth(1), s.BorderColor(colors.outline))
				stop.Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Column().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(colors.text))
						components.Text("Stop").Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text))
					})
				})
				stop.OnClick(p.stopTurn)
			}, func() {
				send := components.Button("", components.ButtonGhost).Label("Send to agent").Style(s.Height(28), s.Padding(0, 12), s.NoShrink(true), s.Radius(14), s.Background(colors.line))
				send.Children(func() {
					components.Text("Send").Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text))
				})
				send.Disabled(live(func() bool { return a.win == nil || a.sendBlocked() })).OnClick(a.startAgent)
			})
		})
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

func composerIconButton(colors agentPalette, icon *ui.SVG, label string) ui.Element {
	return components.IconButton(icon, label, components.IconButtonPlain).Style(s.Width(28), s.Height(28), s.Radius(6), s.TextColor(colors.muted))
}

// agentProviderRow picks the local agent and rescans for installed ones.
func (a *editorApp) agentProviderRow(colors agentPalette) {
	p := a.panel()
	ui.Row().Style(s.Width(s.Fill), s.Padding(0, 4), s.Align(s.Center)).Children(func() {
		picker := components.Button("", components.ButtonGhost).Key("agent-provider").Label("Local agent").Style(s.Height(24), s.Padding(0, 4)).Disabled(live(func() bool { return p.running || p.discovering || len(p.providers) == 0 }))
		picker.Children(func() {
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				components.Icon(lucide.Bot()).Style(s.Width(12), s.Height(12), s.TextColor(colors.muted))
				ui.Text(live(func() string {
					if p.provider == "" {
						return "Local agent"
					}
					return p.provider
				})).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(colors.muted), s.SingleLine(true))
				components.Icon(lucide.ChevronDown()).Style(s.Width(12), s.Height(12), s.TextColor(colors.muted))
			})
		})
		picker.PopoverMenuButton(func(m *ui.Menu) {
			for _, provider := range p.providers {
				m.Item(provider.Name).Radio(provider.Name == p.provider).OnClick(act(func() {
					if p.provider != provider.Name {
						p.endSession()
					}
					p.provider = provider.Name
					a.loadAgentOptions()
				}))
			}
		})
		ui.Spacer().Style(s.Grow(1))
		components.IconButton(lucide.RotateCw(), "Refresh local agents", components.IconButtonPlain).Style(s.Width(24), s.Height(24), s.Radius(6), s.TextColor(colors.muted)).Disabled(live(func() bool { return p.running || p.discovering || a.win == nil })).OnClick(a.refreshAgentProviders)
	})
}
