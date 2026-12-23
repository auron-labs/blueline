package editor

import (
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"blueline/internal/projects"
	"blueline/internal/textfmt"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

func fontWarning(text string) {
	ui.Row().Style(style.Width(style.Fill), style.Gap(6), style.Align(style.Start)).Children(func() {
		components.Icon(lucide.TriangleAlert()).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Warning))
		components.Text(text).Style(style.FontSize(12), style.TextColor(style.Palette.Warning), style.Grow(1), style.MinWidth(0))
	})
}

// missingFontNote warns under a text layer's Font field when its family is
// not installed.
func (a *editorApp) missingFontNote(e *ble.Expanded) {
	rebuilt(func() { a.missingFontNoteRows(a.fresh(e)) })
}

func (a *editorApp) missingFontNoteRows(e *ble.Expanded) {
	value := propStr(a.cv.Session, e, "fontFamily")
	family, missing := fonts.Missing(value)
	if !missing {
		return
	}
	fontWarning(family + " is not installed. Showing the system font.")
	if _, bound := ble.VarName(bindingValue(e, "fontFamily")); !bound {
		components.Button("Replace font", components.ButtonSecondary).Label("Replace " + family).OnClick(func() { a.fontPicker.open = true })
	}
}

// missingFontsSection lists the document's missing fonts, each with an action
// that selects the layers using it.
func (a *editorApp) missingFontsSection() {
	rebuilt(a.missingFontRows)
}

func (a *editorApp) missingFontRows() {
	s := a.cv
	s.layout()
	if len(s.MissingFonts()) == 0 {
		return
	}
	components.Text("Missing fonts").Style(style.FontWeight(style.Bold))
	for _, use := range s.MissingFonts() {
		ui.Row().Key("missing-font-"+use.Family).Style(style.Width(style.Fill), style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() { fontWarning(use.Summary()) })
			components.Button("Select layers", components.ButtonSecondary).Label("Select layers using "+use.Family).Style(style.Padding(0, 8), style.Height(24)).OnClick(func() { s.selectNodes(use.NodeIDs) })
		})
	}
}

func (s *canvas) selectNodes(ids []string) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var sel []string
	var walk func(e *ble.Expanded, prefix string)
	walk = func(e *ble.Expanded, prefix string) {
		path := prefix + e.Node.ID
		if want[e.Node.ID] && s.DocNode(e) != nil {
			sel = append(sel, path)
		}
		for _, k := range e.Children {
			walk(k, path+"/")
		}
	}
	for _, r := range s.layout().Roots {
		walk(r, "")
	}
	s.Sel = sel
}

// missingFontsSummary lists the families the machine lacks across a project's
// designs and how many designs use at least one of them.
func missingFontsSummary(designs []projects.Design) (families []string, affected int) {
	var all []string
	for _, design := range designs {
		missing := fonts.MissingFamilies(design.Fonts)
		if len(missing) > 0 {
			affected++
		}
		all = append(all, missing...)
	}
	return fonts.MissingFamilies(all), affected
}

// missingFontsNotice is the Project tab's one dismissible warning about fonts
// the project's designs use and the machine lacks; design rows only carry a
// subtle icon.
func (a *editorApp) missingFontsNotice() {
	rebuilt(a.missingFontsNoticeRow)
}

func (a *editorApp) missingFontsNoticeRow() {
	if a.activeProject() == nil || a.fontsDismissed {
		return
	}
	families, affected := missingFontsSummary(a.nav.designs)
	if len(families) == 0 {
		return
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(8), style.Padding(10, 12), style.Radius(10), style.BorderWidth(1), style.BorderColor(style.Palette.Warning), style.Align(style.Start)).Children(func() {
		components.Icon(lucide.TriangleAlert()).Style(style.Width(14), style.Height(14), style.TextColor(style.Palette.Warning))
		components.Text(fmt.Sprintf("Missing fonts: %s. Used by %s; fallbacks are shown instead.", strings.Join(families, ", "), textfmt.Count(affected, "design", "designs"))).Style(style.FontSize(12), style.Grow(1), style.MinWidth(0))
		components.IconButton(lucide.X(), "Dismiss missing fonts notice", components.IconButtonCompact).OnClick(func() { a.fontsDismissed = true })
	})
}

// missingFontsLine marks a design row whose text uses fonts the machine lacks
// with a warning icon; the tooltip names the fonts.
func missingFontsLine(design projects.Design) {
	families := fonts.MissingFamilies(design.Fonts)
	if len(families) == 0 {
		return
	}
	components.Icon(lucide.TriangleAlert()).Style(style.Width(13), style.Height(13), style.TextColor(style.Palette.Warning)).Tooltip("Missing fonts: " + strings.Join(families, ", "))
}

// loadMissingFonts is the canvas's variant of Session.LoadMissingFonts, with the fetch in the background and the
// design laid out again as the fonts arrive.
func (s *canvas) loadMissingFonts() {
	fetch, arrived := s.MissingFontLoad()
	if fetch == nil {
		return
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("canvas.loadMissingFonts", "editor")
		fetch()
		s.runOnMain(arrived)
	}()
}

// loadIconifyIcons starts loading a design's remote Iconify artwork off the UI
// thread; arrival invalidates and redraws through the session.
func (s *canvas) loadIconifyIcons() {
	fetch, arrived := s.IconifyLoad()
	if fetch == nil {
		return
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("canvas.loadIconifyIcons", "editor")
		fetch()
		s.runOnMain(arrived)
	}()
}
