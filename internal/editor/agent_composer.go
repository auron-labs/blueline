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
	"github.com/auron-labs/mygo/ui"
)

// The prompt field's height bounds, in lines of its text.
const (
	composerMinLines = 3
	composerMaxLines = 10
)

// agentComposer is the request being written: what it carries (selection,
// attachments, skill), the prompt, and the controls that shape and send it.
func (a *editorApp) agentComposer(c *ui.Context, colors agentPalette, fileOver bool) {
	p := a.panel()
	if layers := a.agentSelection(); len(layers) > 0 && !p.running {
		ui.Row(c).Gap(6).Children(func() {
			components.Text(c, "Selected: "+summarizeLayers(layers)).Grow(1).Wrap().FontSize(12)
			components.Button(c, "×", components.ButtonSecondary).Label("Remove selection from request").OnClick(func() { p.droppedSelection = selectionKey(a.cv.Sel) })
		})
	}
	for _, attachment := range p.attachments {
		ui.Row(c.Key("attachment-" + attachment.Path)).Gap(6).Children(func() {
			components.Text(c, attachment.Name()).Grow(1).Wrap().FontSize(12)
			components.Button(c, "×", components.ButtonSecondary).Label("Remove " + attachment.Name()).Disabled(p.running).OnClick(func() {
				p.attachments = slices.DeleteFunc(p.attachments, func(other toolhost.Attachment) bool { return other.Path == attachment.Path })
				discardPasted([]toolhost.Attachment{attachment})
			})
		})
	}
	if p.skill != nil {
		ui.Row(c).Gap(6).Children(func() {
			components.Text(c, "Skill: "+p.skill.name).Grow(1).Wrap().FontSize(12)
			components.Button(c, "×", components.ButtonSecondary).Label("Remove skill from request").Disabled(p.running).OnClick(func() { p.skill = nil })
		})
	}
	if p.skillMenuOpen() {
		a.skillMenuView(c, colors)
	}
	open := a.mentionMenuOpen()
	if open && !p.mentionOpen {
		p.mentionFiles = mentionCandidates(a.agentWorkDir(), a.activeProject())
	}
	p.mentionOpen = open
	if open {
		a.mentionMenuView(c, colors)
	}
	card := ui.Column(c.Key("agent-composer-card")).FillWidth().Padding(12).Radius(10).Gap(12).Background(colors.inset)
	if fileOver {
		card.Border(2, colors.accent)
	} else {
		card.Border(1, colors.outline)
	}
	var modelChip, meter ui.Element
	usage := p.conversation().totalUsage(p.usage)
	card.Children(func() {
		placeholder := "Describe a change, or type / for skills"
		if p.running {
			placeholder = "Working…"
		}
		field := ui.TextAreaBase(c.Key("agent-prompt"), &p.prompt).Lines(composerMinLines, composerMaxLines).FillWidth().Padding(0).FontSize(13).TextColor(colors.text).Placeholder(placeholder).Label("Message to agent").ReadOnly(p.running).OnTextKey(a.composerKey).OnPaste(a.pasteIntoPrompt)
		if completion := p.completion; completion != nil {
			p.completion = nil
			field.ReplaceText(completion.start, completion.end, completion.text)
		}
		_, p.caret = field.TextSelection()
		ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
			composerIconButton(c.Key("attach"), colors, lucide.Paperclip(), "Attach files").Disabled(p.running || a.win == nil).OnClick(a.attachAgentFiles)
			composerIconButton(c.Key("skill"), colors, lucide.Slash(), "Choose skill").Disabled(p.running).OnClick(func() { p.skillMenu = !p.skillMenu })
			ui.Spacer(c).Grow(1)
			modelChip = a.modelChip(c, colors)
			meter = a.usageMeter(c, colors, usage)
			if p.running {
				stop := components.Button(c, "", components.ButtonGhost).Label("Cancel agent").Height(28).Padding(0, 10).Radius(14).Border(1, colors.outline)
				stop.Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Size(8, 8).Radius(2).Background(colors.text)
						components.Text(c, "Stop").FontSize(13).FontWeight(500).TextColor(colors.text)
					})
				})
				stop.OnClick(p.stopTurn)
			} else {
				components.IconButton(c, lucide.ArrowUp(), "Send to agent", components.IconButtonPlain).Size(28, 28).Radius(14).Background(colors.primary).TextColor(colors.onPrimary).Disabled(a.win == nil || a.sendBlocked()).OnClick(a.startAgent)
			}
		})
	})
	if modelChip.Valid() {
		a.modelMenu(c, modelChip, card)
	}
	if meter.Valid() {
		a.usageMenu(c, meter, card, usage)
	}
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

func composerIconButton(c *ui.Context, colors agentPalette, icon *ui.SVG, label string) ui.Element {
	return components.IconButton(c, icon, label, components.IconButtonPlain).Size(28, 28).Radius(6).TextColor(colors.muted)
}

// agentProviderRow picks the local agent and rescans for installed ones.
func (a *editorApp) agentProviderRow(c *ui.Context, colors agentPalette) {
	p := a.panel()
	ui.Row(c).FillWidth().Padding(0, 4).AlignItems(ui.Center).Children(func() {
		name := p.provider
		if name == "" {
			name = "Local agent"
		}
		picker := components.Button(c.Key("agent-provider"), "", components.ButtonGhost).Label("Local agent").Height(24).Padding(0, 4).Disabled(p.running || p.discovering || len(p.providers) == 0)
		picker.Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.Bot()).Size(12, 12).TextColor(colors.muted)
				components.Text(c, name).FontSize(12).FontWeight(500).TextColor(colors.muted).SingleLine()
				components.Icon(c, lucide.ChevronDown()).Size(12, 12).TextColor(colors.muted)
			})
		})
		picker.PopoverMenuButton(func(m *ui.Menu) {
			for _, provider := range p.providers {
				if m.Item(provider.Name).Radio(provider.Name == p.provider).Chosen() {
					if p.provider != provider.Name {
						p.endSession()
					}
					p.provider = provider.Name
					a.loadAgentOptions()
				}
			}
		})
		ui.Spacer(c).Grow(1)
		components.IconButton(c, lucide.RotateCw(), "Refresh local agents", components.IconButtonPlain).Size(24, 24).Radius(6).TextColor(colors.muted).Disabled(p.running || p.discovering || a.win == nil).OnClick(a.refreshAgentProviders)
	})
}
