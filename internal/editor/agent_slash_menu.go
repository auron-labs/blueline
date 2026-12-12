package editor

// agent_slash_menu.go is the composer's / menu: the skills, then the design
// passes by group, with a footer saying what the highlighted one does.

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// slashListHeight is how tall the rows grow before they scroll.
const slashListHeight = 468

// slashQuery is what follows a "/" that starts the message, while it is still
// a single word.
func (p *agentPanel) slashQuery() (string, bool) {
	query, slash := strings.CutPrefix(p.prompt, "/")
	if !slash || strings.ContainsAny(query, " \t\r\n") || p.prompt == p.skillDismissed {
		return "", false
	}
	return query, true
}

func (p *agentPanel) skillMenuOpen() bool {
	_, slash := p.slashQuery()
	return !p.running && (p.skillMenu || slash)
}

func (a *editorApp) closeSkillMenu(prompt string) {
	a.panel().skillMenu, a.panel().skillDismissed = false, prompt
}

// slashRows lists the menu's rows, skills first, and settles the highlight: a
// new query highlights its first match.
func (a *editorApp) slashRows() ([]agentSkill, []designCommand) {
	p := a.panel()
	query, _ := p.slashQuery()
	if query != p.skillShownQuery {
		p.skillShownQuery, p.skillIndex, p.skillHover, p.skillReveal = query, 0, "", true
	}
	skills, commands := a.availableSkills(query), a.commandChoices(query)
	p.skillIndex = max(0, min(p.skillIndex, len(skills)+len(commands)-1))
	return skills, commands
}

func (a *editorApp) skillMenuKey(k ui.TextKey) bool {
	p := a.panel()
	if !p.skillMenuOpen() {
		return false
	}
	skills, commands := a.slashRows()
	rows := len(skills) + len(commands)
	switch k.Key { //nolint:exhaustive // every other key types into the query
	// The keys take over from a resting pointer, so the footer and ↵ describe
	// what Enter does.
	case ui.KeyDown:
		p.skillIndex, p.skillHover, p.skillReveal = min(p.skillIndex+1, rows-1), "", true
	case ui.KeyUp:
		p.skillIndex, p.skillHover, p.skillReveal = max(p.skillIndex-1, 0), "", true
	case ui.KeyEnter:
		if k.Mods != 0 {
			return false
		}
		switch i := p.skillIndex; {
		case rows == 0:
		case i < len(skills):
			a.chooseSkill(skills[i])
			k.SetText(p.prompt)
		default:
			a.chooseCommand(commands[i-len(skills)])
		}
	case ui.KeyEscape:
		a.closeSkillMenu(k.Text())
	default:
		return false
	}
	return true
}

func (a *editorApp) skillMenuView(colors agentPalette) {
	p := a.panel()
	menu := ui.Column().Key("skill-menu").Style(s.Width(s.Fill), s.MinHeight(0), s.Radius(10), s.BorderWidth(1), s.BorderColor(colors.outline), s.Background(colors.bg))
	menu.OnShortcut(0, ui.KeyEscape, func() { a.closeSkillMenu(p.prompt) })
	menu.Children(func() {
		key := live(func() pickerKey {
			skills, commands := a.slashRows()
			ids := make([]string, 0, len(skills)+len(commands))
			for _, skill := range skills {
				ids = append(ids, skill.id())
			}
			for _, c := range commands {
				ids = append(ids, c.verb)
			}
			return pickerKey{query: p.skillShownQuery, items: strings.Join(ids, "\n")}
		})
		ui.DynamicOn(key, func(k pickerKey) {
			skills, commands := a.slashRows()
			if len(skills)+len(commands) == 0 {
				a.slashNoMatch(colors, k.query)
				return
			}
			a.slashList(colors, skills, commands)
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.NoShrink(true), s.Background(colors.line))
		a.slashFooter(colors)
	})
}

func (a *editorApp) slashList(colors agentPalette, skills []agentSkill, commands []designCommand) {
	ui.ScrollView().Key("command-list").Style(s.Width(s.Fill), s.MaxHeight(slashListHeight), s.MinHeight(0), s.Padding(4, 4, 8), s.Gap(2)).Children(func() {
		if len(skills) > 0 {
			heading := slashHeading("Skills", colors, func() { a.addSkillButton(colors) })
			a.revealHighlighted(heading, 0)
		}
		for i, skill := range skills {
			a.skillRow(colors, skill, i)
		}
		group := ""
		for i, c := range commands {
			index := len(skills) + i
			if c.group != group {
				group = c.group
				heading := slashHeading(group, colors, func() {
					if c.group == reviewGroup {
						components.Text("Comments only").Style(s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true))
					}
				})
				a.revealHighlighted(heading, index)
			}
			a.commandRow(colors, c, index)
		}
	})
}

