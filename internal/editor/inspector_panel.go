package editor

// inspector_panel.go: the right panel: its tabs, the Properties tab and a
// script node's inputs.

import (
	"blueline/internal/ble"
	"maps"
	"strconv"
	"strings"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// inspectorPage is what the right panel shows: a tab, or the editor settings
// in place of Properties.
type inspectorPage struct {
	tab      string
	settings bool
}

func (a *editorApp) inspectorPage() inspectorPage {
	return inspectorPage{tab: a.rightTab(), settings: a.inspectorSettings}
}

func (a *editorApp) inspector() {
	p := palette
	a.pollImplementation()
	ui.Column().Style(style.Width(live(func() float32 { return inspectorSize.width(a.cv.sh.prefs.InspectorWidth) })), style.MinWidth(inspectorSize.min), style.Height(style.Fill), style.Background(p.panel), style.BorderWidth(1), style.BorderWidth(0, 0, 0, 1), style.BorderColor(p.border)).Children(func() {
		resizeHandle(a.cv.sh.prefs, "inspector-resize", "Resize inspector", inspectorSize, &a.cv.sh.prefs.InspectorWidth, false, &a.canvasWidth)
		a.inspectorTabBar()
		ui.DynamicOn(live(a.inspectorPage), func(page inspectorPage) {
			if page.tab == "Project" {
				a.projectPanel()
				return
			}
			if page.tab == "Design" {
				// Its groups are ruled off from one edge to the other.
				ui.ScrollView().Key("issues").Style(style.Grow(1), style.Width(style.Fill)).Children(a.designPanel)
				return
			}
			ui.ScrollView().Style(style.Grow(1), style.Width(style.Fill), style.Padding(16), style.Gap(12)).Children(func() {
				switch {
				case page.tab == "Implementation":
					a.implementationPanel()
				case page.settings:
					a.settingsSection()
				default:
					a.propertiesPanel()
				}
			})
		})
		a.inspectorFooter()
	})
}

// inspectorFooter holds the actions on the whole design, under every tab.
func (a *editorApp) inspectorFooter() {
	p := palette
	button := func(label string) ui.Element {
		return components.Button(label, components.ButtonOutline).Style(style.Grow(1), style.Height(28), style.Padding(0, 8))
	}
	ui.Row().Style(style.Width(style.Fill), style.NoShrink(true), style.Padding(8), style.Gap(4), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.border)).Children(func() {
		button("Export…").PopoverMenuButton(a.exportMenu)
		button("Import…").PopoverMenuButton(a.importMenu)
		button("Present").Tooltip("Present (F5)").OnClick(a.cv.startPresent)
		if inBrowser {
			return
		}
		components.IconButton(lucide.Ellipsis(), "More actions", components.IconButtonPlain).Style(style.Width(28), style.Height(28), style.TextColor(p.muted)).
			PopoverMenuButton(func(m *ui.Menu) {
				label := "Open project folder"
				if a.activeProject() == nil {
					label = "Open document folder"
				}
				m.Item(label).Disabled(a.projectFolder() == "").OnClick(act(a.openProjectFolder))
			})
	})
}

// inspectorTabBar switches the right panel's view. The Design tab shows how
// many errors the design has.
func (a *editorApp) inspectorTabBar() {
	p := palette
	errorCount := func() int { return a.checkedDesign().errors }
	bar := ui.Row().Style(style.Width(style.Fill), style.Padding(8, 4), style.Gap(2), style.Align(style.Center), style.BorderWidth(1), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.border))
	width := bar.Size()
	fits := func() bool {
		count := ""
		if n := errorCount(); n > 0 {
			count = strconv.Itoa(n)
		}
		// The bar's padding and gaps, and each tab's icon and padding.
		room := float32(8 + 2*2 + 3*26)
		if a.implementationTracked() {
			room += 2 + 26
		}
		return tabLabelsFit(width.Get().Width, room, "Properties", "Design", "Project", count)
	}
	bar.Children(func() {
		for _, tab := range inspectorTabs {
			chosen := func() bool { return a.rightTab() == tab.name }
			implementation := tab.name == "Implementation"
			iconOnly := func() bool { return implementation || !chosen() && !fits() }
			button := a.panelTab("inspector-tab-"+tab.name, tab.name, tab.icon, chosen, iconOnly, func() {
				if tab.name != "Design" {
					return
				}
				ui.Show(live(func() bool { return errorCount() > 0 }), func() {
					ui.Text(live(func() string { return strconv.Itoa(errorCount()) })).Style(style.FontSize(12), style.TextColor(p.danger))
				})
			})
			button.OnClick(func() {
				a.inspectorTab, a.inspectorSettings = tab.name, false
			})
			if implementation {
				button.Hidden(live(func() bool { return !a.implementationTracked() }))
			}
		}
	})
}

// propertiesKey is what the Properties tab is built around: the section or the
// layers selected, and their kinds. Edits to a layer leave it alone, so the
// fields keep the focus while it is edited; the fields follow the layer through
// bindings.
type propertiesKey struct{ section, layers, kinds string }

func (a *editorApp) propertiesKey() propertiesKey {
	s := a.cv
	if n := s.SelectedSection(); n != nil {
		return propertiesKey{section: n.ID}
	}
	var paths, kinds []string
	for _, e := range s.SelectionNodes() {
		// The header is built from what the layer is, not just its type.
		kind := e.Node.Type + strconv.FormatBool(e.Node.Reusable()) + strconv.FormatBool(e.Ref != nil)
		paths, kinds = append(paths, e.Path()), append(kinds, kind)
	}
	return propertiesKey{layers: strings.Join(paths, "\x00"), kinds: strings.Join(kinds, "\x00")}
}

