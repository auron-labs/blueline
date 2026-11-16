package icons

import "strings"

// iconSynonyms names the icon to suggest for a common name other libraries use
// that has no Lucide match by text. They are only suggestions, never aliases.
var iconSynonyms = map[string]string{"history": "clock"}

// Similar suggests icons for a name that is not one, trying its first
// word when no icon contains the whole name.
func Similar(lib *Library, name string) []string {
	if similar := Search(lib, name, 3); len(similar) > 0 {
		return similar
	}
	if synonym, ok := iconSynonyms[Canonical(name)]; ok {
		if similar := Search(lib, synonym, 3); len(similar) > 0 {
			return similar
		}
	}
	first, _, _ := strings.Cut(Canonical(name), "-")
	return Search(lib, first, 3)
}
