package editor

import (
	"maps"
	"slices"
	"strings"

	"github.com/auron-labs/mygo-framework/v2/onevra/components"
	"github.com/auron-labs/mygo-framework/v2/onevra/icons/lucide"
	"github.com/egoist/mygo/ui"
)

// metadataSection edits the design's metadata, which agents can read: for
// example the route or URL the design matches.
func (a *editorApp) metadataSection(c *ui.Context) {
	s := a.cv
	inspectorSection(c, "Metadata", func() {
		meta := s.Doc.Metadata()
		for _, key := range slices.Sorted(maps.Keys(meta)) {
			ui.Row(c.Key("metadata-" + key)).FillWidth().Gap(4).AlignItems(ui.Start).Children(func() {
				a.editCatalogueField(c, "metadata-value-"+key, key, meta[key], false, false, func(value string) error {
					return s.WS.SetMetadata(key, value)
				})
				components.IconButton(c, lucide.X(), "Remove "+key, components.IconButtonCompact).OnClick(func() {
					if err := s.WS.RemoveMetadata(key); err != nil {
						s.Status = err.Error()
					}
				})
			})
		}
		add := func() {
			key := strings.TrimSpace(a.metadataKey)
			if key == "" {
				return
			}
			if err := s.WS.SetMetadata(key, a.metadataValue); err != nil {
				s.Status = err.Error()
				return
			}
			a.metadataKey, a.metadataValue = "", ""
		}
		ui.Row(c.Key("metadata-add")).FillWidth().Gap(4).AlignItems(ui.End).Children(func() {
			components.TextBox(c.Key("metadata-new-key"), &a.metadataKey, components.TextBoxOptions{}).Label("Key").Placeholder("route").Width(0).Grow(1).MinWidth(0).OnSubmit(add)
			components.TextBox(c.Key("metadata-new-value"), &a.metadataValue, components.TextBoxOptions{}).Label("Value").Placeholder("/login").Width(0).Grow(2).MinWidth(0).OnSubmit(add)
			components.IconButton(c, lucide.Plus(), "Add metadata", components.IconButtonCompact).OnClick(add)
		})
	})
}