// propertiesPanel is the properties of the selected layers, or of the design
// when nothing is selected.
func (a *editorApp) propertiesPanel() {
	s := a.cv
	ui.DynamicOn(live(a.propertiesKey), func(propertiesKey) {
		// Paint choices belong to the layer they were opened on.
		if sel := s.SelectionNodes(); len(sel) != 1 || sel[0].Path() != a.paint.path {
			a.paint = paintTarget{}
		}
		if n := s.SelectedSection(); n != nil {
			a.sectionInspector(n)
			return
		}
		a.layerMetaAdding = ""
		sel := s.SelectionNodes()
		if len(sel) == 0 {
			a.designSettings()
			return
		}
		// Sections end in a hairline and follow each other without a gap.
		ui.Column().Style(style.Width(style.Fill)).Children(func() {
			if len(sel) == 1 {
				a.nodeInspector(sel[0])
			} else {
				a.multiInspector(sel)
			}
			a.exportSection()
		})
	})
}

// settingsSection holds the app-level editor preferences (stored in
// prefs.json, not in the document).
func (a *editorApp) settingsSection() {
	p := palette
	labelled := func(label string, field func()) {
		ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			components.Text(label).Style(style.FontSize(12), style.TextColor(p.muted))
			field()
		})
	}
	hideStepper := components.NumberInputOptions{HideStepper: true}
	ui.Column().Style(style.Width(style.Fill), style.Gap(16)).Children(func() {
		components.Text("Editor settings").Style(style.FontSize(12), style.TextColor(p.muted))
		labelled("Nudge (px)", func() {
			components.NumberInput(pref(a.cv.sh.prefs, &a.cv.sh.prefs.NudgeSmall), 0.1, 100, 0.5, hideStepper).Style(style.Width(style.Fill), style.Height(30), style.Background(p.raised), style.FontSize(14)).Label("Nudge (px)")
		})
		labelled("Shift-nudge (px)", func() {
			components.NumberInput(pref(a.cv.sh.prefs, &a.cv.sh.prefs.NudgeBig), 1, 200, 1, hideStepper).Style(style.Width(style.Fill), style.Height(30), style.Background(p.raised), style.FontSize(14)).Label("Shift-nudge (px)")
		})
		ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			components.Checkbox(pref(a.cv.sh.prefs, &a.cv.sh.prefs.WheelZoom), "Scroll to zoom").Style(style.FontSize(14))
			components.Checkbox(pref(a.cv.sh.prefs, &a.cv.sh.prefs.InvertWheel), "Invert zoom direction").Style(style.FontSize(14))
			components.Checkbox(pref(a.cv.sh.prefs, &a.cv.sh.prefs.SnapPixel), "Snap to pixel").Style(style.FontSize(14))
			components.Checkbox(pref(a.cv.sh.prefs, &a.cv.sh.prefs.PixelGrid), "Pixel grid (⌘')").Style(style.FontSize(14)) //nolint:gocritic // names the macOS default key on every platform and does not follow rebinding
			components.Checkbox(pref(a.cv.sh.prefs, &a.cv.sh.prefs.ReduceMotion), "Reduce motion").Style(style.FontSize(14))
		})
		labelled("Appearance", func() {
			appearance := bound(func() string { return a.cv.sh.prefs.Appearance }, a.cv.sh.prefs.setAppearance)
			ui.Select(appearance, []string{"system", "light", "dark"}).Style(style.Width(style.Fill), style.Height(30), style.Background(p.bg)).Label("Appearance")
		})
	})
}

// scriptSignature is what a script node's input fields are built from: the
// script's error and the names and types of its inputs.
func (a *editorApp) scriptSignature(e *ble.Expanded) string {
	if e == nil {
		return ""
	}
	r := a.cv.Doc.RunScript(e.Node, a.cv.Measurer())
	var sig strings.Builder
	if r.Err != nil {
		sig.WriteString(r.Err.Error())
	}
	for _, in := range r.Inputs {
		sig.WriteString("\x00" + in.Name + "\x00" + in.Type + "\x00" + in.Desc)
	}
	return sig.String()
}

// scriptInputs is the fields of a script node's inputs, and the error that
// stops it.
func (a *editorApp) scriptInputs(cur func() *ble.Expanded) {
	s := a.cv
	r := s.Doc.RunScript(cur().Node, s.Measurer())
	if r.Err != nil {
		components.Text("Error: " + r.Err.Error())
	}
	for _, in := range r.Inputs {
		value := func() any {
			if e := cur(); e != nil {
				raw, _ := e.Node.Get("inputs")
				if values, ok := raw.(map[string]any); ok {
					if x, ok := values[in.Name]; ok {
						return x
					}
				}
			}
			return in.Def
		}
		setInput := func(x any) {
			e := cur()
			if e == nil {
				return
			}
			s.showError(s.WS.EditSimple("Set input", func(_ *ble.Document) {
				mm := map[string]any{}
				raw, _ := e.Node.Get("inputs")
				m, _ := raw.(map[string]any)
				maps.Copy(mm, m)
				mm[in.Name] = x
				e.Writable().Set("inputs", mm)
			}))
		}
		switch in.Type {
		case "number":
			ui.NumberInput(bound(func() float64 { f, _ := value().(float64); return f }, func(v float64) { setInput(v) }), -1e9, 1e9, 1).Key("si-" + in.Name)
		case "boolean":
			ui.Checkbox(bound(func() bool { b, _ := value().(bool); return b }, func(v bool) { setInput(v) }), in.Name).Key("si-" + in.Name)
		default:
			ui.TextInput(bound(func() string { str, _ := value().(string); return str }, func(v string) { setInput(v) })).Placeholder(in.Name).Key("si-" + in.Name)
		}
		if in.Desc != "" {
			components.Text(in.Name + " — " + in.Desc)
		}
	}
}
