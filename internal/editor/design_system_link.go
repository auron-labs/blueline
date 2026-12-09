package editor

// design_system_link.go: the control that shows which design system a design
// is linked to and links or changes it, and the right panel's Project tab.

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"path/filepath"
	"strconv"

	"github.com/auron-labs/mygo/onevra/components"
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

// systemLinkStatus is what the link control shows, and the menu it opens
// needs: the control is made again only when it changes.
type systemLinkStatus struct {
	linked, action, status string
	saved                  bool
}

func (a *editorApp) systemLinkStatus() systemLinkStatus {
	linked, action, status, saved := a.designSystemStatus()
	return systemLinkStatus{linked, action, status, saved}
}

// systemErrorText shows the last failure of linking a design system, in its own
// colour: it appears and goes without the control being made again.
func (a *editorApp) systemErrorText() {
	ui.Show(live(func() bool { return a.systemError != "" }), func() {
		ui.Text(live(func() string { return a.systemError })).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
	})
}

// agentDesignSystem is the Agent tab's row for the linked design system.
func (a *editorApp) agentDesignSystem(colors agentPalette) {
	ui.Show(live(func() bool { return a.cv.Doc.DesignSystem() == nil }), func() {
		ui.DynamicOn(live(a.systemLinkStatus), func(st systemLinkStatus) {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(12, 16), s.BorderWidth(1), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colors.line)).Children(func() {
				picker := components.Button("", components.ButtonGhost).Label(st.action+" design system").Style(s.Width(s.Fill), s.Height(28), s.Padding(0)).Disabled(!st.saved).PopoverMenuButton(a.designSystemMenu(st.linked))
				picker.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						components.Text("Design system").Style(s.FontSize(13), s.TextColor(colors.muted), s.Grow(1), s.SingleLine(true))
						ui.Column().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(colors.accent))
						components.Text(st.status).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(colors.text), s.SingleLine(true))
						components.Icon(lucide.ChevronsUpDown()).Style(s.Width(14), s.Height(14), s.TextColor(colors.muted))
					})
				})
				if !st.saved {
					components.Text("Save the design before linking a system.").Style(s.FontSize(12), s.TextColor(colors.muted))
				}
				a.systemErrorText()
			})
		})
	})
}

// designSystemLink shows the linked design system with a menu of the
// project's systems to link or change it. A design system itself has none.
func (a *editorApp) designSystemLink() {
	p := appPalette()
	ui.Show(live(func() bool { return a.cv.Doc.DesignSystem() == nil }), func() {
		ui.DynamicOn(live(a.systemLinkStatus), func(st systemLinkStatus) {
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
		a.projectDesigns(false)
		a.projectDesigns(true)
	})
	ui.Row().Style(s.Width(s.Fill), s.Padding(16), s.BorderWidth(1), s.BorderWidth(1, 0, 0, 0), s.BorderColor(appPalette().border)).Children(func() {
		ui.DynamicOn(live(func() string {
			if a.activeProject() == nil {
				return "Open document folder"
			}
			return "Open project folder"
		}), func(label string) {
			components.Button(label, components.ButtonSecondary).Style(s.Width(s.Fill), s.Height(28)).Disabled(live(func() bool { return a.projectFolder() == "" })).OnClick(a.openProjectFolder)
		})
	})
}

// projectDesigns is the card listing the project's designs, or its design
// systems, with the current one highlighted and a button for a new one.
func (a *editorApp) projectDesigns(systems bool) {
	rebuilt(func() { a.projectDesignsCard(systems) })
}

func (a *editorApp) projectDesignsCard(systems bool) {
	p := appPalette()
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
	sectionCard(title, strconv.Itoa(len(designs)), true, func() {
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
				row := components.Button("", variant).Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8), s.TextAlign(s.Start), fill).Label(filepath.Base(design.Path)).Key(design.Path)
				row.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						icon := lucide.File
						if design.System {
							icon = lucide.Library
						}
						components.Icon(icon()).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
						components.Text(filepath.Base(design.Path)).Style(s.FontSize(13), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
						missingFontsLine(design)
						if design.System && linked != "" && ble.CanonicalDocumentPath(design.Path) == linked {
							components.Text("Linked").Style(s.FontSize(12), s.TextColor(p.accent))
						}
					})
				}).OnClick(func() { a.openNavigationDocument(design.Path) })
			}
		})
		if !systems {
			components.Button("", components.ButtonGhost).Label(create).Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8)).Disabled(a.nav.creating).OnClick(a.newNavigationDocument).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					components.Icon(lucide.Plus()).Style(s.Width(16), s.Height(16), s.TextColor(p.muted))
					components.Text(create).Style(s.FontSize(13), s.TextColor(p.muted))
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
				m.Item(d.Name).Checked(ble.CanonicalDocumentPath(path) == linked).OnClick(act(func() {
					a.attachDesignSystem(path)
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
