// Package seed is the starter component libraries that ship inside Maquette,
// which users install on demand into their library store. Each is original
// artwork on the colour, radius and font contract of a public UI kit.
package seed

import (
	_ "embed"
)

// Starter is one bundled component library.
type Starter struct {
	// Key is the name agents pass to create_library {starter}.
	Key string
	// ID is the library id, fixed so the starter is recognisable in the store
	// and in vendored copies.
	ID                string
	Name, Description string
	// Summary is the one line the dashboard offers it with.
	Summary string
	// FileName is the library document's file name; it fixes the vendored slug.
	FileName string
	tokens   []contractToken
	parts    func() []obj
	document []byte
}

//go:embed starter-ui.lib.mqt
var shadcnDocument []byte

//go:embed uiarc.lib.mqt
var uiarcDocument []byte

// Shadcn is the starter on shadcn/ui's neutral theme.
var Shadcn = Starter{
	Key:         "shadcn",
	ID:          "5d7a1c0e-3b2f-4e61-9a4d-0c5e8f1b7a22",
	Name:        "Starter UI (shadcn-style)",
	Description: "Button, Input, Card, Badge, Checkbox, Switch, Tabs and Dialog on shadcn/ui's colour, radius and font contract, with light and dark defaults.",
	Summary:     "Button, Input, Card, Badge, Checkbox, Switch, Tabs and Dialog, themed by any design system.",
	FileName:    "starter-ui.lib.mqt",
	tokens:      shadcnContract,
	parts:       shadcnParts,
	document:    shadcnDocument,
}

// UIArc is the starter on UIArc's foundation tokens.
var UIArc = Starter{
	Key:         "uiarc",
	ID:          "c3f0b6a4-8d1e-4a57-b2c9-6e4a7d9f1b30",
	Name:        "Starter UI (UIArc-style)",
	Description: "Button, Input, Card, Badge, Checkbox, Switch, Tabs, Dialog and Toast on UIArc's colour, radius and font tokens, with light and dark defaults.",
	Summary:     "Button, Input, Card, Badge, Checkbox, Switch, Tabs, Dialog and Toast, themed by any design system.",
	FileName:    "uiarc.lib.mqt",
	tokens:      uiarcContract,
	parts:       uiarcParts,
	document:    uiarcDocument,
}

// Starters is every bundled starter, in the order they are offered.
var Starters = []Starter{Shadcn, UIArc}

// Lookup finds a starter by its key.
func Lookup(key string) (Starter, bool) {
	for _, s := range Starters {
		if s.Key == key {
			return s, true
		}
	}
	return Starter{}, false
}

// Document is the embedded library document.
func (s Starter) Document() []byte { return append([]byte(nil), s.document...) }