// slashHeading names a group of rows; trailing draws what sits at its end.
func slashHeading(title string, colors agentPalette, trailing func()) ui.Element {
	heading := ui.Row().Key("group-"+title).Style(s.Width(s.Fill), s.Height(26), s.NoShrink(true), s.Padding(8, 8, 2), s.Gap(8), s.Align(s.Center))
	heading.Children(func() {
		components.Text(title).Style(s.Grow(1), s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true))
		trailing()
	})
	return heading
}

func (a *editorApp) addSkillButton(colors agentPalette) {
	add := ui.ButtonBase().Key("add-skill").Label("Add skill").Style(s.Direction(s.Horizontal), s.Height(20), s.NoShrink(true), s.Padding(0, 6), s.Gap(4), s.Align(s.Center), s.Radius(4), s.Hover(s.Background(colors.raised)))
	add.Children(func() {
		components.Icon(lucide.Plus()).Style(s.Width(12), s.Height(12), s.TextColor(colors.secondary))
		components.Text("Add").Style(s.FontSize(12), s.TextColor(colors.secondary))
	})
	add.PopoverMenuButton(func(m *ui.Menu) {
		item := func(label string, icon *ui.SVG, folder bool) {
			m.Item(label).Content(func(ui.MenuItemContent) {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					components.Icon(icon).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
					ui.Text(label)
				})
			}).OnClick(act(func() { a.addSkillDialog(folder) }))
		}
		item("SKILL.md file…", lucide.FileText(), false)
		item("Skill folder…", lucide.Folder(), true)
	}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Side: ui.SideTop, Align: s.End}, Panel: s.MinWidth(208), Item: s.MinHeight(28)})
}

// slashRow is one choosable row: the pointer and the keys highlight it, and
// content and overlay draw what it shows.
func (a *editorApp) slashRow(colors agentPalette, key, label string, index int, choose, content, overlay func()) {
	p := a.panel()
	highlighted := live(func() bool { return p.skillIndex == index })
	row := ui.Row().Key(key).Style(s.Width(s.Fill), s.Height(28), s.NoShrink(true), s.Radius(6), s.When(highlighted, s.Background(colors.raised)))
	// Movement rather than entry, so rows scrolled under a resting pointer do
	// not take the highlight from the keys.
	row.OnPointerMove(func(_, _ float32) {
		if p.skillHover != key || p.skillIndex != index {
			p.skillHover, p.skillIndex, p.skillReveal = key, index, false
			changed()
		}
	})
	row.OnHover(func(in bool) {
		if !in && p.skillHover == key {
			p.skillHover = ""
			changed()
		}
	})
	a.revealHighlighted(row, index)
	row.Children(func() {
		pick := ui.ButtonBase().Key("pick").Label(label).Style(s.Direction(s.Horizontal), s.Grow(1), s.MinWidth(0), s.Height(28), s.Padding(0, 8), s.Gap(8), s.Align(s.Center), s.Radius(6))
		pick.Children(content)
		pick.OnClick(choose)
		overlay()
	})
}

// revealHighlighted scrolls el into view when the keys or a new query highlight
// the row at index.
func (a *editorApp) revealHighlighted(el ui.Element, index int) {
	p := a.panel()
	ui.Watch(live(func() bool { return p.skillReveal && p.skillIndex == index }), func(on, _ bool) {
		if on {
			revealRow(el)
		}
	})
}

// revealRow scrolls the menu to a row the keys highlighted, once it is laid out.
func revealRow(row ui.Element) {
	ui.Current().Post(func() { row.ScrollIntoView(ui.ScrollIntoViewOptions{}) })
}

func enterMark(colors agentPalette, show func() bool) {
	ui.Show(live(show), func() {
		components.Icon(lucide.CornerDownLeft()).Style(s.Width(12), s.Height(12), s.TextColor(colors.muted))
	})
}

func (a *editorApp) skillRow(colors agentPalette, skill agentSkill, index int) {
	p := a.panel()
	key := "skill-" + skill.id()
	highlighted := live(func() bool { return p.skillIndex == index })
	// An added skill under the pointer shows where it lives and how to remove it.
	removable := func() bool { return skill.kind == addedSkill && p.skillHover == key }
	a.slashRow(colors, key, "Use skill "+skill.name, index, func() { a.chooseSkill(skill) }, func() {
		components.Icon(lucide.BookOpen()).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted), s.When(highlighted, s.TextColor(colors.secondary)))
		components.Text(skill.name).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(colors.text), s.When(highlighted, s.FontWeight(500)), s.SingleLine(true))
		ui.Show(live(removable), func() {
			components.Text(displayProjectPath(filepath.Dir(filepath.Dir(skill.path)))).Style(s.MaxWidth(140), s.Padding(0, 24, 0, 0), s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true))
		}, func() {
			components.Text(skill.kind.tag()).Style(s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true))
		})
		enterMark(colors, func() bool { return p.skillIndex == index && !removable() })
	}, func() {
		if skill.kind != addedSkill {
			return
		}
		// Always there, so the keyboard reaches it too.
		remove := ui.ButtonBase().Key("remove").Label("Remove skill "+skill.name+" from the menu").Style(s.Position(s.Absolute), s.Top(4), s.Right(4), s.Width(20), s.Height(20), s.Justify(s.Center), s.Align(s.Center), s.Radius(4),
			s.Opacity(0), s.When(live(removable), s.Opacity(1)), s.FocusVisible(s.Opacity(1)))
		remove.Children(func() {
			components.Icon(lucide.X()).Style(s.Width(12), s.Height(12), s.TextColor(colors.secondary))
		})
		remove.OnClick(func() { a.removeSkill(skill) })
	})
}

