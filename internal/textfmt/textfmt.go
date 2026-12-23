// Package textfmt formats text for people to read.
package textfmt

// Truncate shortens s to at most limit runes, adding an ellipsis when it had
// to cut something.
func Truncate(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}
