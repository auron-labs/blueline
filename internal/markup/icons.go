package markup

// icons.go rewrites the fragment identifiers inside inline icon artwork.
// SVG ids are document-global in HTML and SVG, so emitting the same icon twice
// would otherwise make every url(#id) reference the first instance.

import (
	"regexp"
	"strings"
)

var xmlIDAttribute = regexp.MustCompile(`\bid="([^"]+)"`)

func rewriteXMLIDs(inner, suffix string) string {
	matches := xmlIDAttribute.FindAllStringSubmatch(inner, -1)
	if len(matches) == 0 {
		return inner
	}
	seen := map[string]bool{}
	for _, match := range matches {
		id := match[1]
		if seen[id] {
			continue
		}
		seen[id] = true
		renamed := id + "-" + suffix
		inner = strings.ReplaceAll(inner, `id="`+id+`"`, `id="`+renamed+`"`)
		inner = strings.ReplaceAll(inner, `url(#`+id+`)`, `url(#`+renamed+`)`)
		inner = strings.ReplaceAll(inner, `="#`+id+`"`, `="#`+renamed+`"`)
	}
	return inner
}