func (a *editorApp) commandRow(colors agentPalette, c designCommand, index int) {
	p := a.panel()
	highlighted := live(func() bool { return p.skillIndex == index })
	a.slashRow(colors, "command-"+c.verb, c.label+": "+c.hint, index, func() { a.chooseCommand(c) }, func() {
		components.Text(c.label).Style(s.MinWidth(72), s.FontSize(13), s.TextColor(colors.text), s.When(highlighted, s.FontWeight(500)), s.SingleLine(true))
		components.Text(c.hint).Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(colors.muted), s.When(highlighted, s.TextColor(colors.secondary)), s.SingleLine(true))
		enterMark(colors, func() bool { return p.skillIndex == index })
	}, func() {})
}

func (a *editorApp) slashNoMatch(colors agentPalette, query string) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
		components.Text(fmt.Sprintf("Nothing called “%s”", query)).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text))
		components.Text("A skill is a SKILL.md file, or a folder holding one. Added skills are listed here in every project.").Style(s.FontSize(12), s.TextColor(colors.secondary))
		ui.Row().Style(s.Padding(4, 0, 0), s.Gap(8)).Children(func() {
			components.Button("Add SKILL.md file…", components.ButtonOutline).Style(s.Height(28), s.Padding(0, 12), s.FontSize(13)).OnClick(func() { a.addSkillDialog(false) })
			components.Button("Add folder…", components.ButtonOutline).Style(s.Height(28), s.Padding(0, 12), s.FontSize(13)).OnClick(func() { a.addSkillDialog(true) })
		})
	})
}

// slashHint says what choosing the highlighted row does.
type slashHint struct {
	icon *ui.SVG
	text string
}

func (a *editorApp) slashHint() slashHint {
	p := a.panel()
	skills, commands := a.slashRows()
	switch i := p.skillIndex; {
	case len(skills)+len(commands) == 0:
		return slashHint{lucide.SearchX(), "No skills or passes match"}
	case i >= len(skills):
		whole := "this design"
		if a.isSystem() {
			whole = "this system"
		}
		return commandHint(commands[i-len(skills)], len(a.agentSelection()), whole)
	case skills[i].kind == addedSkill && p.skillHover == "skill-"+skills[i].id():
		return slashHint{lucide.Trash(), "Keeps the file, removes the row"}
	}
	return slashHint{lucide.Paperclip(), "Sent with this request only"}
}

// commandHint words what a pass does to the selection, or to the whole file
// when nothing is selected.
func commandHint(c designCommand, selected int, whole string) slashHint {
	target := whole
	switch {
	case selected == 1:
		target = "1 selected layer"
	case selected > 1:
		target = fmt.Sprintf("%d selected layers", selected)
	}
	switch {
	case c.group == reviewGroup:
		return slashHint{lucide.MessageSquare(), "Comments on " + target}
	case c.verb == "variants" || c.verb == "adapt":
		return slashHint{lucide.PencilLine(), "Builds beside " + target}
	case c.verb == "states":
		return slashHint{lucide.PencilLine(), "Adds states for " + target}
	case c.verb == "directions":
		return slashHint{lucide.PencilLine(), "Builds looks to choose from"}
	}
	return slashHint{lucide.PencilLine(), "Changes " + target}
}

func (a *editorApp) slashFooter(colors agentPalette) {
	ui.Row().Style(s.Width(s.Fill), s.Height(32), s.NoShrink(true), s.Padding(0, 12), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.DynamicOn(live(a.slashHint), func(hint slashHint) {
			components.Icon(hint.icon).Style(s.Width(12), s.Height(12), s.TextColor(colors.muted))
			components.Text(hint.text).Style(s.FontSize(12), s.TextColor(colors.secondary), s.SingleLine(true))
		})
		ui.Spacer().Style(s.Grow(1))
		components.Text("↑↓  ↵  esc").Style(s.Font(monoFont), s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true))
	})
}
