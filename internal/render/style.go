package render

// style.go: what painting a layer reads of its own properties, kept between
// paints. Zooming or panning a large design paints thousands of layers a
// frame, and evaluating each one's properties (map lookups, variables bound
// through libraries, theme matching) costs more than drawing it.

import (
	"blueline/internal/ble"

	mygostyle "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// nodeStyle is a layer's properties as painting reads them at its theme. It
// depends on nothing but the document, so Extents keeps it while the layer's
// Expanded and the document's default theme last.
type nodeStyle struct {
	theme ble.Theme
	// hidden is set by enabled: false; nothing else is read then.
	hidden bool
	// opacity is the layer's own, 1 without one.
	opacity float32
	// effects says some effect is enabled; blur is the layer blur's sigma.
	effects bool
	blur    float64
	// shaped says the shadows follow what the layer paints
	// (ble.ShadowFollowsShape).
	shaped bool
	clip   bool
	// radius is the largest corner radius.
	radius float64
	// rot, flipX and flipY are the layer's transform (ble.NodeTransform).
	rot          float64
	flipX, flipY bool

	// Stroke, when the layer has one: its width (the widest side's when
	// sides differ), alignment, the width of each side when given per side,
	// its paints, and its caps and joins.
	stroked      bool
	strokeWidth  float64
	strokeAlign  string
	strokeSides  [4]float64
	perSide      bool
	strokePaints []ble.Paint
	strokeCap    ui.LineCap
	strokeJoin   ui.LineJoin
	// fills are the resolved fills of a layer other than text or an icon,
	// which use their fill as ink.
	fills []ble.Paint
	// emptySlot marks a picture slot without its picture, and slotDirection is
	// its art direction.
	emptySlot     bool
	slotDirection string

	// outline is the shape of an ellipse, polygon or path, nil until it is
	// drawn (drawState.shape).
	outline *shapeStyle

	// Text: its content, and once text is drawn rather than greeked
	// (textStyle), the span it draws without the layer's opacity and whether
	// its fills paint through the glyphs.
	content  string
	spanSet  bool
	span     ui.Span
	inkPaint bool
	// fontSize (16 when unset), lineHeight, textAlign and greekInk are what
	// greekText reads.
	fontSize   float64
	lineHeight float64
	textAlign  string
	greekInk   mygostyle.Color
}

// style is e's nodeStyle, from the kept styles when the paint has them.
func (st *drawState) style(e *ble.Expanded) *nodeStyle {
	if s, ok := st.styles[e]; ok {
		return s
	}
	s := st.computeStyle(e)
	if st.styles != nil {
		st.styles[e] = s
	}
	return s
}

func (st *drawState) computeStyle(e *ble.Expanded) *nodeStyle {
	n := e.Node
	t := st.themeAt(e)
	s := &nodeStyle{theme: t, opacity: 1}
	if en, ok := st.d.EvalBool(n, "enabled", t); ok && !en {
		s.hidden = true
		return s
	}
	if op, ok := st.d.EvalNum(n, "opacity", t); ok {
		s.opacity = float32(op)
	}
	if s.effects = len(st.effectMaps(n, t)) > 0; s.effects {
		s.blur = st.layerBlurSigma(n, t)
		s.shaped = st.d.ShadowFollowsShape(n, t)
	}
	if cl, ok := st.d.EvalBool(n, "clip", t); ok && cl {
		s.clip = true
	}
	s.radius, _, _ = st.d.CornerRadii(n, t)
	xf := st.d.NodeTransform(e, ble.Rect{}, t)
	s.rot, s.flipX, s.flipY = xf.Rot, xf.FlipX, xf.FlipY
	if s.stroked = n.Has("stroke"); s.stroked {
		s.strokeWidth = st.d.StrokeWidth(n, t)
		s.strokeAlign, _ = st.d.EvalStr(n, "strokeAlignment", t)
		if m, isMap := n.Value("strokeWidth").(map[string]any); isMap {
			s.perSide = true
			for i, k := range []string{"top", "right", "bottom", "left"} {
				s.strokeSides[i], _ = ble.Number(m[k])
			}
		}
		s.strokePaints = ble.ResolvePaints(nil, st.d, n.Value("stroke"), t)
		s.strokeCap, s.strokeJoin = st.capJoin(n, t)
	}
	s.slotDirection, s.emptySlot = st.d.EmptyPictureSlot(n, t)
	switch n.Type {
	case "text":
		s.content, _ = st.d.EvalStr(n, "content", t)
		s.fontSize = st.d.FontSize(n, t)
		s.lineHeight, _ = st.d.EvalNum(n, "lineHeight", t)
		s.textAlign, _ = st.d.EvalStr(n, "textAlign", t)
		if c, ok := EvalColor(st.d, defaultFill(n), t); ok {
			s.greekInk = c
		} else {
			s.greekInk = Ink
		}
	case "icon":
	default:
		s.fills = ble.ResolvePaints(nil, st.d, n.Value("fill"), t)
	}
	return s
}

// textStyle fills in the span of the text layer e whose style is s.
func (st *drawState) textStyle(e *ble.Expanded, s *nodeStyle) {
	if !s.spanSet {
		s.span = st.textSpan(e.Node, s.theme, s.content)
		s.inkPaint = st.inkIsPaint(e.Node)
		s.spanSet = true
	}
}
