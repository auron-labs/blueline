package editor

// project_libraries.go: the libraries a project holds as vendored copies.
// The dashboard lists them, adds global libraries and removes copies; the
// editor's Assets panel offers them to the open design.

import (
	"fmt"
	"maquette/internal/libraries"
	"maquette/internal/projects"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// projectLibraries caches the scan of a project's .maquette/libraries folder.
type projectLibraries struct {
	project string
	items   []projects.VendoredLibrary
	scanned time.Time
	err     string
	bind    bindingEditor
	updates libraryUpdates
}

// refresh rescans when forced, stale or pointed at another project.
func (l *projectLibraries) refresh(p projects.Project, force bool) {
	if !force && l.project == p.Path && time.Since(l.scanned) < libraryRescan {
		return
	}
	if l.project != p.Path || force {
		l.bind = bindingEditor{}
	}
	if l.project != p.Path {
		l.updates = libraryUpdates{}
	}
	l.project, l.scanned = p.Path, time.Now()
	items, err := projects.DiscoverLibraries(p)
	if err != nil {
		l.items = nil
		l.err = err.Error()
		return
	}
	l.items = items
}

func (l *projectLibraries) has(id string) bool {
	for _, lib := range l.items {
		if lib.ID == id {
			return true
		}
	}
	return false
}

func (l *projectLibraries) add(p projects.Project, store libraries.Store, id string) {
	l.err = ""
	if _, err := projects.AddLibrary(p, store, id); err != nil {
		l.err = err.Error()
	}
	l.refresh(p, true)
}

func (l *projectLibraries) remove(p projects.Project, lib projects.VendoredLibrary) {
	l.err = ""
	if err := projects.RemoveLibrary(p, lib.Slug); err != nil {
		l.err = err.Error()
	}
	l.refresh(p, true)
}

// projectLibrariesView is the project's Libraries section.
func (d *dashboard) projectLibrariesView(c *ui.Context, p projects.Project) {
	colors := appPalette(c)
	d.libs.refresh(false)
	d.projectLibs.refresh(p, false)
	d.projectLibs.refreshStatus(d.libs.store, false)
	var available []libraries.Library
	for _, lib := range d.libs.items {
		if lib.Err == nil && !d.projectLibs.has(lib.ID) {
			available = append(available, lib)
		}
	}
	if len(d.projectLibs.items) == 0 && len(available) == 0 && d.projectLibs.err == "" {
		return // nothing to list or add; the sidebar's Libraries section creates one
	}
	ui.Column(c).FillWidth().Gap(12).Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			components.Text(c, "Libraries").Bold().FontSize(18)
			components.Text(c, strconv.Itoa(len(d.projectLibs.items))).FontSize(12).TextColor(colors.muted)
			if n := d.projectLibs.updateCount(); n > 0 {
				components.Badge(c, updateCountLabel(n), components.BadgeOptions{Tone: components.BadgeAccent})
			}
		})
		if d.projectLibs.updates.message != "" {
			components.Text(c, d.projectLibs.updates.message).Wrap().FontSize(12).TextColor(c.Theme().Success)
		}
		if len(d.projectLibs.items) == 0 {
			components.Text(c, "No component libraries in this project. Add one below; the project keeps its own copy.").Wrap().FontSize(12).TextColor(colors.muted)
		}
		for _, lib := range d.projectLibs.items {
			ui.Column(c.Key("project-library-" + lib.Slug)).FillWidth().Gap(6).Children(func() {
				d.projectLibraryRow(c, p, lib)
				d.libraryUpdateView(c, p, lib)
				if d.projectLibs.bind.open[lib.Slug] && lib.Err == nil {
					d.bindingEditorView(c, p, lib)
				}
			})
		}
		for _, lib := range available {
			components.Button(c.Key("add-library-"+lib.ID), "Add "+lib.Name, components.ButtonSecondary).Tooltip("Copy " + lib.Name + " into this project").OnClick(func() { d.projectLibs.add(p, d.libs.store, lib.ID) })
		}
		if d.projectLibs.err != "" {
			components.Text(c, d.projectLibs.err).Wrap().FontSize(12).TextColor(c.Theme().Danger)
		}
	})
}

func (d *dashboard) projectLibraryRow(c *ui.Context, p projects.Project, lib projects.VendoredLibrary) {
	colors := appPalette(c)
	ui.Row(c).FillWidth().Gap(8).Padding(10).Radius(8).Background(colors.bg).Border(1, colors.border).AlignItems(ui.Center).Children(func() {
		components.Icon(c, lucide.Library()).Size(16, 16).TextColor(colors.muted)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			components.Text(c, lib.Name).Bold().SingleLine()
			if lib.Err != nil {
				components.Text(c, "Unavailable: "+lib.Err.Error()).Wrap().FontSize(11).TextColor(c.Theme().Warning)
			} else {
				components.Text(c, fmt.Sprintf("Copy of revision %d · .maquette/libraries/%s", lib.Revision, lib.Slug)).FontSize(11).TextColor(colors.muted).SingleLine()
			}
		})
		if lib.Err == nil {
			d.libraryStatusBadges(c, lib)
			d.libraryUpdateButton(c, p, lib)
			bind := &d.projectLibs.bind
			label := "Bind tokens"
			if bind.open[lib.Slug] {
				label = "Hide tokens"
			}
			components.Button(c, label, components.ButtonSecondary).Label(label + " for " + lib.Name).Tooltip("Bind this library's token contract to a design system").OnClick(func() {
				if bind.open == nil {
					bind.open = map[string]bool{}
				}
				bind.open[lib.Slug] = !bind.open[lib.Slug]
			})
		}
		components.IconButton(c, lucide.X(), "Remove "+lib.Name+" from project", components.IconButtonCompact).OnClick(func() { d.projectLibs.remove(p, lib) })
	})
}
