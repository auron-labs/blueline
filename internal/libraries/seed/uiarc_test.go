package seed

import "encoding/json"

// uiarcContract mirrors the semantic tokens of UIArc's foundation stylesheet
// (compact density, neutral accent). Its oklch values are written as the
// nearest sRGB hex; the subtle tones are each tone mixed into the surface
// at 10% (light) and 12% (dark), as UIArc's badge does.
var uiarcContract = []contractToken{
	colorToken("background", "Page background", "#FFFFFF", "#141414"),
	colorToken("surface", "Card, field and control surface", "#FFFFFF", "#191919"),
	colorToken("surface-raised", "Dialog and menu surface", "#FFFFFF", "#1F1F1F"),
	colorToken("surface-muted", "Subdued surface and hover fill", "#F8F8F8", "#242424"),
	colorToken("foreground", "Default text and primary action colour", "#0B0B0B", "#F2F2F2"),
	colorToken("text-secondary", "Secondary text", "#585858", "#B4B4B4"),
	colorToken("text-muted", "Placeholder and hint text", "#7D7D7D", "#8C8C8C"),
	colorToken("border", "Borders and dividers", "#E9E9E9", "#2B2B2B"),
	colorToken("border-strong", "Form control borders", "#C4C4C4", "#484848"),
	colorToken("accent-strong", "Selected tab text", "#1F1F1F", "#E1E1E1"),
	colorToken("control-on", "Checked checkbox and switch track", "#1D1D1D", "#E8E8E8"),
	colorToken("control-glyph", "Check mark on a checked control", "#FFFFFF", "#141414"),
	colorToken("control-track", "Unchecked switch track", "#DCDCDC", "#353535"),
	colorToken("control-thumb", "Switch thumb when off", "#FFFFFF", "#F5F5F5"),
	colorToken("control-thumb-on", "Switch thumb when on", "#FFFFFF", "#141414"),
	colorToken("success", "Success status colour", "#00774D", "#55D69F"),
	colorToken("warning", "Warning status colour", "#9F6202", "#F2BD68"),
	colorToken("danger", "Danger status colour", "#BB2C54", "#F0738F"),
	colorToken("info", "Info status colour", "#136D9E", "#7CC4F0"),
	colorToken("success-subtle", "Success tint on a surface", "#E8F1EC", "#222C27"),
	colorToken("warning-subtle", "Warning tint on a surface", "#F6EFE8", "#2F2A23"),
	colorToken("danger-subtle", "Danger tint on a surface", "#FBEBED", "#302325"),
	colorToken("info-subtle", "Info tint on a surface", "#E8F0F6", "#242A2F"),
	{"radius-control", "number", "Corner radius of buttons, fields and tab lists", json.Number("14"), nil},
	{"radius-panel", "number", "Corner radius of cards and toasts", json.Number("20"), nil},
	{"radius-surface", "number", "Corner radius of dialogs", json.Number("24"), nil},
	{"font-body", "string", "Interface font family", "Inter", nil},
}

func body(id, content string, size int, weight, fill string) obj {
	return text("font-body", id, content, size, weight, fill)
}

var floatingShadow = obj{"type": "shadow", "shadowType": "outer", "offset": obj{"x": 0, "y": 20}, "blur": 48, "color": "#0000001B"}

// outlined strokes a frame inside its bounds with a one point border.
func outlined(props obj, stroke string) obj {
	props["stroke"], props["strokeWidth"], props["strokeAlignment"] = tok(stroke), 1, "inner"
	return props
}

func uiarcButtons() []obj {
	type variant struct{ id, name, fill, text, stroke string }
	variants := []variant{
		{"primary", "Primary", "foreground", "background", "foreground"},
		{"secondary", "Secondary", "surface", "foreground", "border"},
		{"ghost", "Ghost", "", "text-secondary", ""},
		{"danger", "Danger", "surface", "danger", "border"},
	}
	type size struct {
		id, name     string
		height, hpad int
	}
	sizes := []size{{"sm", "Small", 32, 12}, {"md", "Medium", 40, 16}, {"lg", "Large", 44, 18}}
	out := make([]obj, 0, len(variants)*len(sizes))
	for row, v := range variants {
		for col, s := range sizes {
			id := "button-" + v.id + "-" + s.id
			props := obj{
				"layout": "horizontal", "alignItems": "center", "justifyContent": "center",
				"gap": 8, "height": s.height, "padding": []int{0, s.hpad},
				"cornerRadius": tok("radius-control"),
			}
			if v.fill != "" {
				props["fill"] = tok(v.fill)
			}
			if v.stroke != "" {
				outlined(props, v.stroke)
			}
			out = append(out, component(id, "Button/"+v.name+"/"+s.name, col*140, row*60, props,
				body(id+"-label", "Button", 13, "500", v.text)))
		}
	}
	return out
}

