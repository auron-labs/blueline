package editor

import (
	"blueline/internal/ble"
	"blueline/internal/projects"
	"blueline/internal/session"
	"fmt"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

func fontWarning(c *ui.Context, text string) {
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
		components.Icon(c, lucide.TriangleAlert()).Size(14, 14).TextColor(c.Theme().Warning)
		components.Text(c, text).FontSize(12).TextColor(c.Theme().Warning).Wrap().Grow(1).MinWidth(0)
	})
}

// missingFontNote warns under a text layer's Font field when its family is
// not installed.
func (a *editorApp) missingFontNote(c *ui.Context, e *ble.Expanded) {
	value := propStr(a.cv.Session, e, "fontFamily")
	family, missing := session.MissingFont(value)
	if !missing {
		return
	}
	fontWarning(c, family+" is not installed. Showing the system font.")
	if _, bound := ble.VarName(bindingValue(e, "fontFamily")); !bound {
		components.Button(c, "Replace font", components.ButtonSecondary).Label("Replace " + family).OnClick(func() { a.fontPicker.open = true })
	}
}

// missingFontsSection lists the document's missing fonts, each with an action
// that selects the layers using it.
func (a *editorApp) missingFontsSection(c *ui.Context) {
	s := a.cv
	s.layout()
	if len(s.MissingFonts()) == 0 {
		return
	}
	components.Text(c, "Missing fonts").Bold()
	for _, use := range s.MissingFonts() {
		ui.Row(c.Key("missing-font-" + use.Family)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { fontWarning(c, use.Summary()) })
			components.Button(c, "Select layers", components.ButtonSecondary).Label("Select layers using "+use.Family).Padding(0, 8).Height(24).OnClick(func() { s.selectNodes(use.NodeIDs) })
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
		missing := session.MissingFontFamilies(design.Fonts)
		if len(missing) > 0 {
			affected++
		}
		all = append(all, missing...)
	}
	return session.MissingFontFamilies(all), affected
}

// missingFontsNotice is the Project tab's one dismissible warning about fonts
// the project's designs use and the machine lacks; design rows only carry a
// subtle icon.
func (a *editorApp) missingFontsNotice(c *ui.Context) {
	if a.activeProject() == nil || a.fontsDismissed {
		return
	}
	families, affected := missingFontsSummary(a.nav.designs)
	if len(families) == 0 {
		return
	}
	ui.Row(c).FillWidth().Gap(8).Padding(10, 12).Radius(10).Border(1, c.Theme().Warning).AlignItems(ui.Start).Children(func() {
		components.Icon(c, lucide.TriangleAlert()).Size(14, 14).TextColor(c.Theme().Warning)
		components.Text(c, fmt.Sprintf("Missing fonts: %s. Used by %s; fallbacks are shown instead.", strings.Join(families, ", "), designCount(affected))).FontSize(12).Wrap().Grow(1).MinWidth(0)
		components.IconButton(c, lucide.X(), "Dismiss missing fonts notice", components.IconButtonCompact).OnClick(func() { a.fontsDismissed = true })
	})
}

// missingFontsLine marks a design row whose text uses fonts the machine lacks
// with a warning icon; the tooltip names the fonts.
func missingFontsLine(c *ui.Context, design projects.Design) {
	families := session.MissingFontFamilies(design.Fonts)
	if len(families) == 0 {
		return
	}
	components.Icon(c, lucide.TriangleAlert()).Size(13, 13).TextColor(c.Theme().Warning).Tooltip("Missing fonts: " + strings.Join(families, ", "))
}

// loadMissingFonts is the canvas's variant of Session.LoadMissingFonts, with the fetch in the background and the
// design laid out again as the fonts arrive.
func (cv *canvas) loadMissingFonts() {
	fetch, arrived := cv.MissingFontLoad()
	if fetch == nil {
		return
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("canvas.loadMissingFonts", "editor")
		fetch()
		cv.runOnMain(arrived)
	}()
}

// loadIconifyIcons starts loading a design's remote Iconify artwork off the UI
// thread; arrival invalidates and redraws through the session.
func (cv *canvas) loadIconifyIcons() {
	fetch, arrived := cv.IconifyLoad()
	if fetch == nil {
		return
	}
	go func() {
		defer errorreport.RecoverAndRepanicWithTags("canvas.loadIconifyIcons", "editor")
		fetch()
		cv.runOnMain(arrived)
	}()
}
