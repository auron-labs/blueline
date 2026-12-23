package editor

// breadcrumb.go: the header's path to the design shown: its project, the
// folders it is in and its name, which opens its actions.

import (
	"blueline/internal/docpath"
	"path"
	"path/filepath"
	"slices"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// designLocation is what the path is made from: the design's file, its
// project's name, and where the file is inside the project, or its name alone
// outside every project.
type designLocation struct{ file, project, rel string }

func (a *editorApp) location() designLocation {
	file := a.doc.Path()
	switch {
	case a.space != nil && a.space.key != "":
		return designLocation{file, a.space.name, a.space.designRel(a)}
	case file != "":
		return designLocation{file: file, rel: filepath.Base(file)}
	}
	return designLocation{rel: a.doc.State().Name}
}

// breadcrumb gives way to the header's buttons: its names are cut short, the
// folders' first and down to their icons.
func (a *editorApp) breadcrumb() {
	// The first name's padding is part of the header's.
	ui.Row().Style(style.Shrink(1), style.MinWidth(0), style.Gap(4), style.Margin(0, 0, 0, -4), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
		if a.doc == nil {
			return
		}
		ui.DynamicOn(live(a.location), func(at designLocation) {
			a.crumbFolders(at.rel)
			a.crumbDesign(at)
		})
	})
}

// crumbFolders are the project and the folders down to the design, each
// showing itself in the sidebar. A design outside every project has none. Only
// the two nearest folders are named, so that deep paths leave the design's name
// its room: "…" stands for those above.
func (a *editorApp) crumbFolders(rel string) {
	s := a.space
	if s == nil || s.key == "" {
		return
	}
	crumbButton("Show project "+s.name+" in sidebar", 8, func() { s.window.revealInSidebar(s.key) }, func() {
		projectAvatar(s.name, 18, 4, 10)
		crumbText(s.name)
	}).Style(style.MinWidth(18 + 8)).Tooltip(s.name)
	crumbSlash()
	var folders []string
	for folder := parentOf(rel); folder != ""; folder = parentOf(folder) {
		folders = append(folders, folder)
	}
	slices.Reverse(folders)
	keys := []string{s.key}
	for i, folder := range folders {
		keys = append(keys, folderRowKey(s.key, folder))
		above := len(folders) - 3 - i // the hidden folders below this one
		if above > 0 {
			continue
		}
		reveal := slices.Clone(keys)
		label, show := "Show folder "+path.Base(folder)+" in sidebar", func() { s.window.revealInSidebar(reveal...) }
		if above == 0 {
			crumbButton(label, 0, show, func() { crumbText("…") }).Tooltip(folder)
		} else {
			crumbButton(label, 16, show, func() {
				navIcon(lucide.Folder(), 14)
				crumbText(path.Base(folder))
			}).Style(style.MinWidth(14 + 8)).Tooltip(path.Base(folder))
		}
		crumbSlash()
	}
}

// crumbDesign is the design's name, which opens the menu its sidebar row has,
// and what keeps its file from being up to date.
func (a *editorApp) crumbDesign(at designLocation) {
	p := appPalette()
	name := docpath.Title(path.Base(at.rel))
	label := func() {
		if a.isSystem() {
			navIcon(lucide.LibraryBig(), 14)
		}
		components.Text(name).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(p.text), style.SingleLine(true), style.MinWidth(0))
	}
	if s := a.space; s == nil {
		crumbContent(label)
	} else {
		row := navRow{kind: navDesign, space: s, name: name, path: at.file, app: a, inHeader: true}
		if a.isSystem() {
			row.kind = navSystem
		}
		button := crumbButton(name+" actions", 1, nil, func() {
			label()
			// The chevron sits closer to the name than an icon before it.
			navIcon(lucide.ChevronDown(), 14).Style(style.Margin(0, 0, 0, -4))
		})
		button.PopoverMenuButton(func(m *ui.Menu) { s.window.designMenu(m, row) })
		s.window.renamePopover(button, row)
	}
	navDot("Unsaved changes", p.warning, func() bool { return a.doc.State().Edited })
	note := live(func() string { return documentNote(a.doc.State()) })
	ui.Show(func() bool { return note() != "" }, func() {
		ui.Text(note).Style(style.FontSize(12), style.TextColor(p.warning), style.SingleLine(true), style.NoShrink(true))
	})
}

// documentNote names what stands between the design and its file, "" when
// nothing does.
func documentNote(st mygo.DocumentState) string {
	switch {
	case st.Conflict:
		return "Conflict"
	case st.Deleted:
		return "Missing"
	case st.Path == "":
		return "Unsaved draft"
	case st.ReadOnly:
		return "Read only"
	}
	return ""
}

// crumbButton is one name of the path. The larger shrink, the sooner it is
// cut short.
func crumbButton(label string, shrink float32, click func(), content func()) ui.Element {
	button := components.Button("", components.ButtonGhost).Label(label).
		Style(style.Height(28), style.Padding(0, 4), style.Radius(6), style.MinWidth(0), style.Shrink(shrink), style.Overflow(style.Clip))
	if click != nil {
		button.OnClick(click)
	}
	return button.Children(func() { crumbContent(content) })
}

func crumbContent(content func()) {
	ui.Row().Style(style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(content)
}

func crumbText(text string) {
	components.Text(text).Style(style.FontSize(13), style.TextColor(appPalette().muted), style.SingleLine(true), style.MinWidth(0))
}

func crumbSlash() {
	components.Text("/").Style(style.FontSize(13), style.TextColor(appPalette().tertiary), style.NoShrink(true))
}
