package editor

// library_dashboard.go: Home's Libraries section, which lists the global
// component libraries and creates, opens, deletes, exports and imports them.

import (
	"blueline/internal/libraries"
	"blueline/internal/libraries/seed"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// librarySection is Home's state for the Libraries section.
type librarySection struct {
	store        libraries.Store
	storeReady   bool
	items        []libraries.Library
	scanned      time.Time
	err          string
	newOpen      bool
	newName      string
	deleteOpen   bool
	deleteTarget libraries.Library
	// open shows a library document; tests replace it.
	open func(path string) error
}

const libraryRescan = 2 * time.Second

// refresh rescans the store when forced or stale, so revisions saved from an
// editor window show up.
func (l *librarySection) refresh(force bool) {
	if !l.storeReady {
		store, err := libraries.DefaultStore()
		if err != nil {
			l.err = err.Error()
			return
		}
		l.store, l.storeReady = store, true
	}
	if !force && time.Since(l.scanned) < libraryRescan {
		return
	}
	l.scanned = time.Now()
	items, err := l.store.List()
	if err != nil {
		l.err = err.Error()
		return
	}
	l.items = items
}

func (l *librarySection) create() (libraries.Library, error) {
	lib, err := l.store.Create(l.newName)
	if err != nil {
		return lib, err
	}
	l.newOpen, l.newName, l.err = false, "", ""
	l.refresh(true)
	return lib, nil
}

func (d *dashboard) openLibrary(lib libraries.Library) {
	open := d.libs.open
	if open == nil {
		open = func(path string) error {
			if _, err := docs.Open(path); err != nil {
				return fmt.Errorf("open %s: %w", filepath.Base(path), err)
			}
			appWindow.leaveHome()
			return nil
		}
	}
	if err := open(lib.Path); err != nil {
		d.libs.err = err.Error()
	}
}

// librariesSection lists every global library on Home, with import and new
// in its header, opening one when chosen and its actions in its right-click
// menu. Bundled starters not added yet are offered below.
func (d *dashboard) librariesSection(c *ui.Context) {
	p := appPalette(c)
	d.libs.refresh(false)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			overline(c, "Libraries")
			ui.Box(c).Grow(1)
			iconButton(c, lucide.FolderOpen(), "Import library").OnClick(d.importLibrary)
			iconButton(c, lucide.Plus(), "New library").OnClick(func() { d.libs.newOpen, d.libs.newName, d.libs.err = true, "", "" })
		})
		if len(d.libs.items) == 0 {
			components.Text(c, "No component libraries yet. Build one once, use it in any project.").Wrap().FontSize(12).FontWeight(500).TextColor(p.tertiary)
		}
		for _, lib := range d.libs.items {
			row := components.Button(c.Key("library-"+lib.ID), "", components.ButtonGhost).Label("Open library "+lib.Name).
				FillWidth().Padding(8, 16).Radius(10).Background(p.panel).Border(1, p.border).Justify(ui.Start).Disabled(lib.Err != nil)
			row.ContextMenu(func(m *ui.Menu) { d.libraryMenu(m, lib) })
			row.Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					components.Icon(c, lucide.Library()).Size(16, 16).TextColor(p.text)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						components.Text(c, lib.Name).FontSize(12).FontWeight(500).SingleLine()
						if lib.Err != nil {
							components.Text(c, "Unavailable: "+lib.Err.Error()).Wrap().FontSize(12).FontWeight(500).TextColor(c.Theme().Warning)
						} else {
							components.Text(c, fmt.Sprintf("Revision %d · %d tokens", lib.Revision, lib.Contract)).FontSize(12).FontWeight(500).TextColor(p.muted).SingleLine()
						}
					})
				})
			}).OnClick(func() { d.openLibrary(lib) })
		}
		if d.libs.storeReady {
			for _, starter := range seed.Starters {
				if !d.libs.store.StarterInstalled(starter) {
					d.starterOffer(c, starter)
				}
			}
		}
		if d.libs.err != "" {
			components.Text(c, d.libs.err).Wrap().FontSize(12).TextColor(c.Theme().Danger)
		}
	})
}

// starterOffer invites the person to add a bundled starter library. It is
// shown only while the store has no copy, so it never replaces one.
func (d *dashboard) starterOffer(c *ui.Context, starter seed.Starter) {
	p := appPalette(c)
	ui.Column(c.Key("starter-library-"+starter.Key)).FillWidth().Gap(8).Padding(12).Radius(10).Background(p.panel).Border(1, p.border).Children(func() {
		components.Text(c, starter.Name).FontSize(13).FontWeight(600)
		components.Text(c, starter.Summary).Wrap().FontSize(12).FontWeight(500).TextColor(p.tertiary)
		ui.Row(c).Children(func() {
			secondaryButton(c, "Add starter library").Label("Add " + starter.Name).OnClick(func() { d.addStarterLibrary(starter) })
		})
	})
}

