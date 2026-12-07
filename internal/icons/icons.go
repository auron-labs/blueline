// Package icons resolves `icon` nodes to Iconify artwork. A node's `library`
// is an Iconify icon set prefix and its `icon` a name in that set; together
// they are the Iconify name "library:icon". Artwork is loaded into memory by
// the session; this package never fetches it.
package icons

import (
	"fmt"

	"github.com/auron-labs/mygo/ui"
)

// DefaultLibrary is the icon set an icon node without a `library` draws from.
const DefaultLibrary = "lucide"

// Ref is a validated icon set and name.
type Ref struct {
	name string // the Iconify name, "prefix:icon"
}

// Resolve validates an icon node's set and name. When they cannot name an
// Iconify icon it returns why, worded for the person fixing the node.
func Resolve(library, icon string) (Ref, string) {
	if library == "" {
		library = DefaultLibrary
	}
	if icon == "" {
		return Ref{}, "no icon name is set"
	}
	if !validIconifyPart(library) {
		return Ref{}, fmt.Sprintf("%q is not an Iconify icon set: use its prefix, such as lucide or mdi", library)
	}
	if !validIconifyPart(icon) {
		return Ref{}, fmt.Sprintf("%q is not an Iconify icon name: use lowercase letters, digits and single hyphens", icon)
	}
	return Ref{library + ":" + icon}, ""
}

// Lookup returns the loaded SVG for an icon node's set and name, or why there
// is none.
func Lookup(library, icon string) (*ui.SVG, string) {
	ref, problem := Resolve(library, icon)
	if problem != "" {
		return nil, problem
	}
	if svg := ref.SVG(); svg != nil {
		return svg, ""
	}
	return nil, iconifyProblem(ref.name, ref.IconifyStatus())
}

// SVG returns the loaded artwork, or nil while it is not loaded.
func (r Ref) SVG() *ui.SVG {
	if artwork := r.iconifyArtwork(); artwork != nil {
		return artwork.svg
	}
	return nil
}

// Drawing is an icon's shapes and the view box they are drawn in.
// PreserveColors says the artwork's palette is part of the icon rather than the
// node ink, and UsesCurrentColor says some of it follows the node ink.
type Drawing struct {
	ViewBox          string
	Inner            string
	PreserveColors   bool
	UsesCurrentColor bool
}

// Drawing returns the shapes of a resolved icon; ok is false until its artwork
// is loaded.
func (r Ref) Drawing() (Drawing, bool) {
	if artwork := r.iconifyArtwork(); artwork != nil {
		return artwork.drawing, true
	}
	return Drawing{}, false
}

// Name is the icon's Iconify name, "prefix:icon".
func (r Ref) Name() string { return r.name }
