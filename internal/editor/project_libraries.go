package editor

// project_libraries.go: the libraries a project holds as vendored copies.
// The dashboard lists them, adds global libraries and removes copies; the
// editor's Assets panel offers them to the open design.

import (
	"blueline/internal/ble"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// projectLibraries caches the scan of a project's .blueline/libraries folder.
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
	l.items, l.err = items, ""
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
	_, err := projects.AddLibrary(p, store, id)
	l.refresh(p, true)
	if err != nil {
		l.err = err.Error()
	}
}

func (l *projectLibraries) remove(p projects.Project, lib projects.VendoredLibrary) {
	err := projects.RemoveLibrary(p, lib.Slug)
	l.refresh(p, true)
	if err != nil {
		l.err = err.Error()
	}
}

// projectLibrariesView is the project's Libraries section.
func (d *dashboard) projectLibrariesView(c *ui.Context, p projects.Project) {
	colors := appPalette(c)
	d.libs.refresh(false)
	d.projectLibs.refresh(p, false)
	d.projectLibs.refreshStatus(d.libs.store, false)
	d.projectLibs.bind.refreshSystems(p)
	var available []libraries.Library
	for _, lib := range d.libs.items {
		if lib.Err == nil && !d.projectLibs.has(lib.ID) {
			available = append(available, lib)
		}
	}
	if len(d.projectLibs.items) == 0 && len(available) == 0 && d.projectLibs.err == "" {
		return // nothing to list or add; the Libraries page creates one
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			sectionTitle(c, "Libraries")
			if n := d.projectLibs.updateCount(); n > 0 {
				components.Badge(c, updateCountLabel(n), components.BadgeOptions{Tone: components.BadgeAccent})
			}
			ui.Box(c).Grow(1)
			components.IconButton(c, lucide.Plus(), "Add library", components.IconButtonCompact).Disabled(len(available) == 0).PopoverMenuButton(func(m *ui.Menu) {
				for _, lib := range available {
					if m.Item("Add " + lib.Name).Chosen() {
						d.projectLibs.add(p, d.libs.store, lib.ID)
					}
				}
			})
		})
		if d.projectLibs.updates.message != "" {
			components.Text(c, d.projectLibs.updates.message).Wrap().FontSize(12).TextColor(c.Theme().Success)
		}
		if len(d.projectLibs.items) == 0 {
			components.Text(c, "No component libraries in this project yet.").Wrap().FontSize(12).TextColor(colors.muted)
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
		if d.projectLibs.err != "" {
			components.Text(c, d.projectLibs.err).Wrap().FontSize(12).TextColor(c.Theme().Danger)
		}
	})
}

// themedBy names the design system a library's tokens are bound to, or "".
func (l *projectLibraries) themedBy(lib projects.VendoredLibrary) string {
	doc := l.bind.doc(lib)
	if doc == nil {
		return ""
	}
	meta := doc.ComponentLibrary()
	if meta.BindingImport == nil || doc.Imports[meta.BindingImport.Alias] == "" {
		return ""
	}
	path := ble.CanonicalDocumentPath(doc.ImportPath(meta.BindingImport.Alias))
	if title := l.bind.systemTitle(path); title != "" {
		return title
	}
	return strings.TrimSuffix(filepath.Base(path), ".lib.ble")
}

func (d *dashboard) projectLibraryRow(c *ui.Context, p projects.Project, lib projects.VendoredLibrary) {
	colors := appPalette(c)
	bind := &d.projectLibs.bind
	ui.Row(c).FillWidth().Padding(8).Gap(8).AlignItems(ui.Center).Children(func() {
		components.Icon(c, lucide.Library()).Size(16, 16).TextColor(colors.muted)
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			components.Text(c, lib.Name).FontSize(14).SingleLine()
			if lib.Err != nil {
				components.Text(c, "Unavailable: "+lib.Err.Error()).Wrap().FontSize(12).TextColor(c.Theme().Warning)
			}
		})
		if lib.Err == nil {
			caption := fmt.Sprintf("Revision %d", lib.Revision)
			if system := d.projectLibs.themedBy(lib); system != "" {
				caption = "Themed by " + system
			}
			components.Text(c, caption).FontSize(12).TextColor(colors.muted).SingleLine()
			d.libraryStatusBadges(c, lib)
			d.libraryUpdateButton(c, p, lib)
		}
		components.IconButton(c, lucide.Ellipsis(), "Actions for "+lib.Name, components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
			label := "Bind tokens"
			if bind.open[lib.Slug] {
				label = "Hide tokens"
			}
			if m.Item(label).Disabled(lib.Err != nil).Chosen() {
				if bind.open == nil {
					bind.open = map[string]bool{}
				}
				bind.open[lib.Slug] = !bind.open[lib.Slug]
			}
			if m.Item("Remove from project").Chosen() {
				d.projectLibs.remove(p, lib)
			}
		})
	})
}
