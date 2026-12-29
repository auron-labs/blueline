package fonts

// families.go reads CSS font-family lists and decides which families the
// text engine can show. Availability comes from the engine's own family
// list, the one the renderer resolves families against.

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/auron-labs/mygo/ui"
	"github.com/tdewolff/parse/v2"
	"github.com/tdewolff/parse/v2/css"
)

// Families returns the family names of a CSS font-family list, unquoted and in
// order. A quoted name may contain commas.
func Families(value string) []string {
	var families []string
	var name strings.Builder
	flush := func() {
		if f := strings.TrimSpace(name.String()); f != "" {
			families = append(families, f)
		}
		name.Reset()
	}
	lexer := css.NewLexer(parse.NewInputString(value))
	for {
		tt, data := lexer.Next()
		if tt == css.ErrorToken {
			flush()
			return families
		}
		switch tt { //nolint:exhaustive // every other token is part of a name
		case css.CommaToken:
			flush()
		case css.StringToken:
			name.WriteString(unquote(string(data)))
		case css.WhitespaceToken:
			name.WriteByte(' ')
		default:
			name.Write(data)
		}
	}
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return strings.Trim(s, `"'`)
}

// cssGeneric are CSS's generic family keywords.
var cssGeneric = map[string]bool{
	"serif": true, "sans-serif": true, "monospace": true, "cursive": true, "fantasy": true, "math": true,
	"emoji": true, "fangsong": true, "system-ui": true, "ui-serif": true, "ui-sans-serif": true,
	"ui-monospace": true, "ui-rounded": true,
}

// IsGeneric reports whether family is one of CSS's generic family keywords.
func IsGeneric(family string) bool { return cssGeneric[strings.ToLower(strings.TrimSpace(family))] }

// NamesNoFace reports whether family is a generic keyword or a system font
// alias, such as -apple-system, neither of which names a face.
func NamesNoFace(family string) bool {
	key := strings.ToLower(strings.TrimSpace(family))
	return cssGeneric[key] || key == "-apple-system" || key == "blinkmacsystemfont"
}

// engineGeneric are the generic names the text engine resolves to a font of
// its own. Other generic keywords, such as cursive, it does not.
var engineGeneric = map[string]bool{
	"system-ui": true, "ui-sans-serif": true, "-apple-system": true, "blinkmacsystemfont": true,
	"sans-serif": true, "serif": true, "ui-serif": true, "monospace": true, "ui-monospace": true,
}

var installed struct {
	sync.Mutex
	set map[string]bool
}

var generation atomic.Uint64

// Generation changes whenever a font is registered, which can change how text
// already shaped would shape now.
func Generation() uint64 { return generation.Load() }

// installedFamilies lists the text engine's families by lowercased name. The
// engine caches its own list until a font is registered, so this snapshot
// matches what it will render; registering a font drops the snapshot.
func installedFamilies() map[string]bool {
	installed.Lock()
	defer installed.Unlock()
	if installed.set == nil {
		installed.set = map[string]bool{}
		for _, f := range ui.FontFamilies() {
			installed.set[strings.ToLower(f.Name)] = true
		}
	}
	return installed.set
}

// register adds a font to the text engine under family. The engine has no way
// to unregister, so a font stays loaded for the rest of the run.
func register(data []byte, family string) error {
	if err := ui.RegisterFont(data, family); err != nil {
		return fmt.Errorf("register font %s: %w", family, err)
	}
	keepSource(data, family)
	installed.Lock()
	installed.set = nil
	installed.Unlock()
	generation.Add(1)
	return nil
}

// Available reports whether the renderer can show family: an installed family,
// one of the engine's generic names, or none at all (the theme font).
func Available(family string) bool {
	key := strings.ToLower(strings.TrimSpace(family))
	return key == "" || engineGeneric[key] || installedFamilies()[key]
}

// ResolveFamily is the family to look up and fetch for a requested one: the
// family itself when installed, since Inter's own variable build installs as
// "Inter Variable", else its plain name, which is how Google Fonts and the
// bundled Inter know it.
func ResolveFamily(family string) string {
	if Available(family) {
		return family
	}
	return baseFamily(family)
}

// Missing returns the requested family of a font-family value when the machine
// has none of its families, so text falls back to the system font. A later
// installed family in the list renders in its place, so it is not reported.
func Missing(value string) (family string, missing bool) {
	list := Families(value)
	if len(list) == 0 || Available(ResolveFamily(list[0])) {
		return "", false
	}
	for _, f := range list[1:] {
		if installedFamilies()[strings.ToLower(f)] {
			return "", false
		}
	}
	return list[0], true
}

// MissingFamilies returns the families, without repeats, that the font-family
// values request and the machine lacks.
func MissingFamilies(values []string) []string {
	var families []string
	seen := map[string]bool{}
	for _, value := range values {
		family, ok := Missing(value)
		if key := strings.ToLower(family); ok && !seen[key] {
			seen[key] = true
			families = append(families, family)
		}
	}
	return families
}
