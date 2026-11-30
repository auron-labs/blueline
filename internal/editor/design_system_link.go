package editor

// design_system_link.go: the control that shows which design system a design
// is linked to and links or changes it, and the right panel's Project tab.

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"path/filepath"
	"strconv"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// linkedSystem is the canonical path and title of the design system the open
// design is attached to, or empty strings when it has none.
func (a *editorApp) linkedSystem() (path, title string) {
	if a.cv == nil {
		return "", ""
	}
	doc := a.cv.Doc
	if doc.Blueline == nil || doc.Blueline.DesignSystemAlias == "" {
		return "", ""
	}
	alias := doc.Blueline.DesignSystemAlias
	title = alias
	if lib := doc.Library(alias); lib != nil && lib.DesignSystem() != nil {
		title = lib.DesignSystem().Title
	}
	return ble.CanonicalDocumentPath(doc.ImportPath(alias)), title
}

// designSystemStatus is the linked system's canonical path, the label of the
// button that changes it, the system's name or "Not linked", and whether the
// design is saved so it can be linked.
func (a *editorApp) designSystemStatus() (linked, action, status string, saved bool) {
	linked, title := a.linkedSystem()
	saved = a.doc != nil && a.doc.Path() != ""
	if linked == "" {
		return "", "Link…", "Not linked", saved
	}
	return linked, "Change", title, saved
}

// agentDesignSystem is the Agent tab's row for the linked design system.
func (a *editorApp) agentDesignSystem(c *ui.Context, colors agentPalette) {
	if a.cv.Doc.DesignSystem() != nil {
		return
	}
	linked, action, status, saved := a.designSystemStatus()
	ui.Column(c).FillWidth().Gap(4).Padding(12, 16).Border(1, colors.line).BorderWidth(0, 0, 1, 0).Children(func() {
		picker := components.Button(c, "", components.ButtonGhost).Label(action + " design system").FillWidth().Height(28).Padding(0).Disabled(!saved).PopoverMenuButton(a.designSystemMenu(linked))
		picker.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Text(c, "Design system").FontSize(13).TextColor(colors.muted).Grow(1).SingleLine()
				ui.Column(c).Size(8, 8).Radius(2).Background(colors.accent)
				components.Text(c, status).FontSize(13).FontWeight(500).TextColor(colors.text).SingleLine()
				components.Icon(c, lucide.ChevronsUpDown()).Size(14, 14).TextColor(colors.muted)
			})
		})
		if !saved {
			components.Text(c, "Save the design before linking a system.").Wrap().FontSize(12).TextColor(colors.muted)
		}
		if a.systemError != "" {
			components.Text(c, a.systemError).Wrap().FontSize(12).TextColor(c.Theme().Danger)
		}
	})
}

// designSystemLink shows the linked design system with a menu of the
// project's systems to link or change it. A design system itself has none.
func (a *editorApp) designSystemLink(c *ui.Context) {
	if a.cv.Doc.DesignSystem() != nil {
		return
	}
	p := appPalette(c)
	linked, action, status, saved := a.designSystemStatus()
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		picker := components.Button(c, "", components.ButtonGhost).Label(action + " design system").FillWidth().Height(28).Padding(0).Disabled(!saved).PopoverMenuButton(a.designSystemMenu(linked))
		picker.Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				components.Text(c, "Design system").FontSize(13).TextColor(p.muted).Grow(1).SingleLine()
				ui.Column(c).Size(8, 8).Radius(2).Background(p.accent)
				components.Text(c, status).FontSize(13).FontWeight(500).SingleLine()
				components.Icon(c, lucide.ChevronsUpDown()).Size(14, 14).TextColor(p.muted)
			})
		})
		if !saved {
			components.Text(c, "Save the design before linking a system.").Wrap().FontSize(12).TextColor(p.muted)
		}
		if a.systemError != "" {
			components.Text(c, a.systemError).Wrap().FontSize(12).TextColor(c.Theme().Danger)
		}
	})
}

// projectPanel is the right panel's Project tab: the linked design system and
// the project's designs and design systems.
func (a *editorApp) projectPanel(c *ui.Context) {
	ui.Scroll(c.Key("project-panel")).Grow(1).FillWidth().Padding(16).Gap(12).Children(func() {
		a.designSystemLink(c)
		a.missingFontsNotice(c)
		a.projectDesigns(c, false)
		a.projectDesigns(c, true)
	})
	ui.Row(c).FillWidth().Padding(16).Border(1, appPalette(c).border).BorderWidth(1, 0, 0, 0).Children(func() {
		label := "Open project folder"
		if a.activeProject() == nil {
			label = "Open document folder"
		}
		components.Button(c, label, components.ButtonSecondary).FillWidth().Height(28).Disabled(a.projectFolder() == "").OnClick(a.openProjectFolder)
	})
}

// projectDesigns is the card listing the project's designs, or its design
// systems, with the current one highlighted and a button for a new one.
func (a *editorApp) projectDesigns(c *ui.Context, systems bool) {
	p := appPalette(c)
	title, create := "Project designs", "New design"
	if systems {
		title = "Design systems"
	}
	var designs []projects.Design
	if a.activeProject() != nil {
		for _, d := range a.nav.designs {
			if d.System == systems {
				designs = append(designs, d)
			}
		}
	}
	linked, _ := a.linkedSystem()
	sectionCard(c, title, strconv.Itoa(len(designs)), true, func() {
		switch {
		case a.nav.err != nil:
			components.Text(c, a.nav.err.Error()).FontSize(12).TextColor(p.muted).Wrap()
		case a.activeProject() == nil:
			components.Text(c, "This document is outside a registered project.").FontSize(12).TextColor(p.muted).Wrap()
		}
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			for _, design := range designs {
				variant := components.ButtonGhost
				if design.Path == a.nav.documentPath {
					variant = components.ButtonSecondary
				}
				row := components.Button(c.Key(design.Path), "", variant).FillWidth().Height(30).Padding(0, 8).TextAlign(ui.Start).Label(filepath.Base(design.Path))
				if design.Path == a.nav.documentPath {
					row.Background(p.subtle)
				}
				row.Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						icon := lucide.File
						if design.System {
							icon = lucide.Library
						}
						components.Icon(c, icon()).Size(16, 16).TextColor(p.muted)
						components.Text(c, filepath.Base(design.Path)).FontSize(13).SingleLine().Grow(1).MinWidth(0)
						missingFontsLine(c, design)
						if design.System && linked != "" && ble.CanonicalDocumentPath(design.Path) == linked {
							components.Text(c, "Linked").FontSize(12).TextColor(p.accent)
						}
					})
				}).OnClick(func() { a.openNavigationDocument(design.Path) })
			}
		})
		if !systems {
			components.Button(c, "", components.ButtonGhost).Label(create).FillWidth().Height(30).Padding(0, 8).Disabled(a.nav.creating).OnClick(a.newNavigationDocument).Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					components.Icon(c, lucide.Plus()).Size(16, 16).TextColor(p.muted)
					components.Text(c, create).FontSize(13).TextColor(p.muted)
				})
			})
		}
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
				if m.Item(d.Name).Checked(ble.CanonicalDocumentPath(path) == linked).Chosen() {
					a.attachDesignSystem(path)
				}
			}
		}
		if listed {
			m.Separator()
		}
		if m.Item("Browse…").Chosen() {
			a.chooseDesignSystem()
		}
		if project := a.activeProject(); project != nil && m.Item("New design system…").Chosen() {
			a.systemDialog = newSystemDocumentDialog(*project)
		}
	}
}
