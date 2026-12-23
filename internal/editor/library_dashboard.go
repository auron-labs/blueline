package editor

// library_dashboard.go: Home's Libraries section, which lists the global
// component libraries and creates, opens, deletes, exports and imports them.

import (
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/libraries/seed"
	"blueline/internal/textfmt"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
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
	lib, err := l.store.CreateWith(l.newName, nil)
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

// librariesLayout identifies what the Libraries section lists, which it is made
// again for when it changes. It also rescans the store, at most once per
// libraryRescan, so revisions saved from an editor window show up.
func (d *dashboard) librariesLayout() string {
	d.libs.refresh(false)
	var b strings.Builder
	fmt.Fprintf(&b, "%t|%s\n", d.libs.storeReady, d.libs.err)
	for _, lib := range d.libs.items {
		fmt.Fprintf(&b, "%s|%s|%q|%d|%d|%v\n", lib.ID, lib.Name, lib.Description, lib.Revision, lib.Contract, lib.Err)
	}
	if d.libs.storeReady {
		for _, starter := range seed.Starters {
			fmt.Fprintf(&b, "%s:%t\n", starter.Key, d.libs.store.StarterInstalled(starter))
		}
	}
	return b.String()
}

// librariesSection lists every global library on Home as a grid of cards,
// with import and new in its header, opening one when chosen and its actions in
// its right-click menu. Bundled starters not added yet are offered below.
func (d *dashboard) librariesSection() {
	p := appPalette()
	ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			sectionTitle("Component libraries")
			homeCount(func() int { return len(d.libs.items) })
			ui.Spacer().Style(s.Grow(1))
			secondaryButton("Import…").Label("Import library").OnClick(d.importLibrary)
			secondaryButton("New library").OnClick(func() { d.libs.newOpen, d.libs.newName, d.libs.err = true, "", "" })
		})
		ui.DynamicOn(live(d.librariesLayout), func(string) {
			if len(d.libs.items) == 0 {
				components.Text("No component libraries yet. Build one once, use it in any project.").Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.tertiary))
			} else {
				ui.Box().Style(s.Width(s.Fill), s.Gap(16), s.Columns(s.Repeat(3, s.Fr(1)))).Children(func() {
					for _, lib := range d.libs.items {
						d.libraryCard(lib)
					}
				})
			}
			if d.libs.storeReady {
				for _, starter := range seed.Starters {
					if !d.libs.store.StarterInstalled(starter) {
						d.starterOffer(starter)
					}
				}
			}
			if d.libs.err != "" {
				components.Text(d.libs.err).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			}
		})
	})
}

// libraryCard is a library on Home: what it is for, or why it cannot be read.
func (d *dashboard) libraryCard(lib libraries.Library) {
	p := appPalette()
	card := components.Button("", components.ButtonGhost).Label("Open library "+lib.Name).
		Style(s.Width(s.Fill), s.MinWidth(0), s.Height(128), s.Padding(16), s.Radius(10), s.BorderWidth(1), s.BorderColor(p.border), s.Justify(s.Start), s.Align(s.Start), s.TextAlign(s.Start), s.Disabled(s.Opacity(1))).
		Disabled(lib.Err != nil).Key("library-" + lib.ID)
	card.ContextMenu(func(m *ui.Menu) { d.libraryMenu(m, lib) })
	card.Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8), s.Align(s.Start)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				if lib.Err != nil {
					components.Icon(lucide.TriangleAlert()).Style(s.Width(16), s.Height(16), s.NoShrink(true), s.TextColor(p.warning))
				} else {
					navIcon(lucide.Library(), 16)
				}
				components.Text(lib.Name).Style(s.FontSize(13), s.FontWeight(500), s.SingleLine(true), s.MinWidth(0))
			})
			if lib.Err != nil {
				// What to do is a line of its own, so a long reason never cuts it off.
				why := "Unavailable: " + strings.TrimSuffix(lib.Err.Error(), ".") + "."
				components.Text(why).Tooltip(why).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.warning), s.MaxLines(3))
				components.Text("Restore it or delete the library.").Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.warning))
				return
			}
			components.Text(lib.Description).Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(p.muted), s.MaxLines(3))
			ui.Spacer().Style(s.Grow(1))
			ui.Row().Style(s.Gap(12)).Children(func() {
				components.Text(fmt.Sprintf("Revision %d", lib.Revision)).Style(s.FontSize(12), s.TextColor(p.tertiary))
				components.Text(textfmt.Count(lib.Contract, "token", "tokens")).Style(s.FontSize(12), s.TextColor(p.tertiary))
			})
		})
	})
	card.OnClick(func() { d.openLibrary(lib) })
}

