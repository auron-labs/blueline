package ble

// qualified_refs.go finds and rewrites a design's bindings to a token of an
// imported design system ("$alias:token"), the consumer-side counterpart of
// RenameVariable.

import (
	"blueline/internal/docpath"
	"slices"
	"strings"
)

// QualifiedUse counts where a design binds to one qualified token reference.
type QualifiedUse struct{ Nodes, Variables int }

// Total returns the number of bindings counted.
func (u QualifiedUse) Total() int { return u.Nodes + u.Variables }

// ImportAliases returns the aliases under which the document imports the file
// at path.
func (d *Document) ImportAliases(path string) []string {
	path = docpath.Canonical(path)
	var aliases []string
	for _, alias := range sortedKeys(d.Imports) {
		if docpath.Canonical(d.ImportPath(alias)) == path {
			aliases = append(aliases, alias)
		}
	}
	return aliases
}

// RefsInto lists the ids d's layers instance through the import alias, each
// once, descendant overrides included.
func (d *Document) RefsInto(alias string) []string {
	var ids []string
	d.EachNode(func(n *Node) bool {
		anyComponentRef(n.props, func(ref string) bool {
			if id, ok := strings.CutPrefix(ref, alias+":"); ok && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
			return false
		})
		return true
	})
	return ids
}

// QualifiedUses counts where d binds to "$alias:token", including component
// instance overrides.
func (d *Document) QualifiedUses(alias, token string) QualifiedUse {
	return d.mapQualifiedRefs(alias+":"+token, "", false)
}

// RenameQualifiedRefs rewrites every "$alias:from" binding to "$alias:to" and
// reports what it changed. Names are not validated: the caller renamed the
// token in the library it belongs to.
func (d *Document) RenameQualifiedRefs(alias, from, to string) QualifiedUse {
	return d.mapQualifiedRefs(alias+":"+from, alias+":"+to, true)
}

func (d *Document) mapQualifiedRefs(from, to string, write bool) QualifiedUse {
	var use QualifiedUse
	remap := func(value any) (mapped any, hit bool) {
		if !AnyVariableRef(value, func(name string) bool { return name == from }) {
			return value, false
		}
		if write {
			value = MapVariableRefs(value, func(name string) string {
				if name == from {
					return to
				}
				return name
			})
		}
		return value, true
	}
	// A layer counts once, however many breakpoints override it.
	counted := map[string]bool{}
	d.eachStyled(func(n *Node) {
		if n.props == nil {
			return
		}
		if props, hit := remap(n.props); hit {
			if !counted[n.ID] {
				counted[n.ID] = true
				use.Nodes++
			}
			if write {
				n.SetProps(props.(map[string]any))
			}
		}
	})
	for _, variable := range d.Variables {
		if variable == nil {
			continue
		}
		if value, hit := remap(variable.Value); hit {
			use.Variables++
			if write {
				variable.Value = value
			}
		}
	}
	return use
}
