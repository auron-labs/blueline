// Package looks is the starter looks that ship inside Blueline: complete
// design systems an agent may start a project from and then make its own.
// Each is a design system document built in Blueline; its title is the
// look's name and its overview says what it is for.
package looks

import (
	"blueline/internal/ble"
	"bytes"
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

//go:embed *.lib.ble
var files embed.FS

// Look is one bundled design system.
type Look struct {
	Name    string
	Summary string // the overview's first line
	data    []byte
}

// All is every bundled look, in file name order.
var All = load()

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
		summary, _, _ := strings.Cut(system.Overview, "\n")
		all = append(all, Look{Name: system.Title, Summary: summary, data: data})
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
	for _, l := range All {
		if strings.EqualFold(l.Name, name) {
			return l, true
		}
	}
	return Look{}, false
}

// Document is a fresh copy of the look's design system.
func (l Look) Document() *ble.Document { return mustParse(l.Name, l.data) }
