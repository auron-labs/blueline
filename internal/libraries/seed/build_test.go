package seed

// build_test.go generates the starter library documents. Each committed
// *.lib.ble is build's output (see seed_test.go, which fails when they differ
// and rewrites the files with -update).

import (
	"blueline/internal/ble"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
)

type obj = map[string]any

// contractToken is one token of a starter's contract with its light and
// dark defaults. Numbers and strings do not vary by mode.
type contractToken struct {
	name, vtype, description string
	light, dark              any
}

func colorToken(name, description, light, dark string) contractToken {
	return contractToken{name, "color", description, light, dark}
}

// shadcnContract mirrors the CSS variables of shadcn/ui's neutral theme.
var shadcnContract = []contractToken{
	colorToken("background", "Page and control background", "#FFFFFF", "#0A0A0A"),
	colorToken("foreground", "Default text colour", "#0A0A0A", "#FAFAFA"),
	colorToken("card", "Card and dialog surface", "#FFFFFF", "#171717"),
	colorToken("card-foreground", "Text on a card", "#0A0A0A", "#FAFAFA"),
	colorToken("primary", "Brand and action colour", "#171717", "#E5E5E5"),
	colorToken("primary-foreground", "Text on the primary colour", "#FAFAFA", "#171717"),
	colorToken("secondary", "Secondary action surface", "#F5F5F5", "#262626"),
	colorToken("secondary-foreground", "Text on the secondary colour", "#171717", "#FAFAFA"),
	colorToken("muted", "Subdued surface", "#F5F5F5", "#262626"),
	colorToken("muted-foreground", "Subdued text", "#737373", "#A1A1A1"),
	colorToken("accent", "Hover and selection surface", "#F5F5F5", "#262626"),
	colorToken("accent-foreground", "Text on the accent colour", "#171717", "#FAFAFA"),
	colorToken("destructive", "Destructive action colour", "#DC2626", "#B91C1C"),
	colorToken("destructive-foreground", "Text on the destructive colour", "#FAFAFA", "#FAFAFA"),
	colorToken("border", "Borders and dividers", "#E5E5E5", "#2E2E2E"),
	colorToken("input", "Form control borders and tracks", "#E5E5E5", "#3A3A3A"),
	colorToken("ring", "Focus ring", "#A3A3A3", "#737373"),
	{"radius", "number", "Corner radius of controls and cards", json.Number("8"), nil},
	{"font-sans", "string", "Interface font family", "Inter", nil},
}

func tok(name string) string { return "$" + name }

func variables(tokens []contractToken) obj {
	out := obj{}
	for _, t := range tokens {
		v := obj{"type": t.vtype, "value": t.light}
		if t.dark != nil {
			v["value"] = []any{
				obj{"value": t.light, "theme": obj{"mode": "Light"}},
				obj{"value": t.dark, "theme": obj{"mode": "Dark"}},
			}
		}
		out[t.name] = v
	}
	return out
}

func contract(tokens []contractToken) []any {
	out := make([]any, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, obj{"name": t.name, "type": t.vtype, "description": t.description})
	}
	return out
}

func with(base obj, more obj) obj {
	out := obj{}
	maps.Copy(out, base)
	maps.Copy(out, more)
	return out
}

// component is a reusable frame; x and y place it on the library's canvas.
func component(id, name string, x, y int, props obj, children ...obj) obj {
	n := with(obj{"id": id, "type": "frame", "name": name, "reusable": true, "x": x, "y": y}, props)
	return withChildren(n, children)
}

func frame(id, name string, props obj, children ...obj) obj {
	return withChildren(with(obj{"id": id, "type": "frame", "name": name}, props), children)
}

func withChildren(n obj, children []obj) obj {
	kids := make([]any, 0, len(children))
	for _, c := range children {
		kids = append(kids, c)
	}
	n["children"] = kids
	return n
}

func label(id, content string, size int, weight, fill string) obj {
	return text("font-sans", id, content, size, weight, fill)
}

// text is a label set in the contract's font token.
func text(font, id, content string, size int, weight, fill string) obj {
	return obj{
		"id": id, "type": "text", "content": content, "fontFamily": tok(font),
		"fontSize": size, "fontWeight": weight, "fill": tok(fill),
	}
}

func instance(id, ref string, props obj) obj {
	return with(obj{"id": id, "type": "ref", "ref": ref}, props)
}

func icon(id, name string, size int, fill string) obj {
	return obj{"id": id, "type": "icon", "icon": name, "library": "lucide", "width": size, "height": size, "fill": tok(fill)}
}

var smallShadow = obj{"type": "shadow", "shadowType": "outer", "offset": obj{"x": 0, "y": 1}, "blur": 2, "color": "#0000000D"}

const pill = 9999

