// Package rgba is the 8-bit sRGB colour the document format stores as hex:
// parsing and writing it, reading CSS colours into it, and the colour maths
// that checks and metrics need.
package rgba

import (
	"math"

	"github.com/mazznoer/csscolorparser"
)

// Color is an RGBA colour with 8-bit channels.
type Color struct{ R, G, B, A uint8 }

// ParseHex reads #RGB, #RGBA, #RRGGBB or #RRGGBBAA; the leading # is optional
// and a missing alpha is opaque. It does not allocate, because every colour of
// every node passes through it on each paint.
func ParseHex(s string) (Color, bool) {
	if len(s) > 0 && s[0] == '#' {
		s = s[1:]
	}
	var v [4]uint8
	v[3] = 255
	switch len(s) {
	case 3, 4:
		for i := range len(s) {
			d, ok := hexDigit(s[i])
			if !ok {
				return Color{}, false
			}
			v[i] = d * 17
		}
	case 6, 8:
		for i := 0; i < len(s); i += 2 {
			hi, ok1 := hexDigit(s[i])
			lo, ok2 := hexDigit(s[i+1])
			if !ok1 || !ok2 {
				return Color{}, false
			}
			v[i/2] = hi<<4 | lo
		}
	default:
		return Color{}, false
	}
	return Color{v[0], v[1], v[2], v[3]}, true
}

func hexDigit(c byte) (uint8, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// NormalizeHex rewrites a hex colour written with its leading # in the form
// Hex writes; ok is false for anything else.
func NormalizeHex(s string) (string, bool) {
	if len(s) == 0 || s[0] != '#' {
		return "", false
	}
	c, ok := ParseHex(s)
	if !ok {
		return "", false
	}
	return c.Hex(), true
}

// Hex writes the colour as upper-case #RRGGBB, or #RRGGBBAA when it is not
// opaque. Documents, tokens and exports all store colours this way.
func (c Color) Hex() string {
	const digits = "0123456789ABCDEF"
	channels := [4]uint8{c.R, c.G, c.B, c.A}
	n := 4
	if c.A == 255 {
		n = 3
	}
	b := make([]byte, 1, 9)
	b[0] = '#'
	for _, v := range channels[:n] {
		b = append(b, digits[v>>4], digits[v&15])
	}
	return string(b)
}

// Opaque is the colour with full alpha.
func (c Color) Opaque() Color {
	c.A = 255
	return c
}

// WithAlpha is the colour with alpha, a fraction of one.
func (c Color) WithAlpha(alpha float64) Color {
	c.A = Channel(alpha)
	return c
}

// Channel converts a fraction of one to an 8-bit channel, clamping it.
func Channel(v float64) uint8 { return uint8(math.Round(max(0, min(1, v)) * 255)) }

func (c Color) css() csscolorparser.Color {
	return csscolorparser.Color{R: float64(c.R) / 255, G: float64(c.G) / 255, B: float64(c.B) / 255, A: float64(c.A) / 255}
}

// OKLCH converts the colour to OKLCH: lightness 0 to 1, chroma (about 0.4 at
// most) and hue in degrees from 0 to 360. Hue means nothing at a chroma near 0.
func (c Color) OKLCH() (l, chroma, hue float64) {
	v := c.css().Oklch()
	hue = math.Mod(v[2]*180/math.Pi+360, 360)
	return v[0], v[1], hue
}

// Over is the colour painted over an opaque backdrop: what shows through
// its alpha is the backdrop.
func (c Color) Over(backdrop Color) Color {
	a := float64(c.A) / 255
	mix := func(f, b uint8) uint8 { return uint8(math.Round(float64(f)*a + float64(b)*(1-a))) }
	return Color{mix(c.R, backdrop.R), mix(c.G, backdrop.G), mix(c.B, backdrop.B), 255}
}

// luminance is the WCAG relative luminance of the colour, ignoring alpha.
func (c Color) luminance() float64 {
	lin := c.css().LinearRgb()
	return 0.2126*lin[0] + 0.7152*lin[1] + 0.0722*lin[2]
}

// Contrast is the WCAG contrast ratio between two opaque colours, from 1 to 21.
func Contrast(a, b Color) float64 {
	la, lb := a.luminance(), b.luminance()
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}
