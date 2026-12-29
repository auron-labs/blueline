package rgba

import (
	"regexp"
	"strings"

	"github.com/mazznoer/csscolorparser"
)

// cssBareHSL is the "H S% L%" triplet that shadcn-style themes keep in custom
// properties and wrap in hsl() where they use them.
var cssBareHSL = regexp.MustCompile(`^[\d.]+(deg)?\s+[\d.]+%\s+[\d.]+%(\s*/\s*[\d.]+%?)?$`)

// cssNamed are the only colour keywords read as colours. Other named colours
// are not, so a custom property holding a word stays a string.
var cssNamed = map[string]bool{"transparent": true, "white": true, "black": true}

// ParseCSS reads a CSS colour: hex, a colour function such as rgb(), hsl(),
// oklch(), oklab() or color(srgb ...), a bare "H S% L%" triplet, or
// white, black or transparent. oklab() and color(srgb ...) are how browsers
// report a computed color-mix().
func ParseCSS(text string) (Color, bool) {
	text = strings.ToLower(strings.TrimSpace(text))
	if cssBareHSL.MatchString(text) {
		text = "hsl(" + text + ")"
	} else if !strings.ContainsAny(text, "#(") && !cssNamed[text] {
		return Color{}, false
	}
	return parse(text)
}

// ParseStylesheet is ParseCSS with every colour keyword, such as "teal", as
// markup from other tools writes them.
func ParseStylesheet(text string) (Color, bool) {
	name := strings.ToLower(strings.TrimSpace(text))
	if strings.Trim(name, "abcdefghijklmnopqrstuvwxyz") == "" {
		return parse(name)
	}
	return ParseCSS(text)
}

func parse(text string) (Color, bool) {
	c, err := csscolorparser.Parse(text)
	if err != nil {
		return Color{}, false
	}
	r, g, b, a := c.RGBA255()
	return Color{r, g, b, a}, true
}
