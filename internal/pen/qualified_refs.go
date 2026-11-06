package pen

// qualified_refs.go finds and rewrites a design's bindings to a token of an
// imported design system ("$alias:token"), the consumer-side counterpart of
// RenameVariable.

// QualifiedUse counts the nodes and local variables that bind to a token.
type QualifiedUse struct{ Nodes, Variables int }

// Total is the number of places the token is bound.
func (u QualifiedUse) Total() int { return u.Nodes + u.Variables }

// ImportAliases lists the aliases under which d imports the document at path.
func (d *Document) ImportAliases(path string) []string {
	path = canonicalDocumentPath(path)
	var aliases []string
	for _, alias := range sortedKeys(d.Imports) {
		if canonicalDocumentPath(d.ImportPath(alias)) == path {
			aliases = append(aliases, alias)
		}
	}
	return aliases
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
		mapped = MapVariableRefs(value, func(name string) string {
			if name != from {
				return name
			}
			hit = true
			return to
		})
		return mapped, hit
	}
	d.EachNode(func(n *Node) bool {
		if n.Props == nil {
			return true
		}
		if props, hit := remap(n.Props); hit {
			use.Nodes++
			if write {
				n.Props = props.(map[string]any)
			}
		}
		return true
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
