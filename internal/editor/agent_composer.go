package editor

// The Agent panel's footer: the message card with its attach, skill and model
// controls, and the row below it that picks the local agent.

import (
	"maquette/internal/toolhost"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// agentComposer is the request being written: what it carries (selection,
// attachments, skill), the prompt, and the controls that shape and send it.
func (a *editorApp) agentComposer(c *ui.Context, colors chromePalette, fileOver bool) {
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
	card := ui.Column(c).Padding(8).Radius(16).Gap(4).Background(colors.raised)
	if fileOver {
		card.Border(2, colors.accent)
	} else {
		card.Border(1, colors.border)
	}
	var modelChip ui.Element
	card.Children(func() {
		placeholder := "Ask the agent to design something, or type / for skills"
		if p.running {
			placeholder = "Working…"
		}
		field := ui.TextAreaBase(c.Key("agent-prompt"), &p.prompt).Height(56).FillWidth().Padding(4).Placeholder(placeholder).Label("Message to agent").Disabled(p.running).OnTextKey(a.composerKey).OnPaste(p.pasteIntoPrompt)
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
			if p.running {
				components.Button(c, "Stop", components.ButtonSecondary).Label("Cancel agent").Height(28).OnClick(func() {
					if p.cancel != nil {
						p.cancel()
						p.pending = nil
						p.notice = "Stopping…"
					}
				})
			} else {
				components.IconButton(c, lucide.ArrowUp(), "Send to agent", components.IconButtonPlain).Size(28, 28).Radius(14).Background(colors.accent).TextColor(c.Theme().AccentText).Disabled(a.win == nil || a.sendBlocked()).OnClick(a.startAgent)
			}
		})
	})
	if modelChip.Valid() {
		a.modelMenu(c, colors, modelChip, card)
	}
}

func composerIconButton(c *ui.Context, colors chromePalette, icon *ui.SVG, label string) ui.Element {
	return components.IconButton(c, icon, label, components.IconButtonPlain).Size(28, 28).Radius(6).TextColor(colors.muted)
}

// agentProviderRow picks the local agent and rescans for installed ones.
func (a *editorApp) agentProviderRow(c *ui.Context, colors chromePalette) {
	p := a.panel()
	ui.Row(c).FillWidth().Padding(0, 4).AlignItems(ui.Center).Children(func() {
		name := p.provider
		if name == "" {
			name = "Local agent"
		}
		picker := components.Button(c.Key("agent-provider"), "", components.ButtonGhost).Label("Local agent").Height(24).Padding(0, 4).Disabled(p.running || p.discovering || len(p.providers) == 0)
		picker.Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.Bot()).Size(14, 14).TextColor(colors.muted)
				components.Text(c, name).FontSize(12).TextColor(colors.muted).SingleLine()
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
