package session

// fonts.go reports font families a design asks for that this machine does
// not have. Availability comes from the text engine's own family list, the
// one the renderer resolves families against.

import (
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"fmt"
	"strings"
	"sync"

	"github.com/auron-labs/mygo/ui"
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

func fontStack(value string) []string {
	var stack []string
	for _, f := range strings.Split(value, ",") {
		if f = strings.Trim(strings.TrimSpace(f), `"'`); f != "" {
			stack = append(stack, f)
		}
	}
	return stack
}

// resolveFamily is the family to look up and fetch for a requested one: the
// family itself when installed, since Inter's own variable build installs as
// "Inter Variable", else its plain name, which is how Google Fonts and the
// bundled Inter know it.
func resolveFamily(family string) string {
	if fontAvailable(family) {
		return family
	}
	return fonts.BaseFamily(family)
}

// MissingFont returns the requested family of a fontFamily value when the
// machine has none of its families, so text falls back to the system font.
// A later installed family in the stack renders in its place, so it is not
// reported.
func MissingFont(value string) (family string, missing bool) {
	stack := fontStack(value)
	if len(stack) == 0 || fontAvailable(resolveFamily(stack[0])) {
		return "", false
	}
	for _, f := range stack[1:] {
		if installedFonts()[strings.ToLower(f)] {
			return "", false
		}
	}
	return stack[0], true
}

// MissingFontUse records one font family the document asks for that is not
// installed, and the ids of the layers using it.
type MissingFontUse struct {
	Family  string
	NodeIDs []string
}

// Summary renders the use for display, e.g. "Inter · 3 layers".
func (u MissingFontUse) Summary() string {
	if len(u.NodeIDs) == 1 {
		return u.Family + " · 1 layer"
	}
	return fmt.Sprintf("%s · %d layers", u.Family, len(u.NodeIDs))
}

// missingFontsIn lists the missing families among a document's font uses,
// merging values that request the same family.
func missingFontsIn(uses []ble.FontUse) []MissingFontUse {
	var missing []MissingFontUse
	index := map[string]int{}
	for _, u := range uses {
		family, ok := MissingFont(u.Family)
		if !ok {
			continue
		}
		i, seen := index[strings.ToLower(family)]
		if !seen {
			i = len(missing)
			index[strings.ToLower(family)] = i
			missing = append(missing, MissingFontUse{Family: family})
		}
		missing[i].NodeIDs = append(missing[i].NodeIDs, u.NodeIDs...)
	}
	return missing
}

// MissingFontFamilies returns the families, without repeats, that the
// fontFamily values request and the machine lacks.
func MissingFontFamilies(values []string) []string {
	var families []string
	seen := map[string]bool{}
	for _, value := range values {
		family, ok := MissingFont(value)
		if key := strings.ToLower(family); ok && !seen[key] {
			seen[key] = true
			families = append(families, family)
		}
	}
	return families
}
