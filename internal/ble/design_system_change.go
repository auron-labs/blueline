package ble

// design_system_change.go moves a design to another design system, or off one,
// keeping the look of every value the new system has no token for.

import (
	"blueline/internal/docpath"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// SystemChange is what changing a design's design system does to its values.
type SystemChange struct {
	Bound  int // values bound to tokens of the system left
	Moved  int // of those, values the new system has a token for by name
	Plain  int // values that become the plain value they show
	Linked int // component instances with no match, which stay on the system left
	// Scripts counts the script layers that become ordinary layers, because
	// their output uses a token the design can no longer name.
	Scripts  int
	Attached int // plain values bound to the first system's tokens
}

// PlanDesignSystem reports what ChangeDesignSystem would do to move the design
// to system, saved at path. The file need not exist yet.
func (w *Workspace) PlanDesignSystem(system *Document, path string) (SystemChange, error) {
	return w.Doc.Clone().changeSystem(system, docpath.Canonical(path), w.Measurer)
}

// ChangeDesignSystem moves the design to the design system at path, or with an
// empty path detaches its system, as one undo step.
//
// Values bound to tokens the new system has by name move to them; the others
// become the plain values they show in the mode of each layer. A design that
// had no system has its values that match the new system's tokens bound.
func (w *Workspace) ChangeDesignSystem(path string) (SystemChange, error) {
	var change SystemChange
	var system *Document
	label := "Detach design system"
	if path != "" {
		if w.Doc.dir == "" {
			return change, errors.New("save the design before attaching a design system")
		}
		path = docpath.Canonical(path)
		var err error
		if system, err = ReadDesignSystem(path); err != nil {
			return change, err
		}
		label = "Choose design system"
	}
	err := w.Edit(label, func(current *Document) error {
		d := current.Clone()
		first := d.DesignSystemAlias() == ""
		var err error
		if change, err = d.changeSystem(system, path, w.Measurer); err != nil {
			return err
		}
		if err := d.loadLibraries(map[string]bool{}); err != nil {
			return err
		}
		if system != nil {
			alias := d.Blueline.DesignSystemAlias
			if err := d.libErrs[alias]; err != nil {
				return fmt.Errorf("library %s: %w", alias, err)
			}
			if first {
				change.Attached = d.BindLiterals(func(Finding) bool { return true })
			}
		}
		if err := d.Validate(); err != nil {
			return err
		}
		current.ReplaceWith(d)
		return nil
	})
	return change, err
}

// BoundValues counts the values bound to tokens of the library imported as
// alias.
func (d *Document) BoundValues(alias string) int {
	n := d.BoundVariables(alias)
	for _, layer := range d.Children {
		n += layer.BoundValues(alias)
	}
	return n
}

// BoundValues is what Document.BoundValues counts in n and its descendants.
func (n *Node) BoundValues(alias string) int {
	count := 0
	visit := countBound(alias, &count)
	n.Each(func(n *Node) bool {
		eachVariableRef(n.props, visit)
		return true
	})
	return count
}

// BoundVariables is what BoundValues counts outside the layers: in the
// document's own variables and breakpoint overrides.
func (d *Document) BoundVariables(alias string) int {
	count := 0
	visit := countBound(alias, &count)
	for _, variable := range d.Variables {
		if variable != nil {
			eachVariableRef(variable.Value, visit)
		}
	}
	overrides, _ := d.overrideNodes()
	for _, n := range overrides {
		eachVariableRef(n.props, visit)
	}
	return count
}

func countBound(alias string, count *int) func(name string) {
	prefix := alias + ":"
	return func(name string) {
		if strings.HasPrefix(name, prefix) {
			*count++
		}
	}
}

// eachBinding calls fn with the name of every variable reference in the
// document's layers, breakpoint overrides and variables.
func (d *Document) eachBinding(fn func(name string)) {
	d.eachStyled(func(n *Node) {
		eachVariableRef(n.props, fn)
	})
	for _, variable := range d.Variables {
		if variable != nil {
			eachVariableRef(variable.Value, fn)
		}
	}
}

// changeSystem makes the design's system the one at path, or none when system
// is nil. d keeps the libraries it had loaded, which the values left behind are
// read from; the caller loads the new one.
func (d *Document) changeSystem(system *Document, path string, meas Measurer) (SystemChange, error) {
	var change SystemChange
	if d.Blueline == nil {
		if system == nil {
			return change, nil
		}
		d.Blueline = &BluelineMetadata{SchemaVersion: BluelineSchemaVersion}
	}
	from, to := d.Blueline.DesignSystemAlias, ""
	if system != nil {
		to = d.importAlias(path, "system")
		if to == from {
			return change, nil
		}
		rel, err := d.relativeImport(path)
		if err != nil {
			return change, err
		}
		if d.Imports == nil {
			d.Imports = map[string]string{}
		}
		d.Imports[to] = filepath.ToSlash(rel)
	}
	if from != "" {
		if err := d.leaveSystem(from, to, system, meas, &change); err != nil {
			return change, err
		}
	}
	d.Blueline.DesignSystemAlias = to
	return change, nil
}

// leaveSystem moves what the system to has by name from the system from, and
// makes the rest of from's values plain. d still names from as its system.
func (d *Document) leaveSystem(from, to string, system *Document, meas Measurer, change *SystemChange) error {
	old := d.Library(from)
	themes := ThemeSelections(d.DefaultTheme(), d.AvailableThemes())
	unmatched := func(name string) bool {
		rest, ours := strings.CutPrefix(name, from+":")
		return ours && (system == nil || system.Variables[rest] == nil)
	}
	d.eachBinding(func(name string) {
		if !strings.HasPrefix(name, from+":") {
			return
		}
		change.Bound++
		if !unmatched(name) {
			change.Moved++
		}
	})
	change.Scripts = d.bakeScripts(from, to, system, unmatched, themes, meas)
	looks := d.instanceLayers(unmatched)
	missing := d.plainLayerValues(unmatched) + d.plainVariables(unmatched, themes)
	change.Plain = max(0, change.Bound-change.Moved-missing)
	if err := d.restoreInstanceLooks(looks, unmatched); err != nil {
		return err
	}
	if system != nil {
		d.moveSystemBindings(from, to, system)
	}
	change.Linked = d.componentUses(from)
	// A font the design cannot list itself still comes with the import.
	if len(d.SystemBindings(from)) == 0 && d.keepFonts(old) {
		delete(d.Imports, from)
		if len(d.Imports) == 0 {
			d.Imports = nil
		}
	}
	d.keepAxes(old, system)
	return nil
}

// plainValue replaces the references of value that unmatched accepts with what
// they show in theme. A reference with no value stays and is counted.
func (d *Document) plainValue(value any, theme Theme, unmatched func(string) bool) (out any, replaced, missing int) {
	out = mapRefs(value, func(name string) (any, bool) {
		if !unmatched(name) {
			return nil, false
		}
		plain, err := d.Eval("$"+name, theme)
		if err != nil || plain == nil {
			missing++
			return nil, false
		}
		replaced++
		return CloneValue(plain), true
	})
	return out, replaced, missing
}

// plainLayerValues makes the unmatched values of every layer plain, read in the
// layer's own mode, and counts those with no value.
func (d *Document) plainLayerValues(unmatched func(string) bool) (missing int) {
	d.eachStyled(func(n *Node) {
		if n.props == nil {
			return
		}
		props, replaced, lost := d.plainValue(n.props, d.NodeTheme(n), unmatched)
		missing += lost
		if replaced > 0 {
			n.SetProps(props.(map[string]any))
		}
	})
	return missing
}

// ThemeSelections is base and every combination of the axes' modes over it.
func ThemeSelections(base Theme, axes map[string][]string) []Theme {
	selections := []Theme{maps.Clone(base)}
	for _, axis := range slices.Sorted(maps.Keys(axes)) {
		var next []Theme
		for _, selection := range selections {
			for _, mode := range axes[axis] {
				chosen := maps.Clone(selection)
				chosen[axis] = mode
				next = append(next, chosen)
			}
		}
		if len(next) > 0 {
			selections = next
		}
	}
	return selections
}

// plainVariables makes the unmatched values of the design's variables plain. A
// value that differs between modes keeps one entry for each, so layers bound to
// the variable look as before in all of them.
func (d *Document) plainVariables(unmatched func(string) bool, themes []Theme) (missing int) {
	base := d.DefaultTheme()
	// entries are the plain entries that stand for value where constraint holds.
	entries := func(value any, constraint map[string]any) []any {
		at := func(theme Theme) (any, int) {
			theme = maps.Clone(theme)
			for axis, mode := range constraint {
				theme[axis], _ = mode.(string)
			}
			plain, _, lost := d.plainValue(value, theme, unmatched)
			return plain, lost
		}
		entry := func(value any, theme map[string]any) any {
			out := map[string]any{"value": value}
			if len(theme) > 0 {
				out["theme"] = theme
			}
			return out
		}
		fallback, lost := at(base)
		missing += lost
		out := []any{entry(fallback, constraint)}
		varied := make([]any, 0, len(themes))
		differs := false
		for _, selection := range themes {
			plain, _ := at(selection)
			differs = differs || !sameValue(plain, fallback)
			theme := map[string]any{}
			for axis, mode := range selection {
				theme[axis] = mode
			}
			maps.Copy(theme, constraint)
			varied = append(varied, entry(plain, theme))
		}
		if differs {
			out = append(out, varied...)
		}
		return out
	}
	uses := func(value any) bool { return AnyVariableRef(value, unmatched) }
	// The values are read while the variables still name one another.
	next := map[string]any{}
	for _, name := range sortedKeys(d.Variables) {
		variable := d.Variables[name]
		if variable == nil || !uses(variable.Value) {
			continue
		}
		list, themed := variable.Value.([]any)
		if !themed {
			plain := entries(variable.Value, nil)
			if len(plain) == 1 {
				next[name] = plain[0].(map[string]any)["value"]
			} else {
				next[name] = plain
			}
			continue
		}
		var out []any
		for _, raw := range list {
			entry, ok := raw.(map[string]any)
			if !ok || !uses(entry["value"]) {
				out = append(out, raw)
				continue
			}
			constraint, _ := entry["theme"].(map[string]any)
			out = append(out, entries(entry["value"], constraint)...)
		}
		next[name] = out
	}
	for name, value := range next {
		d.Variables[name].Value = value
	}
	return missing
}

// instanceLayer is an expanded layer inside a component instance of the design,
// with its properties made plain in the mode it shows.
type instanceLayer struct {
	e     *Expanded
	ref   *Node
	path  string
	props map[string]any
}

// instanceLayers is every layer inside the design's component instances, in an
// order that changing property values does not alter.
func (d *Document) instanceLayers(unmatched func(string) bool) []instanceLayer {
	var layers []instanceLayer
	var walk func(e *Expanded)
	walk = func(e *Expanded) {
		if ref, path := e.InstanceOwner(); ref != nil {
			props, _, _ := d.plainValue(e.Node.props, d.ThemeAt(e), unmatched)
			plain, _ := props.(map[string]any)
			layers = append(layers, instanceLayer{e, ref, path, plain})
		}
		for _, child := range e.Children {
			walk(child)
		}
	}
	for _, c := range d.Children {
		if e := d.expandAuthored(c); e != nil {
			walk(e)
		}
	}
	return layers
}

// restoreInstanceLooks overrides, on each instance that no longer shows what
// it did in was, the value its component now holds for another mode. It fails
// rather than leave a layer looking different.
func (d *Document) restoreInstanceLooks(was []instanceLayer, unmatched func(string) bool) error {
	// An override inside a component changes its other instances too, which
	// the next pass sets right.
	for pass := 0; ; pass++ {
		now := d.instanceLayers(unmatched)
		differs := false
		for i, layer := range was {
			for _, property := range sortedKeys(layer.e.Node.props) {
				value := layer.props[property]
				if property == "theme" || property == "ref" || property == "descendants" || sameValue(now[i].props[property], value) {
					continue
				}
				if pass == 3 {
					return fmt.Errorf("cannot keep the look of %s in %s", layer.e.Node.ID, layer.ref.ID)
				}
				differs = true
				if err := d.overrideExpanded(now[i], property, value); err != nil {
					return fmt.Errorf("keep the look of %s: %w", layer.ref.ID, err)
				}
			}
		}
		if !differs {
			return nil
		}
	}
}

// overrideExpanded sets property of one layer of a component instance.
func (d *Document) overrideExpanded(layer instanceLayer, property string, value any) error {
	if layer.path == "" {
		layer.ref.Set(property, value)
		return nil
	}
	root := layer.e
	for range strings.SplitSeq(layer.path, "/") {
		root = root.Parent
	}
	reaches := func(key string) bool {
		target := root
		for id := range strings.SplitSeq(key, "/") {
			if target = findExpandedE(target, id); target == nil {
				return false
			}
		}
		return target == layer.e
	}
	// An override the instance already holds for the layer wins over one under
	// another spelling of its path, so change that one.
	key := layer.path
	all := layer.ref.descendantsMap()
	for _, existing := range sortedKeys(all) {
		if spec, ok := all[existing].(map[string]any); ok && spec[property] != nil && reaches(existing) {
			key = existing
		}
	}
	if !reaches(key) {
		return fmt.Errorf("two layers in it share the id %s; give them different ids first", layer.e.Source.ID)
	}
	return d.SetOverride(layer.ref, key, map[string]any{property: value})
}

// bakeScripts turns into ordinary layers the script layers that would not look
// the same once the design leaves the system from: their output uses a value
// unmatched accepts, or the script fails or, detaching, draws something else.
func (d *Document) bakeScripts(from, to string, system *Document, unmatched func(string) bool, themes []Theme, meas Measurer) int {
	if meas == nil {
		meas = EstimateMeasurer{}
	}
	var scripts []*Node
	d.EachNode(func(n *Node) bool {
		if n.Type == "script" {
			scripts = append(scripts, n)
		}
		return true
	})
	if len(scripts) == 0 {
		return 0
	}
	// after is the design as it will be, for the scripts to run against.
	after := d.Clone()
	after.plainLayerValues(unmatched)
	after.plainVariables(unmatched, themes)
	after.libs = maps.Clone(d.libs)
	if after.libs == nil {
		after.libs = map[string]*Document{}
	}
	if system != nil {
		after.moveSystemBindings(from, to, system)
		after.libs[to] = system
	}
	after.Blueline.DesignSystemAlias = to
	if after.componentUses(from) == 0 {
		delete(after.Imports, from)
		delete(after.libs, from)
	}
	baked := 0
	for _, n := range scripts {
		run := d.RunScript(n, meas)
		if run.Err != nil {
			continue
		}
		next := after.RunScript(after.FindLocal(n.ID), meas)
		uses := false
		for _, child := range run.Children {
			child.Each(func(c *Node) bool {
				uses = uses || AnyVariableRef(c.props, unmatched)
				return !uses
			})
		}
		same := next.Err == nil
		if same && system == nil {
			same = sameValue(run.Children, next.Children)
		}
		if same && !uses {
			continue
		}
		// Keeping the id keeps what refers to the layer.
		d.convertScript(n, run.Children).ID = n.ID
		baked++
	}
	return baked
}

// componentUses counts the instances of components imported as alias.
func (d *Document) componentUses(alias string) int {
	uses := 0
	d.EachNode(func(n *Node) bool {
		anyComponentRef(n.props, func(id string) bool {
			if strings.HasPrefix(id, alias+":") {
				uses++
			}
			return false
		})
		return true
	})
	return uses
}

// keepFonts lists in the design the fonts that came with a library it is about
// to stop importing, so text set in them still draws. It reports false when one
// lies outside the design's folder, where a design cannot list it.
func (d *Document) keepFonts(old *Document) bool {
	if old == nil || old.Blueline == nil {
		return true
	}
	all := true
	for _, file := range old.Blueline.Fonts {
		rel, err := filepath.Rel(docpath.Canonical(d.dir), filepath.Join(docpath.Canonical(old.dir), filepath.FromSlash(file)))
		if err != nil || !filepath.IsLocal(rel) {
			all = false
			continue
		}
		if rel = filepath.ToSlash(rel); !slices.Contains(d.Blueline.Fonts, rel) {
			d.Blueline.Fonts = append(d.Blueline.Fonts, rel)
		}
	}
	return all
}

// keepAxes declares in the design the mode axes it took from the system left
// and still needs: for its own themed variables or its other imports.
func (d *Document) keepAxes(old, system *Document) {
	if old == nil {
		return
	}
	others := len(d.Imports)
	if system != nil {
		others--
	}
	for axis, modes := range old.Themes {
		if len(d.Themes[axis]) > 0 || system != nil && len(system.Themes[axis]) > 0 {
			continue
		}
		if others <= 0 && !d.variablesUseAxis(axis) {
			continue
		}
		if d.Themes == nil {
			d.Themes = map[string][]string{}
		}
		d.Themes[axis] = slices.Clone(modes)
	}
}

func (d *Document) variablesUseAxis(axis string) bool {
	for _, variable := range d.Variables {
		entries, _ := variable.Value.([]any)
		for _, raw := range entries {
			entry, _ := raw.(map[string]any)
			if theme, _ := entry["theme"].(map[string]any); theme[axis] != nil {
				return true
			}
		}
	}
	return false
}
