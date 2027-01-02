package render

// svgpath.go reads and writes SVG path data. The reader keeps every command
// as written, which the pen tool's points depend on; tdewolff/canvas's
// parser merges collinear segments and drops empty ones.

import (
	"blueline/internal/ble"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/auron-labs/mygo/ui"
)

// Cmd is one path command: an operator and up to six coordinates.
type Cmd struct {
	Op  byte // 'M' 'L' 'C' 'Q' 'Z'
	Pts [6]float32
}

// Geometry is a parsed SVG path as a list of commands plus its bounds.
type Geometry struct {
	Cmds   []Cmd
	Bounds ui.Rect

	// flat are the outlines it was last drawn as when flattened here
	// (flattened), the latest first.
	flatMu sync.Mutex
	flat   [flatOutlines]*flatOutline
}

func (g *Geometry) emit(b PathBuilder, dx, dy, sx, sy float64) {
	tx := func(x float32) float64 { return dx + float64(x)*sx }
	ty := func(y float32) float64 { return dy + float64(y)*sy }
	for _, c := range g.Cmds {
		switch c.Op {
		case 'M':
			b.MoveTo(tx(c.Pts[0]), ty(c.Pts[1]))
		case 'L':
			b.LineTo(tx(c.Pts[0]), ty(c.Pts[1]))
		case 'C':
			b.CubeTo(tx(c.Pts[0]), ty(c.Pts[1]), tx(c.Pts[2]), ty(c.Pts[3]), tx(c.Pts[4]), ty(c.Pts[5]))
		case 'Q':
			b.QuadTo(tx(c.Pts[0]), ty(c.Pts[1]), tx(c.Pts[2]), ty(c.Pts[3]))
		case 'Z':
			b.Close()
		}
	}
}

// Path emits the geometry as a ui.Path placed at (dx, dy) and scaled by
// (sx, sy).
func (g *Geometry) Path(dx, dy, sx, sy float32) *ui.Path {
	p := &ui.Path{}
	g.emit(uiBuilder{p}, float64(dx), float64(dy), float64(sx), float64(sy))
	return p
}

func (g *Geometry) append(op byte, pts ...float32) {
	var c Cmd
	c.Op = op
	copy(c.Pts[:], pts)
	g.Cmds = append(g.Cmds, c)
	for i := 0; i+1 < len(pts); i += 2 {
		g.grow(pts[i], pts[i+1])
	}
}

// grow extends the bounds over a point. While parsing, Bounds holds the
// minimum corner in X/Y and the maximum in W/H; parse turns them into a size.
func (g *Geometry) grow(x, y float32) {
	g.Bounds.X = min(g.Bounds.X, x)
	g.Bounds.Y = min(g.Bounds.Y, y)
	g.Bounds.W = max(g.Bounds.W, x)
	g.Bounds.H = max(g.Bounds.H, y)
}

// SVGPathData is the SVG path data of what draw describes, its numbers to
// three decimals.
func SVGPathData(draw func(b PathBuilder)) string {
	var p pathData
	draw(&p)
	return p.String()
}

type pathData struct{ strings.Builder }

func (p *pathData) MoveTo(x, y float64)         { p.cmd('M', x, y) }
func (p *pathData) LineTo(x, y float64)         { p.cmd('L', x, y) }
func (p *pathData) QuadTo(cx, cy, x, y float64) { p.cmd('Q', cx, cy, x, y) }
func (p *pathData) CubeTo(c1x, c1y, c2x, c2y, x, y float64) {
	p.cmd('C', c1x, c1y, c2x, c2y, x, y)
}
func (p *pathData) Close() { _ = p.WriteByte('Z') }

func (p *pathData) cmd(op byte, v ...float64) {
	_ = p.WriteByte(op)
	var digits [32]byte
	for i, f := range v {
		if i > 0 {
			_ = p.WriteByte(' ')
		}
		_, _ = p.Write(strconv.AppendFloat(digits[:0], ble.RoundTo(f, 3), 'f', -1, 64))
	}
}

// ParseSVGPath parses SVG path data (M L H V C S Q T A Z, absolute and
// relative) into a Geometry.
func ParseSVGPath(d string) (*Geometry, error) {
	p := &svgParser{s: d}
	if err := p.parse(); err != nil {
		return nil, err
	}
	return p.g, nil
}

type svgParser struct {
	s      string
	i      int
	g      *Geometry
	x, y   float32 // current point
	sx, sy float32 // subpath start
	pc     byte    // previous command (lowercase)
	px, py float32 // previous cubic/quadratic control point
}

func (p *svgParser) err(format string, a ...any) error {
	return fmt.Errorf("svg path: "+format, a...)
}

func (p *svgParser) parse() error {
	p.g = &Geometry{Bounds: ui.Rect{X: math.MaxFloat32, Y: math.MaxFloat32, W: -math.MaxFloat32, H: -math.MaxFloat32}}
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
	if len(p.g.Cmds) == 0 {
		p.g.Bounds = ui.Rect{}
	} else {
		p.g.Bounds.W -= p.g.Bounds.X
		p.g.Bounds.H -= p.g.Bounds.Y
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

// number reads one number. Path data may run numbers together: "0.5.5" is
// 0.5 then .5, and "1-2" is 1 then -2.
func (p *svgParser) number() (float32, error) {
	p.skip()
	start := p.i
	if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
		p.i++
	}
	digits := p.digits()
	if p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		digits = p.digits() || digits
	}
	if !digits {
		return 0, p.err("expected number at %d", start)
	}
	if p.i < len(p.s) && (p.s[p.i] == 'e' || p.s[p.i] == 'E') {
		end := p.i
		p.i++
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			p.i++
		}
		if !p.digits() {
			p.i = end // an "e" with no exponent is not part of the number
		}
	}
	f, err := strconv.ParseFloat(p.s[start:p.i], 32)
	if err != nil {
		return 0, p.err("bad number %q", p.s[start:p.i])
	}
	return float32(f), nil
}