func buttons() []obj {
	type variant struct{ id, name, fill, text, stroke string }
	variants := []variant{
		{"default", "Default", "primary", "primary-foreground", ""},
		{"secondary", "Secondary", "secondary", "secondary-foreground", ""},
		{"outline", "Outline", "background", "foreground", "border"},
		{"ghost", "Ghost", "", "foreground", ""},
		{"destructive", "Destructive", "destructive", "destructive-foreground", ""},
	}
	type size struct {
		id, name     string
		height, hpad int
		gap          int
	}
	sizes := []size{{"sm", "Small", 32, 12, 6}, {"md", "Default", 36, 16, 8}, {"lg", "Large", 40, 24, 8}}
	out := make([]obj, 0, len(sizes)*len(variants))
	for row, v := range variants {
		x := 0
		for _, s := range sizes {
			id := "button-" + v.id + "-" + s.id
			props := obj{
				"layout": "horizontal", "alignItems": "center", "justifyContent": "center",
				"gap": s.gap, "height": s.height, "padding": []int{0, s.hpad},
				"cornerRadius": tok("radius"),
			}
			if v.fill != "" {
				props["fill"] = tok(v.fill)
			}
			if v.stroke != "" {
				props["stroke"], props["strokeWidth"], props["strokeAlignment"] = tok(v.stroke), 1, "inner"
				props["effect"] = smallShadow
			}
			out = append(out, component(id, "Button/"+v.name+"/"+s.name, x, row*60, props,
				label(id+"-label", "Button", 14, "500", v.text)))
			x += 140
		}
	}
	return out
}

func inputs() []obj {
	field := func(id, name string, y int, stroke string) obj {
		return component(id, name, 0, y, obj{
			"layout": "horizontal", "alignItems": "center", "width": 240, "height": 36,
			"padding": []int{0, 12}, "cornerRadius": tok("radius"), "fill": tok("background"),
			"stroke": tok(stroke), "strokeWidth": 1, "strokeAlignment": "inner", "effect": smallShadow,
		}, label(id+"-text", "Email", 14, "400", "muted-foreground"))
	}
	return []obj{field("input", "Input", 340, "input"), field("input-focused", "Input/Focused", 400, "ring")}
}

func card() obj {
	return component("card", "Card", 0, 480, obj{
		"layout": "vertical", "width": 360, "gap": 24, "padding": []int{24, 0},
		"cornerRadius": tok("radius"), "fill": tok("card"), "stroke": tok("border"),
		"strokeWidth": 1, "strokeAlignment": "inner", "effect": smallShadow,
	},
		frame("card-header", "Header", obj{"layout": "vertical", "gap": 6, "padding": []int{0, 24}, "width": "fill_container"},
			label("card-title", "Card title", 16, "600", "card-foreground"),
			label("card-description", "Card description", 14, "400", "muted-foreground")),
		frame("card-content", "Content", obj{"layout": "vertical", "gap": 16, "padding": []int{0, 24}, "width": "fill_container", "slot": []any{"input", "checkbox-unchecked", "switch-off"}}),
		frame("card-footer", "Footer", obj{"layout": "vertical", "gap": 8, "padding": []int{0, 24}, "width": "fill_container", "slot": []any{"button-default-md", "button-outline-md"}}),
	)
}

func badges() []obj {
	type variant struct{ id, name, fill, text, stroke string }
	variants := []variant{
		{"default", "Default", "primary", "primary-foreground", ""},
		{"secondary", "Secondary", "secondary", "secondary-foreground", ""},
		{"outline", "Outline", "", "foreground", "border"},
		{"destructive", "Destructive", "destructive", "destructive-foreground", ""},
	}
	out := make([]obj, 0, len(variants))
	for i, v := range variants {
		id := "badge-" + v.id
		props := obj{
			"layout": "horizontal", "alignItems": "center", "justifyContent": "center",
			"padding": []int{2, 10}, "cornerRadius": pill,
		}
		if v.fill != "" {
			props["fill"] = tok(v.fill)
		}
		if v.stroke != "" {
			props["stroke"], props["strokeWidth"], props["strokeAlignment"] = tok(v.stroke), 1, "inner"
		}
		out = append(out, component(id, "Badge/"+v.name, 420+i*100, 340, props, label(id+"-label", "Badge", 12, "600", v.text)))
	}
	return out
}

func checkboxes() []obj {
	box := func(id, name string, x int, checked bool) obj {
		props := obj{
			"layout": "horizontal", "alignItems": "center", "justifyContent": "center",
			"width": 16, "height": 16, "cornerRadius": 4, "stroke": tok("input"),
			"strokeWidth": 1, "strokeAlignment": "inner", "effect": smallShadow,
		}
		var kids []obj
		if checked {
			props["fill"], props["stroke"] = tok("primary"), tok("primary")
			kids = append(kids, icon(id+"-icon", "check", 12, "primary-foreground"))
		} else {
			props["fill"] = tok("background")
		}
		return component(id, name, x, 400, props, kids...)
	}
	return []obj{box("checkbox-unchecked", "Checkbox/Unchecked", 420, false), box("checkbox-checked", "Checkbox/Checked", 460, true)}
}

