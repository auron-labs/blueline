package editor

// svgpath.go: an SVG path-data parser producing geoPath command lists,
// which emit ui.Path values under transforms — used by path nodes
// (geometry), icon paths, SVG import and SVG export. Supports
// M L H V C S Q T A Z (absolute + relative).

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

type rect4 struct {
	x, y, w, h float32
}

// geoCmd is one flattened path instruction.
type geoCmd struct {
	op  byte // 'M' 'L' 'C' 'Q' 'Z'
	pts [6]float32
}

// geoPath is an editable/transformable path: commands plus stroke
// cosmetics.
type geoPath struct {
	cmds   []geoCmd
	bounds rect4
	cap    ui.LineCap
	join   ui.LineJoin
	dash   []float32
}

// emit sends the commands to b, transformed by scale then translate(dx,dy).
func (g *geoPath) emit(b pathBuilder, dx, dy, sx, sy float64) {
	tx := func(x float32) float64 { return dx + float64(x)*sx }
	ty := func(y float32) float64 { return dy + float64(y)*sy }
	for _, c := range g.cmds {
		switch c.op {
		case 'M':
			b.MoveTo(tx(c.pts[0]), ty(c.pts[1]))
		case 'L':
			b.LineTo(tx(c.pts[0]), ty(c.pts[1]))
		case 'C':
			b.CubeTo(tx(c.pts[0]), ty(c.pts[1]), tx(c.pts[2]), ty(c.pts[3]), tx(c.pts[4]), ty(c.pts[5]))
		case 'Q':
			b.QuadTo(tx(c.pts[0]), ty(c.pts[1]), tx(c.pts[2]), ty(c.pts[3]))
		case 'Z':
			b.Close()
		}
	}
}

// Path emits a ui.Path transformed by translate(dx,dy) then scale.
func (g *geoPath) Path(dx, dy, sx, sy float32) *ui.Path {
	p := &ui.Path{}
	g.emit(uiBuilder{p}, float64(dx), float64(dy), float64(sx), float64(sy))
	p.Cap(g.cap).Join(g.join)
	if len(g.dash) > 0 {
		p.Dash(0, g.dash...)
	}
	return p
}

// scaled returns a ui.Path fitted into rect r from a 24×24 grid.
func (g *geoPath) scaled(r ui.Rect) *ui.Path {
	return g.Path(r.X, r.Y, r.W/24, r.H/24)
}

// append adds a command and grows bounds.
func (g *geoPath) append(op byte, pts ...float32) {
	var c geoCmd
	c.op = op
	copy(c.pts[:], pts)
	g.cmds = append(g.cmds, c)
	for i := 0; i+1 < len(pts); i += 2 {
		g.grow(pts[i], pts[i+1])
	}
}

func (g *geoPath) grow(x, y float32) {
	if len(g.cmds) == 0 && g.bounds.w == 0 && g.bounds.h == 0 {
		g.bounds = rect4{x, y, 0, 0}
	}
	if x < g.bounds.x {
		g.bounds.w += g.bounds.x - x
		g.bounds.x = x
	}
	if y < g.bounds.y {
		g.bounds.h += g.bounds.y - y
		g.bounds.y = y
	}
	if x > g.bounds.x+g.bounds.w {
		g.bounds.w = x - g.bounds.x
	}
	if y > g.bounds.y+g.bounds.h {
		g.bounds.h = y - g.bounds.y
	}
}

// parseSVGPath parses SVG path data into a geoPath.
func parseSVGPath(d string) (*geoPath, error) {
	p := &svgParser{s: d}
	if err := p.parse(); err != nil {
		return nil, err
	}
	return p.g, nil
}

type svgParser struct {
	s      string
	i      int
	g      *geoPath
	x, y   float32 // current point
	sx, sy float32 // subpath start
	pc     byte    // previous command (lowercase)
	px, py float32 // previous cubic/quadratic control point
}

func (p *svgParser) err(format string, a ...any) error {
	return fmt.Errorf("svg path: "+format, a...)
}

func (p *svgParser) parse() error {
	p.g = &geoPath{bounds: rect4{math.MaxFloat32, math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}}
	for {
		p.skip()
		if p.i >= len(p.s) {
			break
		}
		cmd := p.s[p.i]
		if !isCmd(cmd) {
			return p.err("expected command at %d", p.i)
		}
		p.i++
		if err := p.command(cmd); err != nil {
			return err
		}
	}
	if len(p.g.cmds) == 0 {
		p.g.bounds = rect4{}
	} else {
		p.g.bounds.w -= p.g.bounds.x
		p.g.bounds.h -= p.g.bounds.y
	}
	return nil
}

