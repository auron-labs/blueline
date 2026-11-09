package editor

// fonts.go reports font families a design asks for that this machine does
// not have. Availability comes from the text engine's own family list, the
// one the renderer resolves families against.

import (
	"fmt"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"penpoc/internal/pen"
)

var (
	installedMu  sync.Mutex
	installedSet map[string]bool
)

// installedFonts lists the text engine's families by lowercased name. The
// engine caches its own list until a font is registered, so this snapshot
// matches what it will render; registering a font drops the snapshot.
func installedFonts() map[string]bool {
	installedMu.Lock()
	defer installedMu.Unlock()
	if installedSet == nil {
		installedSet = map[string]bool{}
		for _, f := range ui.FontFamilies() {
			installedSet[strings.ToLower(f.Name)] = true
		}
	}
	return installedSet
}

// genericFonts are the family names the text engine maps to a system font.
var genericFonts = map[string]bool{
	"": true, "system-ui": true, "ui-sans-serif": true, "-apple-system": true, "blinkmacsystemfont": true,
	"sans-serif": true, "serif": true, "ui-serif": true, "monospace": true, "ui-monospace": true,
}

// fontAvailable reports whether the renderer can show family, an installed
// family or one of the engine's generic names.
func fontAvailable(family string) bool {
	key := strings.ToLower(strings.TrimSpace(family))
	return genericFonts[key] || installedFonts()[key]
}

// fontStack splits a fontFamily value into its families, in order.
func fontStack(value string) []string {
	var stack []string
	for _, f := range strings.Split(value, ",") {
		if f = strings.Trim(strings.TrimSpace(f), `"'`); f != "" {
			stack = append(stack, f)
		}
	}
	return stack
}

// missingFont returns the requested family of a fontFamily value when the
// machine lacks it, so text falls back to another font.
func missingFont(value string) (family string, missing bool) {
	stack := fontStack(value)
	if len(stack) == 0 || fontAvailable(stack[0]) {
		return "", false
	}
	return stack[0], true
}

// fontFallbackName names the font shown in place of a missing family: the
// next available family of the stack, else the system font.
func fontFallbackName(value string) string {
	for _, f := range fontStack(value)[1:] {
		if fontAvailable(f) && !genericFonts[strings.ToLower(f)] {
			return f
		}
	}
	return "the system font"
}

func fontNotInstalledNote(value string) string {
	return "Not installed. Showing " + fontFallbackName(value) + "."
}

// missingFontUse is a missing family and the layers that use it.
type missingFontUse struct {
	Family  string
	NodeIDs []string
}

func (u missingFontUse) summary() string {
	if len(u.NodeIDs) == 1 {
		return u.Family + " · 1 layer"
	}
	return fmt.Sprintf("%s · %d layers", u.Family, len(u.NodeIDs))
}

// missingFontsIn lists the missing families among a document's font uses,
// merging values that request the same family.
func missingFontsIn(uses []pen.FontUse) []missingFontUse {
	var missing []missingFontUse
	index := map[string]int{}
	for _, u := range uses {
		family, ok := missingFont(u.Family)
		if !ok {
			continue
		}
		i, seen := index[strings.ToLower(family)]
		if !seen {
			i = len(missing)
			index[strings.ToLower(family)] = i
			missing = append(missing, missingFontUse{Family: family})
		}
		missing[i].NodeIDs = append(missing[i].NodeIDs, u.NodeIDs...)
	}
	return missing
}

// missingFontFamilies returns the families, without repeats, that the
// fontFamily values request and the machine lacks.
func missingFontFamilies(values []string) []string {
	var families []string
	seen := map[string]bool{}
	for _, value := range values {
		family, ok := missingFont(value)
		if key := strings.ToLower(family); ok && !seen[key] {
			seen[key] = true
			families = append(families, family)
		}
	}
	return families
}
