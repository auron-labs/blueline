package ble

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	cssColorFunc    = regexp.MustCompile(`^(rgba?|hsla?|oklch|oklab|color)\(\s*(.*?)\s*\)$`)
	cssBareHSL      = regexp.MustCompile(`^[\d.]+(deg)?\s+[\d.]+%\s+[\d.]+%(\s*/\s*[\d.]+%?)?$`)
	cssNamedColours = map[string]string{"transparent": "#00000000", "white": "#FFFFFF", "black": "#000000"}
)

// ParseCSSColor converts a CSS colour (hex, rgb(), hsl(), oklch(), oklab(),
// color(srgb ...), a bare "H S% L%" triplet, or white/black/transparent) to
// #RRGGBB or #RRGGBBAA. oklab() and color(srgb ...) are how browsers report a
// computed color-mix().
func ParseCSSColor(text string) (string, bool) {
	text = strings.ToLower(strings.TrimSpace(text))
	if named, ok := cssNamedColours[text]; ok {
		return named, true
	}
	if strings.HasPrefix(text, "#") {
		hex, err := TokenHex(text)
		return hex, err == nil
	}
	var fn string
	args := text
	if m := cssColorFunc.FindStringSubmatch(text); m != nil {
		fn, args = m[1], m[2]
	} else if cssBareHSL.MatchString(text) {
		fn = "hsl"
	} else {
		return "", false
	}
	fields := strings.FieldsFunc(args, func(r rune) bool { return r == ',' || r == '/' || r == ' ' || r == '\t' })
	if fn == "color" {
		if len(fields) == 0 || fields[0] != "srgb" {
			return "", false
		}
		fields = fields[1:]
	}
	if len(fields) != 3 && len(fields) != 4 {
		return "", false
	}
	alpha := 1.0
	if len(fields) == 4 {
		v, ok := cssFraction(fields[3], 1)
		if !ok {
			return "", false
		}
		alpha = v
	}
	var r, g, b float64
	var ok bool
	switch {
	case strings.HasPrefix(fn, "rgb"):
		r, g, b, ok = cssRGBChannels(fields)
	case strings.HasPrefix(fn, "hsl"):
		r, g, b, ok = cssHSLChannels(fields)
	case fn == "color":
		r, g, b, ok = cssSRGBChannels(fields)
	case fn == "oklab":
		r, g, b, ok = cssOKLabChannels(fields)
	default:
		r, g, b, ok = cssOKLCHChannels(fields)
	}
	if !ok {
		return "", false
	}
	out := fmt.Sprintf("#%02X%02X%02X", cssByte(r), cssByte(g), cssByte(b))
	if cssByte(alpha) != 255 {
		out += fmt.Sprintf("%02X", cssByte(alpha))
	}
	return out, true
}

func cssByte(v float64) int { return int(math.Round(math.Max(0, math.Min(1, v)) * 255)) }

// cssFraction reads a percentage, or a number out of scale, as a fraction of
// one. "none" is zero.
func cssFraction(field string, scale float64) (float64, bool) {
	if field == "none" {
		return 0, true
	}
	if pct, found := strings.CutSuffix(field, "%"); found {
		v, err := strconv.ParseFloat(pct, 64)
		return v / 100, err == nil
	}
	v, err := strconv.ParseFloat(field, 64)
	return v / scale, err == nil
}

func cssRGBChannels(fields []string) (r, g, b float64, ok bool) {
	var c [3]float64
	for i := range c {
		v, valid := cssFraction(fields[i], 255)
		if !valid {
			return 0, 0, 0, false
		}
		c[i] = v
	}
	return c[0], c[1], c[2], true
}

// cssSRGBChannels reads color(srgb r g b), whose channels run from 0 to 1.
func cssSRGBChannels(fields []string) (r, g, b float64, ok bool) {
	var c [3]float64
	for i := range c {
		v, valid := cssFraction(fields[i], 1)
		if !valid {
			return 0, 0, 0, false
		}
		c[i] = v
	}
	return c[0], c[1], c[2], true
}