func isCmd(c byte) bool {
	return strings.IndexByte("MmLlHhVvCcSsQqTtAaZz", c) >= 0
}

func (p *svgParser) skip() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == ',' || p.s[p.i] == '\t' || p.s[p.i] == '\n' || p.s[p.i] == '\r') {
		p.i++
	}
}

func (p *svgParser) number() (float32, error) {
	p.skip()
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		p.i++
	}
	digits := false
	for p.i < len(p.s) {
		c := p.s[p.i]
		if c >= '0' && c <= '9' {
			p.i++
			digits = true
		} else if c == '.' {
			p.i++
		} else {
			break
		}
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
			p.i++
		}
	}
	if !digits {
		return 0, p.err("expected number at %d", start)
	}
	var f float64
	_, err := fmt.Sscanf(p.s[start:p.i], "%g", &f)
	if err != nil {
		return 0, p.err("bad number %q", p.s[start:p.i])
	}
	return float32(f), nil
}

func (p *svgParser) pt(x, y float32) {
	if x < p.g.bounds.x {
		p.g.bounds.x = x
	}
	if y < p.g.bounds.y {
		p.g.bounds.y = y
	}
	if x > p.g.bounds.x+p.g.bounds.w {
		p.g.bounds.w = x
	}
	if y > p.g.bounds.y+p.g.bounds.h {
		p.g.bounds.h = y
	}
}

func (p *svgParser) command(cmd byte) error {
	rel := cmd >= 'a'
	abs := func(x, y float32) (float32, float32) {
		if rel {
			return p.x + x, p.y + y
		}
		return x, y
	}
	if cmd == 'Z' || cmd == 'z' {
		p.g.append('Z')
		p.x, p.y = p.sx, p.sy
		p.pc = 'z'
		return nil
	}
	for {
		p.skip()
		if p.i >= len(p.s) || isCmd(p.s[p.i]) {
			return nil
		}
		switch cmd {
		case 'M', 'm':
			x, err := p.number()
			if err != nil {
				return err
			}
			y, err := p.number()
			if err != nil {
				return err
			}
			ax, ay := abs(x, y)
			p.g.append('M', ax, ay)
			p.x, p.y = ax, ay
			p.sx, p.sy = ax, ay
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		case 'L', 'l':
			x, err := p.number()
			if err != nil {
				return err
			}
			y, err := p.number()
			if err != nil {
				return err
			}
			ax, ay := abs(x, y)
			p.g.append('L', ax, ay)
			p.x, p.y = ax, ay
		case 'H', 'h':
			x, err := p.number()
			if err != nil {
				return err
			}
			ax := x
			if rel {
				ax += p.x
			}
			p.g.append('L', ax, p.y)
			p.x = ax
		case 'V', 'v':
			y, err := p.number()
			if err != nil {
				return err
			}
			ay := y
			if rel {
				ay += p.y
			}
			p.g.append('L', p.x, ay)
			p.y = ay
		case 'C', 'c':
			v, err := p.nums(6)
			if err != nil {
				return err
			}
			c1x, c1y := abs(v[0], v[1])
			c2x, c2y := abs(v[2], v[3])
			x, y := abs(v[4], v[5])
			p.g.append('C', c1x, c1y, c2x, c2y, x, y)
			p.px, p.py = c2x, c2y
			p.x, p.y = x, y
		case 'S', 's':
			v, err := p.nums(4)
			if err != nil {
				return err
			}
			c1x, c1y := p.x, p.y
			if p.pc == 'c' || p.pc == 's' {
				c1x, c1y = 2*p.x-p.px, 2*p.y-p.py
			}
			c2x, c2y := abs(v[0], v[1])
			x, y := abs(v[2], v[3])
			p.g.append('C', c1x, c1y, c2x, c2y, x, y)
			p.px, p.py = c2x, c2y
			p.x, p.y = x, y
		case 'Q', 'q':
			v, err := p.nums(4)
			if err != nil {
				return err
			}
			cx, cy := abs(v[0], v[1])
			x, y := abs(v[2], v[3])
			p.g.append('Q', cx, cy, x, y)
			p.px, p.py = cx, cy
			p.x, p.y = x, y
		case 'T', 't':
			v, err := p.nums(2)
			if err != nil {
				return err
			}
			cx, cy := p.x, p.y
			if p.pc == 'q' || p.pc == 't' {
				cx, cy = 2*p.x-p.px, 2*p.y-p.py
			}
			x, y := abs(v[0], v[1])
			p.g.append('Q', cx, cy, x, y)
			p.px, p.py = cx, cy
			p.x, p.y = x, y
		case 'A', 'a':
			v, err := p.nums(7)
			if err != nil {
				return err
			}
			x, y := abs(v[5], v[6])
			p.arc(v[0], v[1], v[2], v[3] != 0, v[4] != 0, x, y)
			p.x, p.y = x, y
		default:
			return p.err("unhandled command %q", cmd)
		}
		p.pc = cmd | 0x20
	}
}

