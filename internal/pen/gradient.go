package pen

// gradient.go: the geometry of a gradient fill and its on-canvas handles.
//
// Schema fields (2.22): `center` (normalised to the box, default 0.5,0.5),
// `size` (normalised, default 1,1) and `rotation` (degrees counter-clockwise,
// 0 up, 90 left, 180 down).
//
//   - Linear: the gradient line runs through the centre along the rotation
//     direction; size.height scales its length against the box's extent along
//     that direction (size 1 is the CSS gradient line, corner to corner), and
//     stop 0 is at its tail. size.width has no effect.
//   - Radial and angular: size gives the ellipse diameters, rotation turns it.
//
// All points here are in box pixels, from the box's top-left corner.

import "math"

// Pt is a point or vector in box pixels.
type Pt struct{ X, Y float64 }

func (p Pt) add(q Pt) Pt          { return Pt{p.X + q.X, p.Y + q.Y} }
func (p Pt) sub(q Pt) Pt          { return Pt{p.X - q.X, p.Y - q.Y} }
func (p Pt) scale(f float64) Pt   { return Pt{p.X * f, p.Y * f} }
func (p Pt) dot(q Pt) float64     { return p.X*q.X + p.Y*q.Y }
func (p Pt) length() float64      { return math.Hypot(p.X, p.Y) }
func round4(v float64) float64    { return math.Round(v*1e4) / 1e4 }
func radians(deg float64) float64 { return deg * math.Pi / 180 }

// GradientSpec is a gradient's placement as the schema stores it.
type GradientSpec struct {
	Type     string  // linear, radial or angular
	CenterX  float64 // normalised to the box
	CenterY  float64
	SizeW    float64 // normalised to the box
	SizeH    float64
	Rotation float64 // degrees counter-clockwise from up
}

// ReadGradient reads a gradient paint's placement, with the schema defaults.
func ReadGradient(paint map[string]any) GradientSpec {
	g := GradientSpec{Type: "linear", CenterX: 0.5, CenterY: 0.5, SizeW: 1, SizeH: 1}
	if t, _ := paint["gradientType"].(string); t != "" {
		g.Type = t
	}
	if c, ok := paint["center"].(map[string]any); ok {
		g.CenterX, g.CenterY = numberOr(c["x"], g.CenterX), numberOr(c["y"], g.CenterY)
	}
	if s, ok := paint["size"].(map[string]any); ok {
		g.SizeW, g.SizeH = numberOr(s["width"], g.SizeW), numberOr(s["height"], g.SizeH)
	}
	g.Rotation = numberOr(paint["rotation"], 0)
	return g
}

func numberOr(v any, def float64) float64 {
	if f, ok := Number(v); ok {
		return f
	}
	return def
}

// WriteGradient stores the placement on the paint.
func WriteGradient(paint map[string]any, g GradientSpec) {
	paint["center"] = map[string]any{"x": round4(g.CenterX), "y": round4(g.CenterY)}
	paint["size"] = map[string]any{"width": round4(g.SizeW), "height": round4(g.SizeH)}
	paint["rotation"] = round4(normDegrees(g.Rotation))
}

func normDegrees(deg float64) float64 {
	deg = math.Mod(deg, 360)
	if deg < 0 {
		deg += 360
	}
	return deg
}

// direction is the unit vector the gradient runs along, in y-down pixels.
func (g GradientSpec) direction() Pt {
	s, c := math.Sincos(radians(g.Rotation))
	return Pt{-s, -c}
}

// ellipseAxes are the unit vectors of the ellipse's width and height axes.
func (g GradientSpec) ellipseAxes() (ex, ey Pt) {
	s, c := math.Sincos(radians(g.Rotation))
	return Pt{c, -s}, Pt{s, c}
}

// lineExtent is the box's extent along the gradient direction: the length of
// the CSS gradient line.
func (g GradientSpec) lineExtent(w, h float64) float64 {
	s, c := math.Sincos(radians(g.Rotation))
	return math.Abs(w*s) + math.Abs(h*c)
}

func (g GradientSpec) center(w, h float64) Pt { return Pt{g.CenterX * w, g.CenterY * h} }

// LinearLine returns where the linear gradient's stops 0 and 1 sit.
func (g GradientSpec) LinearLine(w, h float64) (start, end Pt) {
	half := g.direction().scale(g.SizeH * g.lineExtent(w, h) / 2)
	c := g.center(w, h)
	return c.sub(half), c.add(half)
}

// Radii are the ellipse's half-width and half-height in pixels.
func (g GradientSpec) Radii(w, h float64) (rx, ry float64) {
	return g.SizeW * w / 2, g.SizeH * h / 2
}

// EllipsePoint is the point of the gradient's ellipse at angle t, in radians
// from its width axis.
func (g GradientSpec) EllipsePoint(t, w, h float64) Pt {
	ex, ey := g.ellipseAxes()
	rx, ry := g.Radii(w, h)
	sin, cos := math.Sincos(t)
	return g.center(w, h).add(ex.scale(rx * cos)).add(ey.scale(ry * sin))
}

// Handle kinds.
const (
	HandleStart   = "start"  // linear: stop 0
	HandleEnd     = "end"    // linear: stop 1
	HandleCenter  = "center" // radial, angular
	HandleRadiusX = "radiusX"
	HandleRadiusY = "radiusY"
	HandleAngle   = "angle" // angular: where the turn starts
	HandleStop    = "stop"  // a colour stop along the line or the width axis
)