// starterOffer invites the person to add a bundled starter library. It is
// shown only while the store has no copy, so it never replaces one.
func (d *dashboard) starterOffer(starter seed.Starter) {
	p := appPalette()
	ui.Column().Key("starter-library-"+starter.Key).Style(s.Width(s.Fill), s.Gap(8), s.Padding(12), s.Radius(10), s.Background(p.panel), s.BorderWidth(1), s.BorderColor(p.border)).Children(func() {
		components.Text(starter.Name).Style(s.FontSize(13), s.FontWeight(600))
		components.Text(starter.Summary).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(p.tertiary))
		ui.Row().Children(func() {
			secondaryButton("Add starter library").Label("Add " + starter.Name).OnClick(func() { d.addStarterLibrary(starter) })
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
	m.Item("Open").Disabled(lib.Err != nil).OnClick(act(func() { d.openLibrary(lib) }))
	m.Item("Export…").Disabled(lib.Err != nil).OnClick(act(func() { d.exportLibrary(lib) }))
	m.Item(revealLabel()).OnClick(func() { mygo.Shell.ShowItemInFolder(lib.Dir) })
	m.Item("Delete…").OnClick(act(func() {
		d.libs.deleteOpen, d.libs.deleteTarget, d.libs.err = true, lib, ""
	}))
}

func (d *dashboard) newLibraryDialog() {
	colors := appPalette()
	open := bound(func() bool { return d.libs.newOpen }, func(v bool) { d.libs.newOpen = v })
	components.Dialog(open, components.DialogOptions{Label: "New library"}, func(panel ui.Element) {
		observeChanges(panel).Style(s.Width(440), s.Padding(28), s.Gap(16), s.Background(colors.panel), s.Radius(12))
		components.Text("New component library").Style(s.FontWeight(s.Bold), s.FontSize(20))
		components.Text("It starts with a small token contract you can edit in its catalogue.").Style(s.TextColor(colors.muted), s.FontSize(13))
		submit := func() {
			lib, err := d.libs.create()
			if err != nil {
				d.libs.err = err.Error()
				return
			}
			d.openLibrary(lib)
		}
		components.TextBox(bound(func() string { return d.libs.newName }, func(v string) { d.libs.newName = v }), components.TextBoxOptions{}).Label("Library name").Placeholder("Library name").OnSubmit(submit).Style(s.Width(s.Fill), s.Height(42))
		ui.Show(live(func() bool { return d.libs.err != "" }), func() {
			ui.Text(live(func() string { return d.libs.err })).Style(s.TextColor(s.Palette.Danger))
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(10)).Children(func() {
			components.Button("Cancel", components.ButtonSecondary).OnClick(func() { d.libs.newOpen = false })
			components.Button("Create library", components.ButtonPrimary).OnClick(submit)
		})
	})
}

func (d *dashboard) deleteLibraryDialog() {
	colors := appPalette()
	open := bound(func() bool { return d.libs.deleteOpen }, func(v bool) { d.libs.deleteOpen = v })
	// The panel is built each time the dialog opens, after the library to delete is chosen.
	components.Dialog(open, components.DialogOptions{Label: "Confirm library deletion"}, func(panel ui.Element) {
		observeChanges(panel).Style(s.Width(440), s.Padding(28), s.Gap(16), s.Background(colors.panel), s.Radius(12))
		components.Text("Delete "+d.libs.deleteTarget.Name+"?").Style(s.FontWeight(s.Bold), s.FontSize(20))
		components.Text("This removes the library and its assets from your libraries. Projects that already use a copy keep it. Export it first to keep a backup.").Style(s.TextColor(colors.muted), s.FontSize(13))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(10)).Children(func() {
			components.Button("Cancel", components.ButtonSecondary).OnClick(func() { d.libs.deleteOpen = false })
			components.Button("Delete library", components.ButtonPrimary).OnClick(func() {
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
	dest := filepath.Join(parent, docpath.Title(filepath.Base(lib.Path)))
	if err := d.libs.store.Export(lib.ID, dest); err != nil {
		d.libs.err = err.Error()
	}
}