func (p *svgParser) nums(n int) ([]float32, error) {
	out := make([]float32, n)
	for i := range out {
		v, err := p.number()
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// arc approximates an SVG elliptical arc with cubic segments.
func (p *svgParser) arc(rx, ry, rot float32, large, sweep bool, x2, y2 float32) {
	x1, y1 := p.x, p.y
	if rx == 0 || ry == 0 {
		p.g.append('L', x2, y2)
		return
	}
	rx, ry = float32(math.Abs(float64(rx))), float32(math.Abs(float64(ry)))
	phi := float64(rot) * math.Pi / 180
	cosP, sinP := float32(math.Cos(phi)), float32(math.Sin(phi))
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p := cosP*dx + sinP*dy
	y1p := -sinP*dx + cosP*dy
	lambda := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry)
	if lambda > 1 {
		s := float32(math.Sqrt(float64(lambda)))
		rx, ry = rx*s, ry*s
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	var c float32
	if den > 0 {
		c = float32(math.Sqrt(math.Max(0, float64(num/den))))
	}
	if large == sweep {
		c = -c
	}
	cxp := c * (rx * y1p / ry)
	cyp := c * (-ry * x1p / rx)
	cx := cosP*cxp - sinP*cyp + (x1+x2)/2
	cy := sinP*cxp + cosP*cyp + (y1+y2)/2

	ang := func(ux, uy, vx, vy float32) float32 {
		d := float32(math.Hypot(float64(ux), float64(uy))) * float32(math.Hypot(float64(vx), float64(vy)))
		co := (ux*vx + uy*vy) / d
		co = float32(math.Max(-1, math.Min(1, float64(co))))
		a := float32(math.Acos(float64(co)))
		if ux*vy-uy*vx < 0 {
			a = -a
		}
		return a
	}
	sx, sy := (x1p-cxp)/rx, (y1p-cyp)/ry
	ex, ey := (-x1p-cxp)/rx, (-y1p-cyp)/ry
	a0 := ang(1, 0, sx, sy)
	da := ang(sx, sy, ex, ey)
	if !sweep && da > 0 {
		da -= 2 * math.Pi
	}
	if sweep && da < 0 {
		da += 2 * math.Pi
	}
	steps := int(math.Ceil(math.Abs(float64(da)) / (math.Pi / 4)))
	if steps < 1 {
		steps = 1
	}
	for i := 1; i <= steps; i++ {
		a := a0 + da*float32(i)/float32(steps)
		ap := a0 + da*float32(i-1)/float32(steps)
		ep := func(a float32) (float32, float32) {
			ca, sa := float32(math.Cos(float64(a))), float32(math.Sin(float64(a)))
			return cx + cosP*rx*ca - sinP*ry*sa, cy + sinP*rx*ca + cosP*ry*sa
		}
		x0, y0 := ep(ap)
		x3, y3 := ep(a)
		dd := a - ap
		k := 4.0 / 3.0 * float32(math.Tan(float64(dd)/4))
		dx0 := -rx * float32(math.Sin(float64(ap)))
		dy0 := ry * float32(math.Cos(float64(ap)))
		dx1 := -rx * float32(math.Sin(float64(a)))
		dy1 := ry * float32(math.Cos(float64(a)))
		c1x := x0 + k*(cosP*dx0-sinP*dy0)
		c1y := y0 + k*(sinP*dx0+cosP*dy0)
		c2x := x3 - k*(cosP*dx1-sinP*dy1)
		c2y := y3 - k*(sinP*dx1+cosP*dy1)
		p.g.append('C', c1x, c1y, c2x, c2y, x3, y3)
	}
}
