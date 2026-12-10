package editor

import (
	"blueline/internal/ble"
	"blueline/internal/libraries/looks"
	"blueline/internal/projects"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image/png"
	"maps"
	"path/filepath"
	"slices"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// systemDocumentDialog is shared by the project and editor creation actions.
type systemDocumentDialog struct {
	open    bool
	busy    bool
	project projects.Project
	title   string
	source  string
	look    string // the starter look a new system copies; "" starts empty
	system  *ble.Document
	modes   ble.Theme
	err     string
}

func newSystemDocumentDialog(p projects.Project) systemDocumentDialog {
	return systemDocumentDialog{open: true, project: p, title: "Untitled system"}
}

func newDesignUsingSystemDialog(p projects.Project, path string) systemDocumentDialog {
	d := systemDocumentDialog{open: true, project: p, source: path, modes: ble.Theme{}}
	system, err := ble.ReadDesignSystem(path)
	if err != nil {
		d.err = err.Error()
		return d
	}
	d.system = system
	d.modes = projects.DefaultModes(system)
	return d
}

func (d *systemDocumentDialog) view(create func()) {
	open := bound(func() bool { return d.open }, func(v bool) { d.open = v })
	busy := live(func() bool { return d.busy })
	// The panel is built each time the dialog opens, so it reads the dialog as it was made.
	components.Dialog(open, components.DialogOptions{Label: "New design system"}, func(panel ui.Element) {
		title := "New design system"
		if d.source != "" {
			title = "New design using this system"
		}
		width := float32(480)
		if d.source == "" {
			width = 624
		}
		observeChanges(panel).Label(title).Style(s.Width(width), s.Padding(24), s.Gap(16), s.Background(appPalette().panel))
		components.Text(title).Style(s.FontSize(20), s.FontWeight(s.Bold))
		if d.source == "" {
			components.Text("System name")
			components.TextBox(bound(func() string { return d.title }, func(v string) { d.title = v }), components.TextBoxOptions{}).Label("System name").Disabled(busy)
			d.lookPicker(busy)
			components.Text("Saved in your project's .blueline folder as a native .lib.ble document. A look is copied, so changing it changes only this project.").Style(s.FontSize(12), s.TextColor(appPalette().tertiary))
		} else if d.system != nil {
			components.Text(d.system.DesignSystem().Title)
			components.Text("Choose the design's initial modes. These control the artwork, independently of app appearance.").Style(s.TextColor(appPalette().muted))
			for _, axis := range slices.Sorted(maps.Keys(d.system.Themes)) {
				components.Text("Initial " + axis)
				selected := bound(func() string { return d.modes[axis] }, func(v string) { d.modes[axis] = v })
				ui.Select(selected, d.system.Themes[axis]).Key("initial-mode-" + axis).Label("Initial " + axis).Disabled(busy)
			}
			if len(d.system.Themes) == 0 {
				components.Text("This system has no modes yet.").Style(s.TextColor(appPalette().muted))
			}
		}
		ui.Show(live(func() bool { return d.err != "" }), func() {
			ui.Text(live(func() string { return d.err })).Style(s.TextColor(s.Palette.Danger))
		})
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			components.Button("Cancel", components.ButtonSecondary).Disabled(busy).OnClick(func() { d.open = false })
			label := "Create system"
			if d.source != "" {
				label = "Create design"
			}
			components.Button(label, components.ButtonPrimary).Disabled(live(func() bool { return d.busy || d.source != "" && d.system == nil })).OnClick(create)
		})
	})
}

func (d *systemDocumentDialog) create(win *mygo.Window, open func(string)) {
	if d.busy || win == nil {
		return
	}
	d.busy, d.err = true, ""
	p, title, source, modes := d.project, d.title, d.source, maps.Clone(d.modes)
	var from *ble.Document
	if look, ok := looks.Lookup(d.look); ok {
		from = look.Document()
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("systemDocumentDialog.create", "editor")
		var path string
		var err error
		if source == "" {
			path, err = projects.CreateProjectDesignSystem(p, title, from)
		} else {
			path, err = projects.CreateNamedDesignUsingSystem(p, "Untitled", source, modes)
		}
		update(win, func() {
			d.busy = false
			if err != nil {
				d.err = err.Error()
				return
			}
			d.open = false
			open(path)
		})
	}()
}

