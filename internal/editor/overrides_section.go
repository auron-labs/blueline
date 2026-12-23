package editor

// overrides_section.go: the Properties panel's list of what an instance changes
// inside its component.

import (
	"blueline/internal/ble"
	"blueline/internal/textfmt"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// instanceOverride is what an instance changes on one layer of its component.
type instanceOverride struct{ path, name, value string }

// instanceOverrides lists the overrides of an instance in the order of the
// component's layers, followed by any whose layer is gone.
func instanceOverrides(d *ble.Document, ref *ble.Node) []instanceOverride {
	raw, _ := ref.Get("descendants")
	specs, _ := raw.(map[string]any)
	if len(specs) == 0 {
		return nil
	}
	// A missing component has no layers to name; its overrides are listed by path.
	layers, _ := d.InstanceDescendants(ref)
	out := make([]instanceOverride, 0, len(specs))
	listed := map[string]bool{}
	add := func(path, name string) {
		spec, ok := specs[path].(map[string]any)
		if !ok || listed[path] {
			return
		}
		listed[path] = true
		if name == "" {
			name = path
		}
		out = append(out, instanceOverride{path: path, name: name, value: overrideSummary(spec)})
	}
	for _, layer := range layers {
		add(layer.Path, layer.Name)
	}
	for _, path := range slices.Sorted(maps.Keys(specs)) {
		add(path, "")
	}
	return out
}

// overrideSummary says in a few words what one layer's override changes.
func overrideSummary(spec map[string]any) string {
	if children, ok := spec["children"].([]any); ok {
		return fmt.Sprintf("%d %s in the slot", len(children), textfmt.Plural(len(children), "layer", "layers"))
	}
	if _, ok := spec["type"]; ok {
		return "Replaced"
	}
	names := make([]string, 0, len(spec))
	for _, key := range slices.Sorted(maps.Keys(spec)) {
		if key == "enabled" {
			if spec[key] == false {
				names = append(names, "Hidden")
			} else {
				names = append(names, "Shown")
			}
			continue
		}
		if data, ok := spec[key].(map[string]any); ok && key == "blueline" {
			switch _, linked := data["link"]; {
			case linked:
				names = append(names, "Link")
				continue
			case len(data) == 0:
				names = append(names, "No link")
				continue
			}
		}
		name := ble.PropertyLabel(key)
		if name == key {
			name = optionName(key)
		}
		if len(spec) == 1 {
			switch v := spec[key].(type) {
			case string:
				if key == "content" {
					return v
				}
				if token, bound := ble.VarName(v); bound {
					v = tokenName(token)
				}
				return name + " " + v
			case float64:
				return name + " " + formatNumber(v)
			}
		}
		names = append(names, name)
	}
	return strings.Join(names, ", ")
}

// overridesSection lists an instance's overrides, each with a way back to the
// component's value.
func (a *editorApp) overridesSection(e *ble.Expanded) {
	s := a.cv
	instance := func() *ble.Node {
		if ref, path := a.fresh(e).InstanceOwner(); path == "" {
			return ref
		}
		return nil
	}
	list := func() []instanceOverride {
		if ref := instance(); ref != nil {
			return instanceOverrides(s.Doc, ref)
		}
		return nil
	}
	reset := func(paths ...string) {
		ref := instance()
		if ref == nil {
			return
		}
		a.showError(s.WS.EditSimple("Reset override", func(d *ble.Document) {
			for _, path := range paths {
				d.ClearOverride(ref, path)
			}
		}))
	}
	ui.DynamicOn(live(func() string { return fmt.Sprint(list()) }), func(string) {
		overrides := list()
		if len(overrides) == 0 {
			return
		}
		p := appPalette()
		sectionWith("Overrides", sectionOptions{summary: strconv.Itoa(len(overrides)), list: true, quiet: true}, func() {
			paths := make([]string, len(overrides))
			for i, o := range overrides {
				paths[i] = o.path
				ui.Row().Key("override-"+o.path).Style(style.Width(style.Fill), style.Height(28), style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Text(o.name).Style(style.FontSize(13), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					components.Text(o.value).Tooltip(o.value).Style(style.FontSize(12), style.TextColor(p.muted), style.MaxWidth(150), style.MinWidth(0), style.SingleLine(true))
					components.IconButton(lucide.Undo2(), "Reset "+o.name, components.IconButtonCompact).Style(style.TextColor(p.muted)).OnClick(func() { reset(o.path) })
				})
			}
			components.Button("Reset all overrides", components.ButtonGhost).Style(style.Align(style.Start), style.Height(24), style.Padding(0), style.FontSize(12), style.TextColor(p.muted)).OnClick(func() { reset(paths...) })
		})
	})
}
