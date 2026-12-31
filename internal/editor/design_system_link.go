package editor

// design_system_link.go: the control that shows which design system a design
// is linked to and links or changes it, and the right panel's Project tab.

import (
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"strconv"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/components/chat"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// linkedSystem is the canonical path and title of the design system the open
// design is attached to, or empty strings when it has none.
func (a *editorApp) linkedSystem() (path, title string) {
	if a.cv == nil {
		return "", ""
	}
	doc := a.cv.Doc
	alias := doc.DesignSystemAlias()
	if alias == "" {
		return "", ""
	}
	title = alias
	if lib := doc.Library(alias); lib != nil && lib.DesignSystem() != nil {
		title = lib.DesignSystem().Title
	}
	return docpath.Canonical(doc.ImportPath(alias)), title
}

// systemLinkStatus is what the link control shows, and the menu it opens
// needs: the linked system's canonical path, the label of the button that
// changes it, the system's name or "Not linked", and whether the design is
// saved so it can be linked. The control is made again only when it changes.
type systemLinkStatus struct {
	linked, action, status string
	saved                  bool
}

func (a *editorApp) designSystemStatus() systemLinkStatus {
	linked, title := a.linkedSystem()
	saved := a.doc != nil && a.doc.Path() != ""
	if linked == "" {
		return systemLinkStatus{"", "Link…", "Not linked", saved}
	}
	return systemLinkStatus{linked, "Change", title, saved}
}

// systemErrorText shows the last failure of linking a design system, in its own
// colour: it appears and goes without the control being made again.
func (a *editorApp) systemErrorText() {
	ui.Show(live(func() bool { return a.systemError != "" }), func() {
		ui.Text(live(func() string { return a.systemError })).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
	})
}

// designSystemChip is the Agent tab's compact control for the linked design
// system, which opens the menu that links or changes it. A design system
// itself has none.
func (a *editorApp) designSystemChip(colors agentPalette) {
	ui.Show(live(func() bool { return a.cv.Doc.DesignSystem() == nil }), func() {
		ui.DynamicOn(live(a.designSystemStatus), func(st systemLinkStatus) {
			name, swatch := "No system", s.Of(s.BorderWidth(1), s.BorderColor(colors.muted))
			if st.linked != "" {
				name, swatch = st.status, s.Background(colors.accent)
			}
			chip := chat.Chip(name, chat.ChipOptions{Caret: true, Leading: func(float32) {
				ui.Column().Style(s.Width(8), s.Height(8), s.NoShrink(true), s.Radius(2), swatch)
			}}).Key("agent-design-system").Label(st.action+" design system").Value(st.status).Style(s.MaxWidth(120), s.NoShrink(true)).Disabled(!st.saved)
			chip.PopoverMenuButton(a.designSystemMenu(st.linked))
			tip := "Design system: " + st.status
			if !st.saved {
				tip = "Save the design before linking a system."
			}
			components.Tooltip(chip, tip)
		})
	})
}

// designSystemLink shows the linked design system with a menu of the
// project's systems to link or change it. A design system itself has none.
func (a *editorApp) designSystemLink() {
	p := palette
	ui.Show(live(func() bool { return a.cv.Doc.DesignSystem() == nil }), func() {
		ui.DynamicOn(live(a.designSystemStatus), func(st systemLinkStatus) {
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				picker := components.Button("", components.ButtonGhost).Label(st.action+" design system").Style(s.Width(s.Fill), s.Height(28), s.Padding(0)).Disabled(!st.saved).PopoverMenuButton(a.designSystemMenu(st.linked))
				picker.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						components.Text("Design system").Style(s.FontSize(13), s.TextColor(p.muted), s.Grow(1), s.SingleLine(true))
						ui.Column().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(p.accent))
						components.Text(st.status).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true))
						components.Icon(lucide.ChevronsUpDown()).Style(s.Width(14), s.Height(14), s.TextColor(p.muted))
					})
				})
				if !st.saved {
					components.Text("Save the design before linking a system.").Style(s.FontSize(12), s.TextColor(p.muted))
				}
				a.systemErrorText()
			})
		})
	})
}