func (a *editorApp) chooseDesignSystem() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "Choose design system", Filters: []mygo.FileFilter{{Name: "Design systems (.lib.ble, .lib.pen)", Extensions: []string{"ble", "pen"}}}})
	if err != nil {
		if !errors.Is(err, mygo.ErrCanceled) {
			a.systemError = err.Error()
		}
		return
	}
	if len(paths) == 0 {
		return
	}
	path := paths[0]
	if projects.IsPenDevFile(path) {
		project := a.activeProject()
		if project == nil {
			a.systemError = "Choose a project to import this design system into."
			return
		}
		if path, err = projects.ImportDesign(*project, path); err != nil {
			a.systemError = err.Error()
			return
		}
	}
	a.attachDesignSystem(path)
}

func (a *editorApp) attachDesignSystem(path string) {
	if err := a.cv.WS.AttachDesignSystem(path); err != nil {
		a.systemError = err.Error()
		return
	}
	a.systemError = ""
	a.cv.LibraryError = ""
	a.cv.Status = "Attached " + filepath.Base(path)
}

func (a *editorApp) reloadDesignSystem() {
	a.systemError = ""
	if err := a.cv.ReloadLibraries(); err != nil {
		return
	}
	a.cv.Status = "Design system reloaded"
}

// lookPicker chooses what a new system starts from: empty or a starter look.
// Choosing a look names the system after it while the name is untouched.
func (d *systemDocumentDialog) lookPicker(busy func() bool) {
	p := appPalette()
	components.Text("Start from")
	choices := append([]string{""}, lookNames()...)
	ui.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
		for start := 0; start < len(choices); start += 4 {
			ui.Row().Style(s.Gap(8)).Children(func() {
				for _, name := range choices[start:min(start+4, len(choices))] {
					d.lookTile(name, busy)
				}
			})
		}
	})
	ui.Text(live(func() string {
		if look, ok := looks.Lookup(d.look); ok {
			return look.Summary + "."
		}
		return "Add tokens, text styles and components yourself."
	})).Style(s.TextColor(p.muted))
}

func (d *systemDocumentDialog) lookTile(name string, busy func() bool) {
	p := appPalette()
	label := name
	if name == "" {
		label = "Empty"
	}
	tile := components.Button("", components.ButtonGhost).Key("look-"+label).Label("Start from "+label).Disabled(busy).Style(s.Width(138), s.Padding(6), s.Radius(8),
		s.Dynamic(live(func() s.Attr {
			if d.look == name {
				return s.Of(s.BorderWidth(2), s.BorderColor(p.accent), s.Background(p.subtle))
			}
			return s.Of(s.BorderWidth(1), s.BorderColor(p.border))
		})))
	tile.OnClick(func() {
		if d.title == "Untitled system" || d.title == d.look && d.look != "" {
			d.title = cmp.Or(name, "Untitled system")
		}
		d.look = name
	})
	tile.Children(func() {
		ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(126), s.Height(80), s.Radius(4), s.Background(p.raised), s.Overflow(s.Clip), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if thumb := lookThumbnail(name); thumb != nil {
					ui.Image(thumb).Style(s.Width(126), s.Height(80))
				} else {
					components.Icon(lucide.Plus()).Style(s.Width(20), s.Height(20), s.TextColor(p.tertiary))
				}
			})
			components.Text(label).Style(s.FontWeight(500), s.TextAlign(s.Start))
		})
	})
}

func lookNames() []string {
	names := make([]string, len(looks.All))
	for i, l := range looks.All {
		names[i] = l.Name
	}
	return names
}

var lookThumbnails = map[string]*ui.Bitmap{}

// lookThumbnail decodes a look's thumbnail once; nil for the empty choice.
func lookThumbnail(name string) *ui.Bitmap {
	look, ok := looks.Lookup(name)
	if !ok {
		return nil
	}
	if bitmap, ok := lookThumbnails[name]; ok {
		return bitmap
	}
	img, err := png.Decode(bytes.NewReader(look.Thumbnail()))
	if err != nil {
		panic(fmt.Sprintf("starter look %s: thumbnail: %v", name, err))
	}
	lookThumbnails[name] = ui.NewBitmap(img)
	return lookThumbnails[name]
}