// digits skips a run of digits and reports whether there was one.
func (p *svgParser) digits() bool {
	start := p.i
	for p.i < len(p.s) && p.s[p.i] >= '0' && p.s[p.i] <= '9' {
		p.i++
	}
	return p.i > start
}

// flag reads an arc flag, a single 0 or 1 that needs no separator after it.
func (p *svgParser) flag() (bool, error) {
	p.skip()
	if p.i < len(p.s) && (p.s[p.i] == '0' || p.s[p.i] == '1') {
		p.i++
		return p.s[p.i-1] == '1', nil
	}
	return false, p.err("expected arc flag at %d", p.i)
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
			radii, err := p.nums(3)
			if err != nil {
				return err
			}
			large, err := p.flag()
			if err != nil {
				return err
			}
			sweep, err := p.flag()
			if err != nil {
				return err
			}
			end, err := p.nums(2)
			if err != nil {
				return err
			}
			x, y := abs(end[0], end[1])
			p.arc(radii[0], radii[1], radii[2], large, sweep, x, y)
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

// arc appends an SVG arc from the current point as cubic Béziers of at
// most a quarter turn each, finding its centre as SVG's implementation notes
// do (B.2.4).
func (p *svgParser) arc(rx32, ry32, rot32 float32, large, sweep bool, x2f, y2f float32) {
	if rx32 == 0 || ry32 == 0 {
		p.g.append('L', x2f, y2f)
		return
	}
	x1, y1, x2, y2 := float64(p.x), float64(p.y), float64(x2f), float64(y2f)
	rx, ry := math.Abs(float64(rx32)), math.Abs(float64(ry32))
	phi := float64(rot32) * math.Pi / 180
	cosP, sinP := math.Cos(phi), math.Sin(phi)
	dx, dy := (x1-x2)/2, (y1-y2)/2
	x1p := cosP*dx + sinP*dy
	y1p := -sinP*dx + cosP*dy
	if lambda := x1p*x1p/(rx*rx) + y1p*y1p/(ry*ry); lambda > 1 {
		s := math.Sqrt(lambda)
		rx, ry = rx*s, ry*s
	}
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	var c float64
	if den > 0 {
		c = math.Sqrt(math.Max(0, num/den))
	}
	if large == sweep {
		c = -c
	}
	cxp, cyp := c*rx*y1p/ry, -c*ry*x1p/rx
	cx := cosP*cxp - sinP*cyp + (x1+x2)/2
	cy := sinP*cxp + cosP*cyp + (y1+y2)/2

	angle := func(ux, uy, vx, vy float64) float64 {
		a := math.Acos(math.Max(-1, math.Min(1, (ux*vx+uy*vy)/(math.Hypot(ux, uy)*math.Hypot(vx, vy)))))
		if ux*vy-uy*vx < 0 {
			a = -a
		}
		return a
	}
	sx, sy := (x1p-cxp)/rx, (y1p-cyp)/ry
	ex, ey := (-x1p-cxp)/rx, (-y1p-cyp)/ry
	a0 := angle(1, 0, sx, sy)
	da := angle(sx, sy, ex, ey)
	if !sweep && da > 0 {
		da -= 2 * math.Pi
	}
	if sweep && da < 0 {
		da += 2 * math.Pi
	}
	steps := max(int(math.Ceil(math.Abs(da)/(math.Pi/4))), 1)
	for i := 1; i <= steps; i++ {
		c1x, c1y, c2x, c2y, x, y := arcCubic(cx, cy, rx, ry, phi, a0+da*float64(i-1)/float64(steps), a0+da*float64(i)/float64(steps))
		p.g.append('C', float32(c1x), float32(c1y), float32(c2x), float32(c2y), float32(x), float32(y))
	}
}

// arcCubic is the cubic Bézier for the arc from angle a0 to a1 (radians) of
// the ellipse centred on (cx, cy) with radii rx and ry, rotated by phi.
func arcCubic(cx, cy, rx, ry, phi, a0, a1 float64) (c1x, c1y, c2x, c2y, x, y float64) {
	cosP, sinP := math.Cos(phi), math.Sin(phi)
	at := func(a float64) (px, py, tx, ty float64) {
		ex, ey := rx*math.Cos(a), ry*math.Sin(a)
		dx, dy := -rx*math.Sin(a), ry*math.Cos(a)
		return cx + cosP*ex - sinP*ey, cy + sinP*ex + cosP*ey, cosP*dx - sinP*dy, sinP*dx + cosP*dy
	}
	k := 4.0 / 3.0 * math.Tan((a1-a0)/4)
	x0, y0, t0x, t0y := at(a0)
	x, y, t1x, t1y := at(a1)
	return x0 + k*t0x, y0 + k*t0y, x - k*t1x, y - k*t1y, x, y
}
