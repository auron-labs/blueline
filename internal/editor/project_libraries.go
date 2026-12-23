package editor

// project_libraries.go: the libraries a project holds as vendored copies.
// The dashboard lists them, adds global libraries and removes copies; the
// editor's Assets panel offers them to the open design.

import (
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/projects"
	"blueline/internal/textfmt"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// projectLibraries caches the scan of a project's .blueline/libraries folder.
type projectLibraries struct {
	project string
	items   []libraries.Vendored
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
	items, err := libraries.DiscoverVendored(p)
	if err != nil {
		l.items = nil
		l.err = err.Error()
		return
	}
	l.items, l.err = items, ""
}

func (l *projectLibraries) has(id string) bool {
	return slices.ContainsFunc(l.items, func(lib libraries.Vendored) bool { return lib.ID == id })
}

func (l *projectLibraries) add(p projects.Project, store libraries.Store, id string) {
	_, err := libraries.AddToProject(p, store, id)
	l.refresh(p, true)
	if err != nil {
		l.err = err.Error()
	}
}

func (l *projectLibraries) remove(p projects.Project, lib libraries.Vendored) {
	err := libraries.RemoveFromProject(p, lib.Slug)
	l.refresh(p, true)
	if err != nil {
		l.err = err.Error()
	}
}

// availableLibraries are the global libraries the project does not hold yet.
func (d *dashboard) availableLibraries() []libraries.Library {
	var available []libraries.Library
	for _, lib := range d.libs.items {
		if lib.Err == nil && !d.projectLibs.has(lib.ID) {
			available = append(available, lib)
		}
	}
	return available
}

// projectLibrariesLayout identifies what the project's Libraries section shows
// apart from the binding editors, which keep to their own: the section is made
// again when it changes. It also rescans, at most once per libraryRescan.
func (d *dashboard) projectLibrariesLayout(p projects.Project) string {
	d.libs.refresh(false)
	l := &d.projectLibs
	l.refresh(p, false)
	l.refreshStatus(d.libs.store, false)
	l.bind.refreshSystems(p)
	u := &l.updates
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%s|%s|%p|%t|%s\n", l.updateCount(), l.err, u.message, u.plan, u.confirm, u.err)
	for _, lib := range d.availableLibraries() {
		b.WriteString(lib.ID + ",")
	}
	b.WriteByte('\n')
	for _, lib := range l.items {
		fmt.Fprintf(&b, "%s|%s|%v|%d|%s|%+v|%t\n", lib.Slug, lib.Name, lib.Err, lib.Revision, l.themedBy(lib), u.statuses[lib.Slug], l.bind.open[lib.Slug])
	}
	return b.String()
}

// projectLibrariesView is the project's Libraries section.
func (d *dashboard) projectLibrariesView(p projects.Project) {
	ui.DynamicOn(live(func() string { return d.projectLibrariesLayout(p) }), func(string) {
		available := d.availableLibraries()
		if len(d.projectLibs.items) == 0 && len(available) == 0 && d.projectLibs.err == "" {
			return // nothing to list or add; the Libraries page creates one
		}
		colors := palette
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
				sectionTitle("Libraries")
				if n := d.projectLibs.updateCount(); n > 0 {
					components.Badge(textfmt.Count(n, "library update", "library updates"), components.BadgeOptions{Tone: components.BadgeAccent})
				}
				ui.Box().Style(s.Grow(1))
				components.IconButton(lucide.Plus(), "Add library", components.IconButtonCompact).Disabled(len(available) == 0).PopoverMenuButton(func(m *ui.Menu) {
					for _, lib := range available {
						m.Item("Add " + lib.Name).OnClick(act(func() {
							d.projectLibs.add(p, d.libs.store, lib.ID)
						}))
					}
				})
			})
			if d.projectLibs.updates.message != "" {
				components.Text(d.projectLibs.updates.message).Style(s.FontSize(12), s.TextColor(s.Palette.Success))
			}
			if len(d.projectLibs.items) == 0 {
				components.Text("No component libraries in this project yet.").Style(s.FontSize(12), s.TextColor(colors.muted))
			}
			for _, lib := range d.projectLibs.items {
				ui.Column().Key("project-library-"+lib.Slug).Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					d.projectLibraryRow(p, lib)
					d.libraryUpdateView(p, lib)
					if d.projectLibs.bind.open[lib.Slug] && lib.Err == nil {
						d.bindingEditorView(p, lib)
					}
				})
			}
			if d.projectLibs.err != "" {
				components.Text(d.projectLibs.err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			}
		})
	})
}

// themedBy names the design system a library's tokens are bound to, or "".
func (l *projectLibraries) themedBy(lib libraries.Vendored) string {
	doc := l.bind.doc(lib)
	if doc == nil {
		return ""
	}
	meta := doc.ComponentLibrary()
	if meta.BindingImport == nil || doc.Imports[meta.BindingImport.Alias] == "" {
		return ""
	}
	path := docpath.Canonical(doc.ImportPath(meta.BindingImport.Alias))
	if title := l.bind.systemTitle(path); title != "" {
		return title
	}
	return docpath.Title(filepath.Base(path))
}

func (d *dashboard) projectLibraryRow(p projects.Project, lib libraries.Vendored) {
	colors := palette
	bind := &d.projectLibs.bind
	ui.Row().Style(s.Width(s.Fill), s.Padding(8), s.Gap(8), s.Align(s.Center)).Children(func() {
		components.Icon(lucide.Library()).Style(s.Width(16), s.Height(16), s.TextColor(colors.muted))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
			components.Text(lib.Name).Style(s.FontSize(14), s.SingleLine(true))
			if lib.Err != nil {
				components.Text("Unavailable: "+lib.Err.Error()).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
			}
		})
		if lib.Err == nil {
			caption := fmt.Sprintf("Revision %d", lib.Revision)
			if system := d.projectLibs.themedBy(lib); system != "" {
				caption = "Themed by " + system
			}
			components.Text(caption).Style(s.FontSize(12), s.TextColor(colors.muted), s.SingleLine(true))
			d.libraryStatusBadges(lib)
			d.libraryUpdateButton(p, lib)
		}
		components.IconButton(lucide.Ellipsis(), "Actions for "+lib.Name, components.IconButtonCompact).PopoverMenuButton(func(m *ui.Menu) {
			label := "Bind tokens"
			if bind.open[lib.Slug] {
				label = "Hide tokens"
			}
			m.Item(label).Disabled(lib.Err != nil).OnClick(act(func() {
				if bind.open == nil {
					bind.open = map[string]bool{}
				}
				bind.open[lib.Slug] = !bind.open[lib.Slug]
			}))
			m.Item("Remove from project").OnClick(act(func() {
				d.projectLibs.remove(p, lib)
			}))
		})
	})
}
