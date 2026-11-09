package editor

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/oneo-me/onevra/source/components"
	"github.com/oneo-me/onevra/source/icons/lucide"

	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

// fontWarning is a warning icon beside text, for fonts the machine lacks.
func fontWarning(c *ui.Context, text string) {
	ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Start).Children(func() {
		components.Icon(c, lucide.TriangleAlert()).Size(14, 14).TextColor(c.Theme().Warning)
		components.Text(c, text).FontSize(12).TextColor(c.Theme().Warning).Wrap().Grow(1).MinWidth(0)
	})
}

// missingFontNote warns under a text layer's Font field when its family is
// not installed.
func (a *editorApp) missingFontNote(c *ui.Context, e *pen.Expanded) {
	value := propStr(a.sess, e, "fontFamily")
	family, missing := missingFont(value)
	if !missing {
		return
	}
	fontWarning(c, family+" is not installed. Showing "+fontFallbackName(value)+".")
	if _, bound := pen.VarName(bindingValue(e, "fontFamily")); !bound {
		components.Button(c, "Replace font", components.ButtonSecondary).Label("Replace " + family).OnClick(func() { a.fontPicker.open = true })
	}
}

// missingFontsSection lists the document's missing fonts, each with an action
// that selects the layers using it.
func (a *editorApp) missingFontsSection(c *ui.Context) {
	s := a.sess
	if len(s.missingFonts) == 0 {
		return
	}
	components.Text(c, "MISSING FONTS").Bold()
	for _, use := range s.missingFonts {
		ui.Row(c.Key("missing-font-" + use.Family)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { fontWarning(c, use.summary()) })
			components.Button(c, "Select layers", components.ButtonSecondary).Label("Select layers using "+use.Family).Padding(0, 8).Height(24).OnClick(func() { s.selectNodes(use.NodeIDs) })
		})
	}
}

// selectNodes selects the visible layers with the given node ids.
func (s *session) selectNodes(ids []string) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var sel []string
	var walk func(e *pen.Expanded, prefix string)
	walk = func(e *pen.Expanded, prefix string) {
		path := prefix + e.Node.ID
		if want[e.Node.ID] && s.docNode(e) != nil {
			sel = append(sel, path)
		}
		for _, k := range e.Children {
			walk(k, path+"/")
		}
	}
	for _, r := range s.roots {
		walk(r, "")
	}
	s.sel = sel
}

// missingFontsLine marks a design row whose text uses fonts the machine lacks.
func (d *dashboard) missingFontsLine(c *ui.Context, design projects.Design) {
	families := missingFontFamilies(design.Fonts)
	if len(families) == 0 {
		return
	}
	label := "Missing fonts: " + strings.Join(families, ", ")
	if len(families) > 2 {
		label = fmt.Sprintf("Missing fonts: %s and %d more", strings.Join(families[:2], ", "), len(families)-2)
	}
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		components.Icon(c, lucide.TriangleAlert()).Size(13, 13).TextColor(c.Theme().Warning)
		components.Text(c, label).FontSize(12).TextColor(c.Theme().Warning).SingleLine()
	}).Tooltip("Not installed: " + strings.Join(families, ", "))
}