func uiarcInputs() []obj {
	field := func(id, name string, y int, stroke, textFill string) obj {
		return component(id, name, 0, y, outlined(obj{
			"layout": "horizontal", "alignItems": "center", "width": 240, "height": 40,
			"padding": []int{0, 12}, "cornerRadius": tok("radius-control"), "fill": tok("surface"),
		}, stroke), body(id+"-text", "Email", 14, "400", textFill))
	}
	return []obj{
		field("input", "Input", 280, "border-strong", "text-muted"),
		field("input-focused", "Input/Focused", 340, "foreground", "foreground"),
		field("input-error", "Input/Error", 400, "danger", "foreground"),
	}
}

func uiarcCard() obj {
	return component("card", "Card", 0, 480, outlined(obj{
		"layout": "vertical", "width": 360, "gap": 18, "padding": 18,
		"cornerRadius": tok("radius-panel"), "fill": tok("surface"),
	}, "border"),
		frame("card-header", "Header", obj{"layout": "vertical", "gap": 8, "width": "fill_container"},
			body("card-title", "Card title", 17, "500", "foreground"),
			body("card-description", "Card description", 13, "400", "text-secondary")),
		frame("card-content", "Content", obj{"layout": "vertical", "gap": 12, "width": "fill_container", "slot": []any{"input", "checkbox-unchecked", "switch-off"}}),
		frame("card-footer", "Footer", obj{"layout": "horizontal", "gap": 12, "width": "fill_container", "slot": []any{"button-primary-md", "button-secondary-md"}}),
	)
}

func uiarcBadges() []obj {
	type tone struct{ id, name, fill, text string }
	tones := []tone{
		{"neutral", "Neutral", "surface-muted", "text-secondary"},
		{"success", "Success", "success-subtle", "success"},
		{"warning", "Warning", "warning-subtle", "warning"},
		{"danger", "Danger", "danger-subtle", "danger"},
		{"info", "Info", "info-subtle", "info"},
	}
	out := make([]obj, 0, len(tones))
	for i, t := range tones {
		id := "badge-" + t.id
		out = append(out, component(id, "Badge/"+t.name, 420+i*100, 280, obj{
			"layout": "horizontal", "alignItems": "center", "justifyContent": "center",
			"height": 24, "padding": []int{0, 10}, "cornerRadius": 6, "fill": tok(t.fill),
		}, body(id+"-label", "Badge", 12, "500", t.text)))
	}
	return out
}

func uiarcCheckboxes() []obj {
	box := func(id, name string, x int, checked bool) obj {
		props := obj{
			"layout": "horizontal", "alignItems": "center", "justifyContent": "center",
			"width": 18, "height": 18, "cornerRadius": 5,
		}
		var kids []obj
		if checked {
			props["fill"] = tok("control-on")
			outlined(props, "control-on")
			kids = append(kids, icon(id+"-icon", "check", 12, "control-glyph"))
		} else {
			props["fill"] = tok("surface")
			outlined(props, "border-strong")
		}
		return component(id, name, x, 340, props, kids...)
	}
	return []obj{box("checkbox-unchecked", "Checkbox/Unchecked", 420, false), box("checkbox-checked", "Checkbox/Checked", 460, true)}
}

func uiarcSwitches() []obj {
	toggle := func(id, name string, x int, on bool) obj {
		track, thumb, justify := "control-track", "control-thumb", "start"
		if on {
			track, thumb, justify = "control-on", "control-thumb-on", "end"
		}
		return component(id, name, x, 340, obj{
			"layout": "horizontal", "alignItems": "center", "justifyContent": justify,
			"width": 42, "height": 24, "padding": 3, "cornerRadius": pill, "fill": tok(track),
		}, obj{"id": id + "-thumb", "type": "ellipse", "width": 18, "height": 18, "fill": tok(thumb)})
	}
	return []obj{toggle("switch-off", "Switch/Off", 520, false), toggle("switch-on", "Switch/On", 580, true)}
}

