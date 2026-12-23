package editor

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"math"
	"strings"

	"github.com/auron-labs/mygo/ui"
)

// textCommands change the typography of the selected text layers, each in
// one undo step. A key with no text selected, or while text is being edited,
// goes on to the canvas.
var textCommands = []command{
	textCommand("bold", "Bold", cmdKey(ui.KeyB), (*canvas).toggleBold),
	textCommand("italic", "Italic", cmdKey(ui.KeyI), (*canvas).toggleItalic),
	textStep("fontSizeDown", "Decrease Font Size", cmdShiftKey(ui.KeyComma), "fontSize", -1),
	textStep("fontSizeUp", "Increase Font Size", cmdShiftKey(ui.KeyPeriod), "fontSize", 1),
	textStep("fontWeightDown", "Decrease Font Weight", cmdAltKey(ui.KeyComma), "fontWeight", -1),
	textStep("fontWeightUp", "Increase Font Weight", cmdAltKey(ui.KeyPeriod), "fontWeight", 1),
	textStep("letterSpacingDown", "Decrease Letter Spacing", altKey(ui.KeyComma), "letterSpacing", -1),
	textStep("letterSpacingUp", "Increase Letter Spacing", altKey(ui.KeyPeriod), "letterSpacing", 1),
	textStep("lineHeightDown", "Decrease Line Height", shortcut{key: ui.KeyComma, mods: ui.Alt | ui.Shift}, "lineHeight", -1),
	textStep("lineHeightUp", "Increase Line Height", shortcut{key: ui.KeyPeriod, mods: ui.Alt | ui.Shift}, "lineHeight", 1),
}

func textCommand(id, label string, key shortcut, apply func(*canvas) bool) command {
	return command{id: id, label: label, keys: []shortcut{key}, try: func(cv *canvas) bool {
		return !cv.textEdit.active() && apply(cv)
	}}
}

// textStep moves a numeric text property one step in dir.
func textStep(id, label string, key shortcut, property string, dir float64) command {
	return textCommand(id, label, key, func(cv *canvas) bool {
		switch property {
		case "fontSize":
			return cv.stepText(property, "Font size", dir, func(cur float64) float64 { return math.Max(1, cur+dir) }, 16)
		case "fontWeight":
			return cv.stepText(property, "Font weight", dir, nil, 400)
		case "letterSpacing":
			return cv.stepText(property, "Letter spacing", dir, func(cur float64) float64 {
				return math.Max(-20, math.Min(100, math.Round(cur*10+dir)/10))
			}, 0)
		default:
			return cv.stepText(property, "Line height", dir, func(cur float64) float64 {
				return math.Max(0.1, math.Min(10, math.Round(cur*10+dir)/10))
			}, 1.2)
		}
	})
}

func (cv *canvas) selectedText() []*ble.Expanded {
	var out []*ble.Expanded
	for _, e := range cv.SelectionNodes() {
		if e.Node.Type == "text" {
			out = append(out, e)
		}
	}
	return out
}

// stepText applies next to a numeric property of every selected text layer.
// unset is the value assumed for a layer that does not set the property.
func (cv *canvas) stepText(property, label string, dir float64, next func(float64) float64, unset float64) bool {
	texts := cv.selectedText()
	if len(texts) == 0 {
		return false
	}
	if property == "fontWeight" {
		// Weights move along the 100-900 scale, snapping off-scale values.
		next = func(cur float64) float64 {
			if dir > 0 {
				return math.Min(900, math.Floor(cur/100)*100+100)
			}
			return math.Max(100, math.Ceil(cur/100)*100-100)
		}
	}
	return cv.setText(texts, property, label, "step:"+property, func(e *ble.Expanded) any {
		cur := unset
		if _, set := e.Node.Get(property); set {
			cur = propNum(cv.Session, e, property)
		}
		return next(cur)
	})
}

func (cv *canvas) toggleBold() bool {
	texts := cv.selectedText()
	if len(texts) == 0 {
		return false
	}
	bold := true
	for _, e := range texts {
		if _, isBound := ble.VarName(e.Node.Value("fontWeight")); !isBound && textWeight(cv.Session, e) < 600 {
			bold = false
		}
	}
	weight := 700.0
	if bold {
		weight = 400
	}
	return cv.setText(texts, "fontWeight", "Font weight", "bold", func(*ble.Expanded) any { return weight })
}

func (cv *canvas) toggleItalic() bool {
	texts := cv.selectedText()
	if len(texts) == 0 {
		return false
	}
	italic := true
	for _, e := range texts {
		if _, isBound := ble.VarName(e.Node.Value("fontStyle")); isBound {
			continue
		}
		if style, _ := cv.Doc.EvalStr(e.Node, "fontStyle", cv.Doc.ThemeAt(e)); style != "italic" && style != "oblique" {
			italic = false
		}
	}
	style := "italic"
	if italic {
		style = "normal"
	}
	return cv.setText(texts, "fontStyle", "Font style", "italic", func(*ble.Expanded) any { return style })
}

func textWeight(s *session.Session, e *ble.Expanded) float64 {
	if w, ok := s.Doc.EvalStr(e.Node, "fontWeight", s.Doc.ThemeAt(e)); ok {
		if f, ok := ble.ParseFontWeight(w); ok {
			return f
		}
	}
	if _, set := e.Node.Get("fontWeight"); !set {
		return 400
	}
	return propNum(s, e, "fontWeight")
}

// setText writes value(e) to property on every unbound layer in one undo step.
// Layers bound to a token are left alone and reported once.
func (cv *canvas) setText(texts []*ble.Expanded, property, label, coalesce string, value func(*ble.Expanded) any) bool {
	var targets []*ble.Expanded
	skipped := false
	for _, e := range texts {
		if _, isBound := ble.VarName(e.Node.Value(property)); isBound {
			skipped = true
			continue
		}
		targets = append(targets, e)
	}
	if skipped {
		cv.Status = label + " is bound to a token and was left unchanged"
	}
	if len(targets) == 0 {
		return true
	}
	cv.WS.Coalesce("text-hotkey:" + coalesce + ":" + strings.Join(cv.Sel, ","))
	if err := cv.WS.EditSimple("Set "+strings.ToLower(label), func(_ *ble.Document) {
		for _, e := range targets {
			cv.setBindingValue(e, property, value(e))
		}
	}); err != nil {
		cv.Status = err.Error()
	}
	return true
}