func (d *dashboard) addStarterLibrary(starter seed.Starter) {
	d.libs.err = ""
	if _, _, err := d.libs.store.InstallStarter(starter); err != nil {
		d.libs.err = err.Error()
	}
	d.libs.refresh(true)
}

func (d *dashboard) libraryMenu(m *ui.Menu, lib libraries.Library) {
	if m.Item("Open").Disabled(lib.Err != nil).Chosen() {
		d.openLibrary(lib)
	}
	if m.Item("Export…").Disabled(lib.Err != nil).Chosen() {
		d.exportLibrary(lib)
	}
	if m.Item(revealLabel()).Chosen() {
		mygo.Shell.ShowItemInFolder(lib.Dir)
	}
	if m.Item("Delete…").Chosen() {
		d.libs.deleteOpen, d.libs.deleteTarget, d.libs.err = true, lib, ""
	}
}

func (d *dashboard) newLibraryDialog(c *ui.Context) {
	colors := appPalette(c)
	components.Dialog(c, &d.libs.newOpen, components.DialogOptions{Label: "New library"}, func(panel ui.Element) {
		panel.Width(440).Padding(28).Gap(16).Background(colors.panel).Radius(12)
		components.Text(c, "New component library").Bold().FontSize(20)
		components.Text(c, "It starts with a small token contract you can edit in its catalogue.").Wrap().TextColor(colors.muted).FontSize(13)
		input := components.TextBox(c, &d.libs.newName, components.TextBoxOptions{}).Label("Library name").Placeholder("Library name").FillWidth().Height(42)
		submit := func() {
			lib, err := d.libs.create()
			if err != nil {
				d.libs.err = err.Error()
				return
			}
			d.openLibrary(lib)
		}
		input.OnSubmit(submit)
		if d.libs.err != "" {
			components.Text(c, d.libs.err).Wrap().TextColor(c.Theme().Danger)
		}
		ui.Row(c).FillWidth().Justify(ui.End).Gap(10).Children(func() {
			components.Button(c, "Cancel", components.ButtonSecondary).OnClick(func() { d.libs.newOpen = false })
			components.Button(c, "Create library", components.ButtonPrimary).OnClick(submit)
		})
	})
}

func (d *dashboard) deleteLibraryDialog(c *ui.Context) {
	colors := appPalette(c)
	components.Dialog(c, &d.libs.deleteOpen, components.DialogOptions{Label: "Confirm library deletion"}, func(panel ui.Element) {
		panel.Width(440).Padding(28).Gap(16).Background(colors.panel).Radius(12)
		components.Text(c, "Delete "+d.libs.deleteTarget.Name+"?").Bold().FontSize(20).Wrap()
		components.Text(c, "This removes the library and its assets from your libraries. Projects that already use a copy keep it. Export it first to keep a backup.").Wrap().TextColor(colors.muted).FontSize(13)
		ui.Row(c).FillWidth().Justify(ui.End).Gap(10).Children(func() {
			components.Button(c, "Cancel", components.ButtonSecondary).OnClick(func() { d.libs.deleteOpen = false })
			components.Button(c, "Delete library", components.ButtonPrimary).OnClick(func() {
				if err := d.libs.store.Delete(d.libs.deleteTarget.ID); err != nil {
					d.libs.err = err.Error()
				}
				d.libs.deleteOpen = false
				d.libs.refresh(true)
			})
		})
	})
}

func (d *dashboard) importLibrary() {
	src := chooseFolder(d.win, "Import library folder")
	if src == "" {
		return
	}
	d.libs.err = ""
	if _, err := d.libs.store.Import(src); err != nil {
		d.libs.err = err.Error()
	}
	d.libs.refresh(true)
}

func (d *dashboard) exportLibrary(lib libraries.Library) {
	parent := chooseFolder(d.win, "Export library into folder")
	if parent == "" {
		return
	}
	d.libs.err = ""
	dest := filepath.Join(parent, strings.TrimSuffix(filepath.Base(lib.Path), ".lib.ble"))
	if err := d.libs.store.Export(lib.ID, dest); err != nil {
		d.libs.err = err.Error()
	}
}
