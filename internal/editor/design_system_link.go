package editor

// design_system_link.go: the control that shows which design system a design
// is linked to and links or changes it, and the right panel's Project tab.

import (
	"maquette/internal/mqt"
	"maquette/internal/projects"
	"path/filepath"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// linkedSystem is the canonical path and title of the design system the open
// design is attached to, or empty strings when it has none.
func (a *editorApp) linkedSystem() (path, title string) {
	if a.cv == nil {
		return "", ""
	}
	doc := a.cv.Doc
	if doc.Maquette == nil || doc.Maquette.DesignSystemAlias == "" {
		return "", ""
	}
	alias := doc.Maquette.DesignSystemAlias
	title = alias
	if lib := doc.Library(alias); lib != nil && lib.DesignSystem() != nil {
		title = lib.DesignSystem().Title
	}
	return mqt.CanonicalDocumentPath(doc.ImportPath(alias)), title
}

// designSystemLink shows the linked design system with a menu of the
// project's systems to link or change it. A design system itself has none.
func (a *editorApp) designSystemLink(c *ui.Context) {
	if a.cv.Doc.DesignSystem() != nil {
		return
	}
	p := appPalette(c)
	linked, title := a.linkedSystem()
	saved := a.doc != nil && a.doc.Path() != ""
	action, status := "Link…", "Not linked"
	if linked != "" {
		action, status = "Change", title
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(10).Padding(10, 12).AlignItems(ui.Center).Radius(8).Background(p.raised).Children(func() {
			components.Icon(c, lucide.Library()).Size(18, 18)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				components.Text(c, "DESIGN SYSTEM").FontSize(10).LetterSpacing(.8).TextColor(p.muted)
				components.Text(c, status).FontSize(14).Bold().SingleLine()
			})
			components.Button(c, action, components.ButtonSecondary).Label(action+" design system").Height(30).Padding(0, 10).Disabled(!saved).PopoverMenuButton(func(m *ui.Menu) {
				listed := false
				if a.activeProject() != nil {
					for _, d := range a.nav.designs {
						if !d.System || d.Err != nil || d.Path == a.doc.Path() {
							continue
						}
						listed = true
						path := d.Path
						if m.Item(d.Name).Checked(mqt.CanonicalDocumentPath(path) == linked).Chosen() {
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
		title, create = "Design systems", "New design system"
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
						components.Icon(c, lucide.FileImage()).Size(16, 16)
						components.Text(c, filepath.Base(design.Path)).FontSize(13).SingleLine().Grow(1).MinWidth(0)
						if design.System && linked != "" && mqt.CanonicalDocumentPath(design.Path) == linked {
							components.Text(c, "Linked").FontSize(12).TextColor(p.accent)
						}
					})
				}).OnClick(func() { a.openNavigationDocument(design.Path) })
			}
		})
		if systems {
			addButton(c, create).Disabled(a.activeProject() == nil).OnClick(func() {
				if project := a.activeProject(); project != nil {
					a.systemDialog = newSystemDocumentDialog(*project)
				}
			})
			return
		}
		addButton(c, create).Disabled(a.nav.creating).OnClick(a.newNavigationDocument)
	})
}