// projectPanel is the right panel's Project tab: the linked design system and
// the project's designs and design systems.
func (a *editorApp) projectPanel() {
	ui.ScrollView().Key("project-panel").Style(s.Grow(1), s.Width(s.Fill), s.Padding(16), s.Gap(12)).Children(func() {
		a.designSystemLink()
		a.missingFontsNotice()
		a.projectDesigns(navDesign)
		a.projectDesigns(navArt)
		a.projectDesigns(navSystem)
	})
}

// projectDesigns is the card listing the project's designs, art files or design
// systems, with the current one highlighted and, for the first two, a button
// for a new one.
func (a *editorApp) projectDesigns(kind navKind) {
	rebuilt(func() {
		p := palette
		title, create := "Project designs", "New design"
		switch kind { //nolint:exhaustive // only files that are not designs differ
		case navArt:
			title, create = "Art", "New art"
		case navSystem:
			title, create = "Design systems", ""
		}
		var designs []projects.Design
		if a.activeProject() != nil {
			for _, d := range a.nav.designs {
				if fileKind(d.System, d.Art) == kind {
					designs = append(designs, d)
				}
			}
		}
		linked, _ := a.linkedSystem()
		a.sectionWith(title, sectionOptions{summary: strconv.Itoa(len(designs)), list: true}, func() {
			switch {
			case a.nav.err != nil:
				components.Text(a.nav.err.Error()).Style(s.FontSize(12), s.TextColor(p.muted))
			case a.activeProject() == nil:
				components.Text("This document is outside a registered project.").Style(s.FontSize(12), s.TextColor(p.muted))
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, design := range designs {
					variant, current := components.ButtonGhost, design.Path == a.nav.documentPath
					fill := s.Attr{}
					if current {
						variant, fill = components.ButtonSecondary, s.Background(p.subtle)
					}
					row := components.Button("", variant).Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8), s.TextAlign(s.Start), fill).Label(design.RelPath()).Key(design.Path)
					row.Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							icon := lucide.File
							switch kind { //nolint:exhaustive // only files that are not designs differ
							case navSystem:
								icon = lucide.Library
							case navArt:
								icon = lucide.PenTool
							}
							components.Icon(icon()).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
							components.Text(design.RelPath()).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
							missingFontsLine(design)
							if design.System && linked != "" && docpath.Canonical(design.Path) == linked {
								components.Text("Linked").Style(s.FontSize(12), s.TextColor(p.accent))
							}
						})
					}).OnClick(func() { a.openNavigationDocument(design.Path) })
				}
			})
			if create != "" {
				add := a.newNavigationDocument
				if kind == navArt {
					add = a.newNavigationArt
				}
				components.Button("", components.ButtonGhost).Label(create).Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8)).Disabled(a.nav.creating || kind == navArt && a.activeProject() == nil).OnClick(add).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						components.Icon(lucide.Plus()).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
						components.Text(create).Style(s.FontSize(13), s.TextColor(p.muted))
					})
				})
			}
		})
	})
}

// designSystemMenu lists the project's design systems to link, and Browse.
func (a *editorApp) designSystemMenu(linked string) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		listed := false
		if a.activeProject() != nil {
			for _, d := range a.nav.designs {
				if !d.System || d.Err != nil || d.Path == a.doc.Path() {
					continue
				}
				listed = true
				path := d.Path
				m.Item(d.Name).Checked(docpath.Canonical(path) == linked).OnClick(act(func() {
					a.useDesignSystem(systemChoice{path: path})
				}))
			}
		}
		if listed {
			m.Separator()
		}
		m.Item("Browse…").OnClick(act(a.chooseDesignSystem))
		if project := a.activeProject(); project != nil {
			m.Item("New design system…").OnClick(act(func() { a.systemDialog = newSystemDocumentDialog(*project) }))
		}
	}
}
