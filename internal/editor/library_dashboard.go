package editor

// library_dashboard.go: the dashboard's Libraries page, which lists the
// global component libraries and creates, opens, deletes, exports and
// imports them.

import (
	"errors"
	"fmt"
	"maquette/internal/libraries"
	"maquette/internal/libraries/seed"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"
)

// librarySection is the dashboard's state for the Libraries section.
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
		open = func(path string) error { _, err := docs.Open(path); return err }
	}
	if err := open(lib.Path); err != nil {
		d.libs.err = err.Error()
	}
}

// librariesPage is the Libraries destination: every global library, with
// import and new in the header and the actions of each in its menu.
func (d *dashboard) librariesPage(c *ui.Context) {
	colors := appPalette(c)
	d.libs.refresh(false)
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		components.Text(c, "Libraries").FontSize(28).Bold().Grow(1)
		components.IconButton(c, lucide.FolderInput(), "Import library", components.IconButtonPlain).Size(28, 28).Border(1, colors.border).OnClick(d.importLibrary)
		components.IconButton(c, lucide.Plus(), "New library", components.IconButtonPlain).Size(28, 28).Border(1, colors.border).OnClick(func() { d.libs.newOpen, d.libs.newName, d.libs.err = true, "", "" })
	})
	if len(d.libs.items) == 0 {
		components.Text(c, "No component libraries yet. Build one once, use it in any project.").Wrap().FontSize(12).TextColor(colors.muted)
	}
	if d.libs.storeReady {
		for _, starter := range seed.Starters {
			if !d.libs.store.StarterInstalled(starter) {
				d.starterOffer(c, starter)
			}
		}
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		for _, lib := range d.libs.items {
			ui.Row(c.Key("library-" + lib.ID)).FillWidth().Gap(8).Padding(8).Radius(6).Background(colors.raised).AlignItems(ui.Center).Children(func() {
				components.Icon(c, lucide.Library()).Size(20, 20).TextColor(colors.muted)
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					components.Button(c, lib.Name, components.ButtonGhost).Label("Open library " + lib.Name).Padding(0).MinWidth(0).AlignItems(ui.Start).Justify(ui.Start).TextAlign(ui.Start).Disabled(lib.Err != nil).OnClick(func() { d.openLibrary(lib) })
					if lib.Err != nil {
						components.Text(c, "Unavailable: "+lib.Err.Error()).Wrap().FontSize(12).TextColor(c.Theme().Warning)
					} else {
						components.Text(c, fmt.Sprintf("Revision %d · %d tokens", lib.Revision, lib.Contract)).FontSize(12).TextColor(colors.muted).SingleLine()
					}
				})
				components.IconButton(c, lucide.Ellipsis(), "Actions for "+lib.Name, components.IconButtonPlain).Size(28, 28).Border(1, colors.border).PopoverMenuButton(func(m *ui.Menu) { d.libraryMenu(m, lib) })
			})
		}
	})
	if d.libs.err != "" {
		components.Text(c, d.libs.err).Wrap().FontSize(12).TextColor(c.Theme().Danger)
	}
}

// starterOffer invites the user to install a bundled starter library. It
// is shown only while the store has no copy, so it never replaces one.
func (d *dashboard) starterOffer(c *ui.Context, starter seed.Starter) {
	colors := appPalette(c)
	ui.Column(c.Key("starter-library-" + starter.Key)).FillWidth().Gap(12).Padding(16).Radius(10).Background(colors.raised).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			components.Text(c, starter.Name).Bold()
			components.Text(c, starter.Summary).Wrap().FontSize(12).TextColor(colors.muted)
		})
		ui.Row(c).Children(func() {
			components.Button(c, "Add "+starter.Name, components.ButtonOutline).OnClick(func() { d.addStarterLibrary(starter) })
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
	if m.Item("Show in folder").Chosen() {
		d.openProjectFolder(lib.Dir)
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

func (d *dashboard) chooseFolder(title string) string {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: d.win, Title: title, Directory: true})
	if err != nil {
		if !errors.Is(err, mygo.ErrCanceled) {
			d.libs.err = err.Error()
		}
		return ""
	}
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

func (d *dashboard) importLibrary() {
	src := d.chooseFolder("Import library folder")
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
	parent := d.chooseFolder("Export library into folder")
	if parent == "" {
		return
	}
	d.libs.err = ""
	dest := filepath.Join(parent, strings.TrimSuffix(filepath.Base(lib.Path), ".lib.mqt"))
	if err := d.libs.store.Export(lib.ID, dest); err != nil {
		d.libs.err = err.Error()
	}
}
