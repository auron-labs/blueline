package editor

// export_menu.go: the Export and Import menus and saving a copy as a library.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/docpath"
	"blueline/internal/imagestore"
	"blueline/internal/markup"
	"strings"

	"github.com/auron-labs/mygo"
	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/ui"
)

func (a *editorApp) saveLibrary() {
	s := a.cv
	data, err := s.Doc.Bytes()
	if err != nil {
		s.Status = err.Error()
		return
	}
	inBackground(nil, "editorApp.saveLibrary", func() func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title: "Save library", DefaultPath: "library.lib.ble",
		})
		if err != nil || path == "" {
			reportError(err)
			return nil
		}
		if !docpath.IsLibrary(path) {
			path = docpath.Title(path) + docpath.LibraryExt
		}
		reportError(atomicfile.WriteFile(path, data, 0o644))
		return nil
	})
}

// exportMenu is the Export… menu: the design as an image, a
// document or code, and as a library. The dialog waits off the UI thread; the
// export runs on it because it reads the session and paints.
func (a *editorApp) exportMenu(m *ui.Menu) {
	s := a.cv
	m.Item("Export token JSON…").OnClick(act(a.beginTokenExport))
	export := func(m *ui.Menu, label, def string, fn func(string) error) {
		m.Item(label).OnClick(func() {
			inBackground(onWindow(a.win), "editorApp.exportMenu", func() func() {
				path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Title: label, DefaultPath: def})
				if err != nil || path == "" {
					reportError(err)
					return nil
				}
				return func() { reportError(fn(path)) }
			})
		})
	}
	for _, f := range []struct{ label, def string }{
		{"Export PNG", "export.png"}, {"Export JPEG", "export.jpg"}, {"Export WEBP", "export.webp"}, {"Export PDF", "export.pdf"},
	} {
		export(m, f.label, f.def, func(p string) error { return s.reportUnsupported(s.ExportFile(p, 2)) })
	}
	export(m, "Export SVG", "export.svg", func(p string) error { return s.reportUnsupported(s.Export(p, "svg", 0)) })
	m.Submenu("Export HTML", func(m *ui.Menu) { a.htmlExportMenu(m) })
	m.Separator()
	m.Submenu("Export selection as ZIP", func(m *ui.Menu) {
		for _, f := range []string{"png", "jpg", "webp", "svg"} {
			export(m, "Each layer as "+strings.ToUpper(f), "export.zip", func(p string) error { return s.reportUnsupported(s.ExportSelectionZip(p, f, 2)) })
		}
	})
	export(m, "Export selection as PDF", "export.pdf", func(p string) error { return s.reportUnsupported(nil, s.ExportSelectionPDF(p, 2)) })
	export(m, "Export slides as PDF", "slides.pdf", func(p string) error { return s.reportUnsupported(nil, s.ExportSlidesPDF(p, 2)) })
	export(m, "Export slides ZIP", "slides.zip", func(p string) error { return s.reportUnsupported(nil, s.ExportSlides(p, 2)) })
	// Artwork is placed in designs, not used as a component library.
	if !a.isArt() {
		m.Separator()
		m.Item("Save copy as .lib.ble").OnClick(act(a.saveLibrary))
	}
}

// htmlExportMenu lists the HTML export choices: plain CSS or Tailwind, as one
// file or a project folder, or React components in one file, with images embedded or copied beside the page.
func (a *editorApp) htmlExportMenu(m *ui.Menu) {
	s := a.cv
	assets := markup.AssetsEmbed
	if s.HTMLFiles {
		assets = markup.AssetsFiles
	}
	for _, c := range []struct {
		label string
		opts  markup.Options
	}{
		{"Plain CSS file…", markup.Options{Mode: markup.ModePlain, Scaffold: markup.ScaffoldSingle}},
		{"Tailwind file…", markup.Options{Mode: markup.ModeTailwind, Scaffold: markup.ScaffoldSingle}},
		{"Plain CSS project folder…", markup.Options{Mode: markup.ModePlain, Scaffold: markup.ScaffoldProject}},
		{"Tailwind project folder…", markup.Options{Mode: markup.ModeTailwind, Scaffold: markup.ScaffoldProject}},
		{"React file…", markup.Options{Mode: markup.ModeReact, Scaffold: markup.ScaffoldSingle}},
		{"Tailwind React file…", markup.Options{Mode: markup.ModeReactTailwind, Scaffold: markup.ScaffoldSingle}},
	} {
		opts := c.opts
		opts.Assets = assets
		m.Item(c.label).OnClick(func() { go a.exportHTML(opts) })
	}
	m.Separator()
	label := "Images: embedded in the page"
	if s.HTMLFiles {
		label = "Images: copied to assets/"
	}
	m.Item(label).OnClick(act(func() { s.HTMLFiles = !s.HTMLFiles }))
}

// exportHTML asks where to write the design as HTML or React and writes it.
func (a *editorApp) exportHTML(opts markup.Options) {
	defer errorreport.RecoverAndRepanicWithTags("editorApp.exportHTML", "editor")
	var path string
	var err error
	if opts.Scaffold == markup.ScaffoldProject {
		var paths []string
		paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose export folder", Directory: true})
		if len(paths) > 0 {
			path = paths[0]
		}
	} else {
		title, name := "Export HTML", "export.html"
		if markup.IsReactMode(opts.Mode) {
			title, name = "Export React", "export.tsx"
		}
		path, err = mygo.Dialog.Save(mygo.SaveDialogOptions{Title: title, DefaultPath: name})
	}
	if err != nil || path == "" {
		reportError(err)
		return
	}
	if _, err = a.cv.ExportHTMLAs(path, opts); err != nil {
		reportError(err)
		return
	}
	update(a.win, func() { _ = a.cv.reportUnsupported(nil, nil) })
}

// importMenu is the Import… menu: what can be brought into the design.
func (a *editorApp) importMenu(m *ui.Menu) {
	s := a.cv
	m.Item("Import token JSON…").OnClick(act(a.chooseTokenImport))
	pick := func(label string, exts []string, fn func(string) error) {
		m.Item(label).OnClick(func() {
			inBackground(onWindow(a.win), "editorApp.importMenu", func() func() {
				paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Title: label, Filters: []mygo.FileFilter{{Name: label, Extensions: exts}}})
				if err != nil || len(paths) == 0 {
					reportError(err)
					return nil
				}
				return func() { reportError(fn(paths[0])) }
			})
		})
	}
	pick("Import image…", imagestore.Extensions, s.ImportImageFile)
	pick("Import SVG…", []string{"svg"}, s.ImportSVGFile)
}
