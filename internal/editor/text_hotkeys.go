package editor

import (
	"math"
	"strings"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

// textHotkey maps a typography shortcut to the selected text layers. Size is
// Cmd+Shift, weight Cmd+Alt, letter spacing Alt and line height Alt+Shift, each
// with comma to decrease and period to increase; Cmd+B and Cmd+I toggle bold and
// italic. It reports whether the key was consumed.
func (s *session) textHotkey(ev ui.InputEvent) bool {
	if s.textEdit != "" {
		return false
	}
	cmd := ev.Mods&ui.Cmd != 0
	shift := ev.Mods&ui.Shift != 0
	alt := ev.Mods&ui.Alt != 0
	switch {
	case cmd && !shift && !alt && ev.Key == ui.KeyB:
		return s.toggleBold()
	case cmd && !shift && !alt && ev.Key == ui.KeyI:
		return s.toggleItalic()
	case ev.Key != ui.KeyComma && ev.Key != ui.KeyPeriod:
		return false
	}
	dir := 1.0
	if ev.Key == ui.KeyComma {
		dir = -1
	}
	switch {
	case cmd && shift && !alt:
		return s.stepText("fontSize", "Font size", dir, func(cur float64) float64 { return math.Max(1, cur+dir) }, 16)
	case cmd && alt && !shift:
		return s.stepText("fontWeight", "Font weight", dir, nil, 400)
	case alt && !cmd && !shift:
		return s.stepText("letterSpacing", "Letter spacing", dir, func(cur float64) float64 {
			return math.Max(-20, math.Min(100, math.Round(cur*10+dir)/10))
		}, 0)
	case alt && shift && !cmd:
		return s.stepText("lineHeight", "Line height", dir, func(cur float64) float64 {
			return math.Max(0.1, math.Min(10, math.Round(cur*10+dir)/10))
		}, 1.2)
	}
	return false
}

func (s *session) selectedText() []*pen.Expanded {
	var out []*pen.Expanded
	for _, e := range s.selectionNodes() {
		if e.Node.Type == "text" {
			out = append(out, e)
		}
	}
	return out
}

// stepText applies next to a numeric property of every selected text layer.
// unset is the value assumed for a layer that does not set the property.
func (s *session) stepText(property, label string, dir float64, next func(float64) float64, unset float64) bool {
	texts := s.selectedText()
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
	return s.setText(texts, property, label, "step:"+property, func(e *pen.Expanded) any {
		cur := unset
		if _, set := e.Node.Props[property]; set {
			cur = propNum(s, e, property)
		}
		return next(cur)
	})
}

func (s *session) toggleBold() bool {
	texts := s.selectedText()
	if len(texts) == 0 {
		return false
	}
	bold := true
	for _, e := range texts {
		if _, isBound := pen.VarName(e.Node.Props["fontWeight"]); !isBound && textWeight(s, e) < 600 {
			bold = false
		}
	}
	weight := 700.0
	if bold {
		weight = 400
	}
	return s.setText(texts, "fontWeight", "Font weight", "bold", func(*pen.Expanded) any { return weight })
}

func (s *session) toggleItalic() bool {
	texts := s.selectedText()
	if len(texts) == 0 {
		return false
	}
	italic := true
	for _, e := range texts {
		if _, isBound := pen.VarName(e.Node.Props["fontStyle"]); isBound {
			continue
		}
		if style, _ := s.doc.EvalStr(e.Node, "fontStyle", s.themeOf(e)); style != "italic" && style != "oblique" {
			italic = false
		}
	}
	style := "italic"
	if italic {
		style = "normal"
	}
	return s.setText(texts, "fontStyle", "Font style", "italic", func(*pen.Expanded) any { return style })
}

// textWeight reads a layer's weight, which files store as a number or "bold".
func textWeight(s *session, e *pen.Expanded) float64 {
	if w, ok := s.doc.EvalStr(e.Node, "fontWeight", s.themeOf(e)); ok && strings.EqualFold(w, "bold") {
		return 700
	}
	if _, set := e.Node.Props["fontWeight"]; !set {
		return 400
	}
	return propNum(s, e, "fontWeight")
}

// setText writes value(e) to property on every unbound layer in one undo step.
// Layers bound to a token are left alone and reported once.
func (s *session) setText(texts []*pen.Expanded, property, label, coalesce string, value func(*pen.Expanded) any) bool {
	var targets []*pen.Expanded
	skipped := false
	for _, e := range texts {
		if _, isBound := pen.VarName(e.Node.Props[property]); isBound {
			skipped = true
			continue
		}
		targets = append(targets, e)
	}
	if skipped {
		s.status = label + " is bound to a token and was left unchanged"
	}
	if len(targets) == 0 {
		return true
	}
	s.ws.Coalesce("text-hotkey:" + coalesce + ":" + strings.Join(s.sel, ","))
	if err := s.ws.EditSimple("Set "+strings.ToLower(label), func(d *pen.Document) {
		for _, e := range targets {
			s.setBindingValue(e, property, value(e))
		}
	}); err != nil {
		s.status = err.Error()
	}
	return true
}
