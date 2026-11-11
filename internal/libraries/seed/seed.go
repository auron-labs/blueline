// Package seed is the starter component library that ships inside Maquette: a
// shadcn-style kit (original artwork, the same CSS-variable contract) users
// install on demand into their library store.
package seed

import _ "embed"

const (
	// StarterID is the starter's fixed library id, so it is recognisable in the
	// store and in vendored copies.
	StarterID = "5d7a1c0e-3b2f-4e61-9a4d-0c5e8f1b7a22"
	// StarterKey is the name agents pass to create_library {starter}.
	StarterKey = "shadcn"
	// Name and Description are the starter's library metadata.
	Name        = "Starter UI (shadcn-style)"
	Description = "Button, Input, Card, Badge, Checkbox, Switch, Tabs and Dialog on shadcn/ui's colour, radius and font contract, with light and dark defaults."
	// FileName is the library document's file name; it fixes the vendored slug.
	FileName = "starter-ui.lib.mqt"
)

//go:embed starter-ui.lib.mqt
var starter []byte

// Starter is the embedded library document.
func Starter() []byte { return append([]byte(nil), starter...) }