// GradientHandle is one draggable point of a gradient.
type GradientHandle struct {
	Kind  string
	Index int // stop index for HandleStop
	At    Pt
}

// angularHandleLength is how far the angular start handle sits from the
// centre, as a fraction of the box's shorter side.
const angularHandleLength = 0.35

// GradientHandles lists the gradient's handles in box pixels. Stop handles
// come last so they draw above the line's ends. stops are the stop positions.
func GradientHandles(g GradientSpec, stops []float64, w, h float64) []GradientHandle {
	var out []GradientHandle
	c := g.center(w, h)
	switch g.Type {
	case "radial":
		ex, ey := g.ellipseAxes()
		rx, ry := g.Radii(w, h)
		out = append(out,
			GradientHandle{Kind: HandleCenter, At: c},
			GradientHandle{Kind: HandleRadiusX, At: c.add(ex.scale(rx))},
			GradientHandle{Kind: HandleRadiusY, At: c.add(ey.scale(ry))})
		for i, pos := range stops {
			out = append(out, GradientHandle{Kind: HandleStop, Index: i, At: c.add(ex.scale(rx * pos))})
		}
	case "angular":
		out = append(out,
			GradientHandle{Kind: HandleCenter, At: c},
			GradientHandle{Kind: HandleAngle, At: c.add(g.direction().scale(angularHandleLength * min(w, h)))})
	default:
		start, end := g.LinearLine(w, h)
		out = append(out,
			GradientHandle{Kind: HandleStart, At: start},
			GradientHandle{Kind: HandleEnd, At: end})
		for i, pos := range stops {
			out = append(out, GradientHandle{Kind: HandleStop, Index: i, At: start.add(end.sub(start).scale(pos))})
		}
	}
	return out
}

// DragGradientHandle moves one handle to a point and returns the placement
// that puts it there. A stop handle is not a placement change: use
// GradientStopAt.
func DragGradientHandle(g GradientSpec, kind string, to Pt, w, h float64) GradientSpec {
	c := g.center(w, h)
	switch kind {
	case HandleCenter:
		g.CenterX, g.CenterY = to.X/w, to.Y/h
	case HandleStart, HandleEnd:
		start, end := g.LinearLine(w, h)
		if kind == HandleStart {
			start = to
		} else {
			end = to
		}
		span := end.sub(start)
		if span.length() < 1e-6 {
			return g
		}
		mid := start.add(span.scale(0.5))
		g.Rotation = math.Atan2(-span.X, -span.Y) * 180 / math.Pi
		g.CenterX, g.CenterY = mid.X/w, mid.Y/h
		if extent := g.lineExtent(w, h); extent > 0 {
			g.SizeH = span.length() / extent
		}
	case HandleRadiusX:
		ex, _ := g.ellipseAxes()
		if w > 0 {
			g.SizeW = 2 * math.Abs(to.sub(c).dot(ex)) / w
		}
	case HandleRadiusY:
		_, ey := g.ellipseAxes()
		if h > 0 {
			g.SizeH = 2 * math.Abs(to.sub(c).dot(ey)) / h
		}
	case HandleAngle:
		d := to.sub(c)
		if d.length() > 1e-6 {
			g.Rotation = math.Atan2(-d.X, -d.Y) * 180 / math.Pi
		}
	}
	g.Rotation = normDegrees(g.Rotation)
	return g
}

// GradientStopAt is the stop position that puts a stop handle at the point
// nearest to it on the gradient's line, limited to 0..1.
func GradientStopAt(g GradientSpec, to Pt, w, h float64) float64 {
	var origin, along Pt
	if g.Type == "radial" {
		ex, _ := g.ellipseAxes()
		rx, _ := g.Radii(w, h)
		origin, along = g.center(w, h), ex.scale(rx)
	} else {
		start, end := g.LinearLine(w, h)
		origin, along = start, end.sub(start)
	}
	span := along.dot(along)
	if span < 1e-9 {
		return 0
	}
	return round4(max(0, min(1, to.sub(origin).dot(along)/span)))
}

// CSSLinear maps a linear gradient onto the CSS line through the box centre:
// the angle clockwise from up, and the places on that line where stops 0 and 1
// sit (they fall outside 0..1 when the gradient line is longer than the box
// or offset from its centre).
func CSSLinear(g GradientSpec, w, h float64) (angle, from, to float64) {
	angle = normDegrees(-g.Rotation)
	extent := g.lineExtent(w, h)
	if extent <= 0 {
		return angle, 0, 1
	}
	start, end := g.LinearLine(w, h)
	mid := Pt{w / 2, h / 2}
	u := g.direction()
	return angle, 0.5 + start.sub(mid).dot(u)/extent, 0.5 + end.sub(mid).dot(u)/extent
}

// StopPositions reads the stop positions of a gradient paint, in the order
// stored.
func StopPositions(paint map[string]any) []float64 {
	stops, _ := paint["colors"].([]any)
	out := make([]float64, len(stops))
	for i, s := range stops {
		m, _ := s.(map[string]any)
		out[i] = numberOr(m["position"], 0)
	}
	return out
}