func uiarcTabs() []obj {
	trigger := func(id, name string, x int, active bool) obj {
		props := obj{
			"layout": "horizontal", "alignItems": "center", "justifyContent": "center",
			"width": 88, "height": 32, "padding": []int{0, 12}, "cornerRadius": 10,
		}
		textFill := "text-muted"
		if active {
			props["fill"], props["effect"], textFill = tok("surface"), smallShadow, "accent-strong"
			outlined(props, "border")
		}
		return component(id, name, x, 400, props, body(id+"-label", "Tab", 13, "500", textFill))
	}
	list := frame("tabs-list", "List", outlined(obj{
		"layout": "horizontal", "alignItems": "center", "gap": 4, "padding": 4,
		"cornerRadius": tok("radius-control"), "fill": tok("surface-muted"),
	}, "border"),
		instance("tabs-trigger-1", "tabs-trigger-active", obj{}),
		instance("tabs-trigger-2", "tabs-trigger-inactive", obj{}),
	)
	root := component("tabs", "Tabs", 420, 470, obj{"layout": "vertical", "gap": 16, "width": 400},
		list,
		frame("tabs-content", "Content", obj{"layout": "vertical", "gap": 8, "width": "fill_container", "slot": []any{}}),
	)
	return []obj{trigger("tabs-trigger-active", "Tabs/Trigger/Active", 420, true), trigger("tabs-trigger-inactive", "Tabs/Trigger/Inactive", 520, false), root}
}

func uiarcDialog() obj {
	closeButton := frame("dialog-close", "Close", outlined(obj{
		"layout": "horizontal", "alignItems": "center", "justifyContent": "center",
		"width": 32, "height": 32, "cornerRadius": tok("radius-control"), "fill": tok("surface-muted"),
	}, "border"), icon("dialog-close-icon", "x", 16, "text-secondary"))
	return component("dialog", "Dialog", 420, 640, outlined(obj{
		"layout": "vertical", "width": 440, "cornerRadius": tok("radius-surface"),
		"fill": tok("surface-raised"), "effect": floatingShadow,
	}, "border"),
		frame("dialog-header", "Header", obj{"layout": "horizontal", "alignItems": "start", "gap": 20, "padding": 20, "width": "fill_container"},
			frame("dialog-heading", "Heading", obj{"layout": "vertical", "gap": 8, "width": "fill_container"},
				body("dialog-title", "Dialog title", 17, "500", "foreground"),
				body("dialog-description", "Dialog description", 13, "400", "text-secondary")),
			closeButton),
		frame("dialog-divider", "Divider", obj{"width": "fill_container", "height": 1, "fill": tok("border")}),
		frame("dialog-content", "Content", obj{"layout": "vertical", "gap": 12, "padding": 20, "width": "fill_container", "slot": []any{"input", "checkbox-unchecked"}}),
		frame("dialog-footer", "Footer", obj{"layout": "horizontal", "gap": 12, "justifyContent": "end", "padding": []int{0, 20, 20, 20}, "width": "fill_container", "slot": []any{"button-secondary-md", "button-primary-md"}}),
	)
}

func uiarcToast() obj {
	badge := frame("toast-icon", "Icon", outlined(obj{
		"layout": "horizontal", "alignItems": "center", "justifyContent": "center",
		"width": 30, "height": 30, "cornerRadius": pill, "fill": tok("success-subtle"),
	}, "success"), icon("toast-icon-glyph", "check", 16, "success"))
	return component("toast", "Toast", 420, 580, outlined(obj{
		"layout": "horizontal", "alignItems": "start", "gap": 12, "padding": []int{14, 14, 14, 16},
		"width": 416, "cornerRadius": tok("radius-panel"), "fill": tok("surface"), "effect": floatingShadow,
	}, "border"),
		badge,
		frame("toast-copy", "Copy", obj{"layout": "vertical", "gap": 2, "padding": []int{5, 0, 0, 0}, "width": "fill_container"},
			body("toast-title", "Toast title", 13, "500", "foreground"),
			body("toast-description", "Toast description", 13, "400", "text-secondary")),
		icon("toast-close", "x", 16, "text-muted"),
	)
}

func uiarcParts() []obj {
	all := make([]obj, 0, 32)
	all = append(all, uiarcButtons()...)
	all = append(all, uiarcInputs()...)
	all = append(all, uiarcCard())
	all = append(all, uiarcBadges()...)
	all = append(all, uiarcCheckboxes()...)
	all = append(all, uiarcSwitches()...)
	all = append(all, uiarcTabs()...)
	all = append(all, uiarcToast())
	all = append(all, uiarcDialog())
	return all
}