func switches() []obj {
	toggle := func(id, name string, x int, on bool) obj {
		track, thumb, justify := "input", "background", "start"
		if on {
			track, thumb, justify = "primary", "primary-foreground", "end"
		}
		return component(id, name, x, 400, obj{
			"layout": "horizontal", "alignItems": "center", "justifyContent": justify,
			"width": 36, "height": 20, "padding": 2, "cornerRadius": pill, "fill": tok(track),
		}, obj{"id": id + "-thumb", "type": "ellipse", "width": 16, "height": 16, "fill": tok(thumb)})
	}
	return []obj{toggle("switch-off", "Switch/Off", 520, false), toggle("switch-on", "Switch/On", 570, true)}
}

func tabs() []obj {
	trigger := func(id, name string, x int, active bool) obj {
		props := obj{
			"layout": "horizontal", "alignItems": "center", "justifyContent": "center",
			"padding": []int{0, 12}, "height": 28, "cornerRadius": tok("radius"),
		}
		text := "muted-foreground"
		if active {
			props["fill"], props["effect"], text = tok("background"), smallShadow, "foreground"
		}
		return component(id, name, x, 460, props, label(id+"-label", "Tab", 14, "500", text))
	}
	list := frame("tabs-list", "List", obj{
		"layout": "horizontal", "alignItems": "center", "gap": 2, "padding": 3, "height": 36,
		"cornerRadius": tok("radius"), "fill": tok("muted"),
	},
		instance("tabs-trigger-1", "tabs-trigger-active", obj{}),
		instance("tabs-trigger-2", "tabs-trigger-inactive", obj{}),
	)
	root := component("tabs", "Tabs", 420, 540, obj{"layout": "vertical", "gap": 8, "width": 400},
		list,
		frame("tabs-content", "Content", obj{"layout": "vertical", "gap": 8, "width": "fill_container", "slot": []any{}}),
	)
	return []obj{trigger("tabs-trigger-active", "Tabs/Trigger/Active", 420, true), trigger("tabs-trigger-inactive", "Tabs/Trigger/Inactive", 520, false), root}
}

func dialog() obj {
	return component("dialog", "Dialog", 400, 720, obj{
		"layout": "vertical", "width": 480, "gap": 16, "padding": 24, "cornerRadius": tok("radius"),
		"fill": tok("background"), "stroke": tok("border"), "strokeWidth": 1, "strokeAlignment": "inner",
		"effect": obj{"type": "shadow", "shadowType": "outer", "offset": obj{"x": 0, "y": 10}, "blur": 24, "color": "#00000026"},
	},
		frame("dialog-header", "Header", obj{"layout": "horizontal", "alignItems": "start", "justifyContent": "space_between", "width": "fill_container"},
			frame("dialog-heading", "Heading", obj{"layout": "vertical", "gap": 6, "width": "fill_container"},
				label("dialog-title", "Dialog title", 18, "600", "foreground"),
				label("dialog-description", "Dialog description", 14, "400", "muted-foreground")),
			icon("dialog-close", "x", 16, "muted-foreground")),
		frame("dialog-content", "Content", obj{"layout": "vertical", "gap": 16, "width": "fill_container", "slot": []any{"input", "checkbox-unchecked"}}),
		frame("dialog-footer", "Footer", obj{"layout": "horizontal", "gap": 8, "justifyContent": "end", "width": "fill_container", "slot": []any{"button-outline-md", "button-default-md"}}),
	)
}

func shadcnParts() []obj {
	all := make([]obj, 0, 32)
	all = append(all, buttons()...)
	all = append(all, inputs()...)
	all = append(all, card())
	all = append(all, badges()...)
	all = append(all, checkboxes()...)
	all = append(all, switches()...)
	all = append(all, tabs()...)
	all = append(all, dialog())
	return all
}

// generator is what a starter's document is built from.
type generator struct {
	tokens []contractToken
	parts  func() []obj
}

var generators = map[string]generator{
	Shadcn.Key: {shadcnContract, shadcnParts},
	UIArc.Key:  {uiarcContract, uiarcParts},
}

// build is the starter library: sealed at revision 1 with its content hash.
func build(s Starter) (*ble.Document, error) {
	g := generators[s.Key]
	parts := g.parts()
	kids := make([]any, 0, len(parts))
	for _, c := range parts {
		kids = append(kids, c)
	}
	raw, err := json.Marshal(obj{
		"version": ble.FormatVersion,
		"themes":  obj{"mode": []string{"Light", "Dark"}},
		"blueline": obj{
			"schemaVersion": 1,
			"designSystem":  obj{"title": s.Name},
			"componentLibrary": obj{
				"id": s.ID, "name": s.Name, "description": s.Description,
				"contract": contract(g.tokens),
			},
		},
		"variables": variables(g.tokens),
		"children":  kids,
	})
	if err != nil {
		return nil, fmt.Errorf("build %s: %w", s.Name, err)
	}
	doc, err := ble.Parse(bytes.NewReader(raw), "")
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Name, err)
	}
	if _, err := doc.SealComponentLibrary(); err != nil {
		return nil, err
	}
	return doc, nil
}