func cssAngle(field string) (float64, bool) {
	if field == "none" {
		return 0, true
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(field, "deg"), 64)
	return math.Mod(math.Mod(v, 360)+360, 360), err == nil
}

func cssHSLChannels(fields []string) (r, g, b float64, ok bool) {
	h, validH := cssAngle(fields[0])
	s, validS := cssFraction(strings.TrimSuffix(fields[1], "%")+"%", 1)
	l, validL := cssFraction(strings.TrimSuffix(fields[2], "%")+"%", 1)
	if !validH || !validS || !validL {
		return 0, 0, 0, false
	}
	a := s * math.Min(l, 1-l)
	channel := func(n float64) float64 {
		k := math.Mod(n+h/30, 12)
		return l - a*math.Max(-1, math.Min(math.Min(k-3, 9-k), 1))
	}
	return channel(0), channel(8), channel(4), true
}

func cssOKLCHChannels(fields []string) (r, g, b float64, ok bool) {
	l, validL := cssFraction(fields[0], 1)
	c, validC := cssFraction(fields[1], 1)
	if strings.HasSuffix(fields[1], "%") {
		c *= 0.4 // 100% chroma is 0.4
	}
	h, validH := cssAngle(fields[2])
	if !validL || !validC || !validH {
		return 0, 0, 0, false
	}
	r, g, b = oklabToSRGB(l, c*math.Cos(h*math.Pi/180), c*math.Sin(h*math.Pi/180))
	return r, g, b, true
}

func cssOKLabChannels(fields []string) (r, g, b float64, ok bool) {
	l, validL := cssFraction(fields[0], 1)
	a, validA := cssFraction(fields[1], 1)
	bb, validB := cssFraction(fields[2], 1)
	if strings.HasSuffix(fields[1], "%") {
		a *= 0.4 // 100% is 0.4
	}
	if strings.HasSuffix(fields[2], "%") {
		bb *= 0.4
	}
	if !validL || !validA || !validB {
		return 0, 0, 0, false
	}
	r, g, b = oklabToSRGB(l, a, bb)
	return r, g, b, true
}

func oklabToSRGB(l, a, bb float64) (r, g, b float64) {
	cube := func(v float64) float64 { return v * v * v }
	lc := cube(l + 0.3963377774*a + 0.2158037573*bb)
	mc := cube(l - 0.1055613458*a - 0.0638541728*bb)
	sc := cube(l - 0.0894841775*a - 1.2914855480*bb)
	gamma := func(v float64) float64 {
		if v <= 0.0031308 {
			return 12.92 * v
		}
		return 1.055*math.Pow(v, 1/2.4) - 0.055
	}
	return gamma(4.0767416621*lc - 3.3077115913*mc + 0.2309699292*sc),
		gamma(-1.2684380046*lc + 2.6097574011*mc - 0.3413193965*sc),
		gamma(-0.0041960863*lc - 0.7034186147*mc + 1.7076147010*sc)
}

// OKLCH converts an 8-bit sRGB colour to OKLCH: lightness 0 to 1, chroma
// (about 0.4 at most) and hue in degrees. It is the inverse of the oklch()
// parsing above.
func OKLCH(r, g, b uint8) (l, c, h float64) {
	linear := func(v uint8) float64 {
		f := float64(v) / 255
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	lr, lg, lb := linear(r), linear(g), linear(b)
	lc := math.Cbrt(0.4122214708*lr + 0.5363325363*lg + 0.0514459929*lb)
	mc := math.Cbrt(0.2119034982*lr + 0.6806995451*lg + 0.1073969566*lb)
	sc := math.Cbrt(0.0883024619*lr + 0.2817188376*lg + 0.6299787005*lb)
	l = 0.2104542553*lc + 0.7936177850*mc - 0.0040720468*sc
	a := 1.9779984951*lc - 2.4285922050*mc + 0.4505937099*sc
	bb := 0.0259040371*lc + 0.7827717662*mc - 0.8086757660*sc
	h = math.Mod(math.Atan2(bb, a)*180/math.Pi+360, 360)
	return l, math.Hypot(a, bb), h
}
