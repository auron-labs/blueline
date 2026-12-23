// Package looks is the starter looks that ship inside Blueline: complete
// design systems a project may start from and then make its own. Each is a
// design system document built in Blueline; its title is the look's name and
// its overview opens with "Starter look for <what it is for>:".
//
// thumbs holds each look's sample screen (testdata) rendered small.
package looks

//go:generate go run ../../../cmd/blueline-cli export testdata/Datum.ble --node frame-1 --scale 0.4 -o thumbs/Datum.png
//go:generate go run ../../../cmd/blueline-cli export testdata/Duplex.ble --node frame-1 --scale 0.4 -o thumbs/Duplex.png
//go:generate go run ../../../cmd/blueline-cli export testdata/Glasshouse.ble --node frame-1 --scale 0.4 -o thumbs/Glasshouse.png
//go:generate go run ../../../cmd/blueline-cli export testdata/Kanton.ble --node frame-1 --scale 0.4 -o thumbs/Kanton.png
//go:generate go run ../../../cmd/blueline-cli export testdata/Pebble.ble --node frame-1 --scale 0.4 -o thumbs/Pebble.png
//go:generate go run ../../../cmd/blueline-cli export testdata/Switchboard.ble --node frame-1 --scale 0.4 -o thumbs/Switchboard.png

import (
	"blueline/internal/ble"
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"strings"
	"sync"
)

//go:embed *.lib.ble thumbs/*.png
var files embed.FS

// Look is one bundled design system.
type Look struct {
	Name    string
	Summary string // what it is for, as "For operations tools people keep open all day"
	Kind    string // the same in a word, as "Operations"
	data    []byte
}

// kinds names each look's purpose in a word.
var kinds = map[string]string{
	"Datum": "Engineering", "Duplex": "Listings", "Glasshouse": "Consumer",
	"Kanton": "Information", "Pebble": "Everyday", "Switchboard": "Operations",
}

// All is every bundled look, in file name order. They are read on first use,
// not when a binary that may never show them starts.
var All = sync.OnceValue(load)

func load() []Look {
	names, err := fs.Glob(files, "*.lib.ble")
	if err != nil {
		panic(err)
	}
	all := make([]Look, 0, len(names))
	for _, name := range names {
		data, err := files.ReadFile(name)
		if err != nil {
			panic(err)
		}
		system := mustParse(name, data).DesignSystem()
		purpose, _, ok := strings.Cut(strings.TrimPrefix(system.Overview, "Starter look for "), ":")
		if !ok || purpose == system.Overview {
			panic(fmt.Sprintf("bundled look %s: the overview does not open with \"Starter look for ...:\"", name))
		}
		kind, ok := kinds[system.Title]
		if !ok {
			panic(fmt.Sprintf("bundled look %s has no kind", name))
		}
		all = append(all, Look{Name: system.Title, Summary: "For " + purpose, Kind: kind, data: data})
	}
	return all
}

func mustParse(name string, data []byte) *ble.Document {
	doc, err := ble.Parse(bytes.NewReader(data), "")
	if err != nil || doc.DesignSystem() == nil {
		panic(fmt.Sprintf("bundled look %s is not a design system: %v", name, err))
	}
	return doc
}

// Lookup finds a look by name, ignoring case.
func Lookup(name string) (Look, bool) {
	for _, l := range All() {
		if strings.EqualFold(l.Name, name) {
			return l, true
		}
	}
	return Look{}, false
}

// Thumbnail is a PNG of the look's sample screen.
func (l Look) Thumbnail() []byte {
	data, err := files.ReadFile("thumbs/" + l.Name + ".png")
	if err != nil {
		panic(fmt.Sprintf("bundled look %s has no thumbnail: %v", l.Name, err))
	}
	return data
}

// Document is a fresh copy of the look's design system.
func (l Look) Document() *ble.Document { return mustParse(l.Name, l.data) }
