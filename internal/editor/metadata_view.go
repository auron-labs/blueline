package editor

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// metadataSection edits the design's metadata, which agents can read: for
// example the route or URL the design matches.
func (a *editorApp) metadataSection() {
	s := a.cv
	add := func() {
		key := strings.TrimSpace(a.metadataKey)
		if key == "" {
			return
		}
		if err := s.WS.SetMetadata(key, a.metadataValue); err != nil {
			s.Status = err.Error()
			return
		}
		a.metadataKey, a.metadataValue, a.metadataAdding = "", "", false
	}
	o := sectionOptions{
		quiet: true,
		empty: func() bool { return len(s.Doc.Metadata()) == 0 && !a.metadataAdding },
		action: func() {
			components.IconButton(lucide.Plus(), "Add metadata", components.IconButtonCompact).Style(style.TextColor(appPalette().tertiary)).OnClick(func() {
				if strings.TrimSpace(a.metadataKey) != "" {
					add()
					return
				}
				// A fresh key field takes the focus when it is created.
				a.metadataAdding = true
				a.metadataFocus++
				collapsedSections["Metadata"] = false
			})
		},
	}
	sectionWith("Metadata", o, func() {
		// Keyed on the entries, which change when a field commits, so a field
		// keeps the focus while it is typed in.
		ui.DynamicOn(live(func() string {
			var b strings.Builder
			meta := s.Doc.Metadata()
			for _, k := range slices.Sorted(maps.Keys(meta)) {
				b.WriteString(k + "\x00" + meta[k] + "\x00")
			}
			return b.String()
		}), func(string) {
			meta := s.Doc.Metadata()
			for _, key := range slices.Sorted(maps.Keys(meta)) {
				ui.Row().Key("metadata-"+key).Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Start)).Children(func() {
					current := meta[key]
					a.catalogueField("metadata-value-"+key, key, func() string { return current }, false, commitOnChange, func(value string) error {
						return s.WS.SetMetadata(key, value)
					})
					components.IconButton(lucide.X(), "Remove "+key, components.IconButtonCompact).OnClick(func() {
						if err := s.WS.RemoveMetadata(key); err != nil {
							s.Status = err.Error()
						}
					})
				})
			}
		})
		ui.Row().Key("metadata-add").Style(style.Width(style.Fill), style.Gap(4), style.Align(style.Center)).Children(func() {
			ui.DynamicOn(live(func() int { return a.metadataFocus }), func(focus int) {
				newKey := bound(func() string { return a.metadataKey }, func(v string) { a.metadataKey = v })
				key := components.TextBox(newKey, components.TextBoxOptions{}).Label("Key").Placeholder("route").OnSubmit(add).Style(style.Width(88)).Key("metadata-new-key-" + strconv.Itoa(focus))
				if a.metadataAdding {
					key.AutoFocus()
				}
			})
			newValue := bound(func() string { return a.metadataValue }, func(v string) { a.metadataValue = v })
			components.TextBox(newValue, components.TextBoxOptions{}).Label("Value").Placeholder("/login").OnSubmit(add).Style(style.Grow(1), style.MinWidth(0)).Key("metadata-new-value")
			components.Icon(lucide.CornerDownLeft()).Style(style.Width(14), style.Height(14), style.TextColor(appPalette().tertiary))
		})
	})
}
