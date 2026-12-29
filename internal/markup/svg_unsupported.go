package markup

// svg_unsupported.go lists what an SVG export does not hold as the canvas
// shows it: one line for each kind of thing, naming the layers it is on.

import (
	"blueline/internal/ble"
	"blueline/internal/render"
	"blueline/internal/textfmt"
	"fmt"
	"slices"
)

// svgLoss is a kind of thing an SVG export leaves out or changes.
type svgLoss int

const (
	lostNoise svgLoss = iota
	lostBackgroundBlur
	lostShaderEffect
	lostShaderFill
	lostAngularGradient
	lostBlendMode
	lostStrokePaint
	lostSideWidths
	lostIconFill
	lostRemoteImage
	lostFont
	svgLossKinds
)

// svgLossText says each kind for people, before the layers it is on.
var svgLossText = [svgLossKinds]string{
	lostNoise:           "noise left out on %s",
	lostBackgroundBlur:  "background blur left out on %s",
	lostShaderEffect:    "shader effect left out on %s",
	lostShaderFill:      "shader fill left out on %s",
	lostAngularGradient: "angular gradient painted as its first colour on %s",
	lostBlendMode:       "linear burn blending not applied on %s",
	lostStrokePaint:     "layered or blended stroke painted as one plain colour on %s",
	lostSideWidths:      "stroke drawn at its widest on every side of %s",
	lostIconFill:        "icon painted in a different colour on %s",
	lostRemoteImage:     "web image linked by its address, not kept in the file, on %s",
	lostFont:            "text drawn with the viewer's own fonts on %s",
}

// svgLosses are the names of the layers each kind of loss is on.
type svgLosses [svgLossKinds][]string

func (l *svgLosses) add(kind svgLoss, e *ble.Expanded) {
	if name := e.Name(); !slices.Contains(l[kind], name) {
		l[kind] = append(l[kind], name)
	}
}

func (l *svgLosses) list() []string {
	var out []string
	for kind, names := range l {
		if len(names) > 0 {
			out = append(out, fmt.Sprintf(svgLossText[kind], textfmt.List(textfmt.Elide(names, 2, "%d more"))))
		}
	}
	return out
}

// effectLosses notes e's effects that have no SVG form.
func (w *svgWriter) effectLosses(e *ble.Expanded, t ble.Theme) {
	d := w.src.Doc
	for _, effect := range ble.EffectList(e.Node.Value("effect")) {
		m, ok := effect.(map[string]any)
		if !ok || !render.EffectEnabled(d, m, t) {
			continue
		}
		switch ble.EffectKind(m) {
		case ble.EffectNoise:
			w.lost.add(lostNoise, e)
		case ble.EffectShader:
			w.lost.add(lostShaderEffect, e)
		case ble.EffectBackgroundBlur:
			v, _ := d.Eval(m["radius"], t)
			if radius, _ := ble.Number(v); radius > 0 {
				w.lost.add(lostBackgroundBlur, e)
			}
		}
	}
}
