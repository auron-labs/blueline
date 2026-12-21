package ble

// check.go reports values that should be bindings to the attached design
// system: literals that equal a token and are not kept as they are, bindings to
// tokens the system does not have, and copies of system components that are no
// longer instances.

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Binding finding kinds.
const (
	FindingLiteral            = "literal"
	FindingMissingToken       = "missing-token"
	FindingUnresolvedToken    = "unresolved-token"
	FindingDetachedInstance   = "detached-instance"
	FindingUnknownIcon        = "unknown-icon"
	FindingOverlap            = "overlap"
	FindingOverflow           = "overflow"
	FindingScriptError        = "script-error"
	FindingComponentCandidate = "component-candidate"
	FindingBrokenLink         = "broken-link"
)

// BindingFinding is one issue CheckBindings or CheckQuality reports.
type BindingFinding struct {
	NodeID   string `json:"nodeId"`
	Property string `json:"property"` // "padding[1]" addresses one entry of a padding list
	Kind     string `json:"kind"`
	// Value is the literal, the unresolved "$token" reference, the edges an
	// overflow passes ("bottom by 20"), or empty for a detached instance.
	Value any `json:"value,omitempty"`
	// SuggestedTokens are qualified "$alias:name" references, best match first.
	SuggestedTokens []string `json:"suggestedTokens,omitempty"`
	Component       string   `json:"component,omitempty"`
	// Problem says why an icon cannot be drawn, why a token has no value, or
	// which top-level frame an overlap is with and where.
	Problem string `json:"problem,omitempty"`
	// Candidate is the repeated-subtree data of a component-candidate finding.
	Candidate *ComponentCandidate `json:"candidate,omitempty"`
	// Spilling addresses the layers that pass the edges of an overflow's frame.
	Spilling []string `json:"-"`
	// With is the other layer of an overlap.
	With string `json:"-"`
	// Advisory marks a finding that needs judgment in the rendered design.
	Advisory bool `json:"advisory,omitempty"`
}

type checkedProperty struct {
	kind       string // token type: color, number or string
	label      string
	typography bool // bound through a text style's token for the same property
	textOnly   bool
	// roles are words in a token's name or group that say it fits the property;
	// others are words that say it belongs to a different property.
	roles, others []string
}

var (
	spacingWords = []string{"space", "gap", "padding"}
	radiusWords  = []string{"radius", "shape", "corner"}
)

var checkedProperties = map[string]checkedProperty{
	"fill":          {kind: "color", label: "Fill"},
	"stroke":        {kind: "color", label: "Stroke"},
	"gap":           {kind: "number", label: "Gap", roles: spacingWords, others: radiusWords},
	"padding":       {kind: "number", label: "Padding", roles: spacingWords, others: radiusWords},
	"cornerRadius":  {kind: "number", label: "Corner radius", roles: radiusWords, others: spacingWords},
	"fontFamily":    {kind: "string", label: "Font family", typography: true, textOnly: true},
	"fontSize":      {kind: "number", label: "Font size", typography: true, textOnly: true},
	"fontWeight":    {kind: "number", label: "Font weight", typography: true, textOnly: true},
	"letterSpacing": {kind: "number", label: "Letter spacing", typography: true, textOnly: true},
	"lineHeight":    {kind: "number", label: "Line height", typography: true, textOnly: true},
}

// checkedOrder is the order findings of one layer are reported in.
var checkedOrder = sortedKeys(checkedProperties)

// uncheckedTokenTypes are bindable properties whose literals the check leaves alone.
var uncheckedTokenTypes = map[string]string{"color": "color", "width": "number", "height": "number", "fontStyle": "string"}

// PropertyTokenType is the type of token a property can be bound to, "" when
// it cannot be bound.
func PropertyTokenType(property string) string {
	if spec, ok := checkedProperties[property]; ok {
		return spec.kind
	}
	return uncheckedTokenTypes[property]
}

// PropertyLabel names a property, or an indexed part of one such as
// "fill[1]", for a person.
func PropertyLabel(property string) string {
	name, _, _ := strings.Cut(property, "[")
	if name == "icon" {
		return "Icon"
	}
	if spec, ok := checkedProperties[name]; ok {
		return spec.label
	}
	return name
}

// zeroIsDefault properties are not flagged at 0, which is the unstyled value.
var zeroIsDefault = map[string]bool{"gap": true, "padding": true, "cornerRadius": true, "letterSpacing": true}

type systemToken struct {
	ref, group string
}

type bindingChecker struct {
	d          *Document
	context    *DesignSystemContext
	tokens     map[string]systemToken
	styleRefs  map[string][]string // text style property -> token references
	typography map[string]bool     // references used by any text style or grouped as typography
	resolved   map[string]map[string]any
	// refs are the tokens' references in order.
	refs []string
	// suggestions keeps matchingTokens' answers: a design repeats a few
	// values on many layers.
	suggestions map[suggestionKey][]string
	// components are the system's components that detachedFrom compares
	// against, each expanded once, in id order; nil until it first needs them.
	components []detachable
}

type suggestionKey struct {
	theme, property, want string
	surface               bool // a fill of a node that is not text or an icon
}

type detachable struct {
	id       string
	origin   *Node
	expanded *Node
	props    string // comparableProps of the expanded root
}

// CheckBindings reports bindings the document should use, judged in the
// document's current mode (node `theme` overrides included).
func (d *Document) CheckBindings() []BindingFinding {
	check := d.NewBindingCheck()
	findings := make([]BindingFinding, 0, len(d.Children))
	for _, root := range d.Children {
		findings = append(findings, check.Layer(root)...)
	}
	return findings
}

// BindingCheck runs CheckBindings one top-level layer at a time, so a caller
// can check again only the layers that changed. It reads the design system
// once: make a new one after the system, a component or a variable changes.
type BindingCheck struct{ c *bindingChecker }

// NewBindingCheck reads the document's design system for a BindingCheck.
func (d *Document) NewBindingCheck() *BindingCheck {
	c := &bindingChecker{d: d, context: d.DesignSystemContext(), resolved: map[string]map[string]any{}, suggestions: map[suggestionKey][]string{}}
	c.indexSystem()
	return &BindingCheck{c}
}

// Layer is what CheckBindings reports inside the top-level layer root.
func (b *BindingCheck) Layer(root *Node) []BindingFinding {
	c := b.c
	var findings []BindingFinding
	var walk func(n *Node, inComponent bool)
	walk = func(n *Node, inComponent bool) {
		findings = append(findings, c.missingTokens(n)...)
		findings = append(findings, c.literals(n)...)
		inComponent = inComponent || n.Reusable()
		if !inComponent && n.Type != "ref" {
			if component := c.detachedFrom(n); component != "" {
				findings = append(findings, BindingFinding{NodeID: n.ID, Kind: FindingDetachedInstance, Component: component})
				return
			}
		}
		for _, child := range n.children {
			walk(child, inComponent)
		}
	}
	walk(root, false)
	return findings
}

func (c *bindingChecker) indexSystem() {
	c.tokens, c.styleRefs, c.typography = map[string]systemToken{}, map[string][]string{}, map[string]bool{}
	if c.context == nil || c.context.Unavailable != "" {
		c.context = nil
		return
	}
	for ref, token := range c.context.Tokens {
		if token.RenamedTo == "" {
			c.tokens[ref] = systemToken{ref: ref, group: token.Group}
			c.typography[ref] = token.Group == "Typography"
		}
	}
	for _, style := range c.context.TextStyles {
		for property, ref := range style.Properties {
			if _, ok := c.tokens[ref]; ok {
				c.styleRefs[property] = append(c.styleRefs[property], ref)
				c.typography[ref] = true
			}
		}
	}
	// The first suggestion is the one bound, so every pass must agree on it.
	for property, refs := range c.styleRefs {
		slices.Sort(refs)
		c.styleRefs[property] = slices.Compact(refs)
	}
	c.refs = slices.Sorted(maps.Keys(c.tokens))
}

func (c *bindingChecker) resolvedTokens(key string, theme Theme) map[string]any {
	if values, ok := c.resolved[key]; ok {
		return values
	}
	values := map[string]any{}
	for ref := range c.tokens {
		if value, err := c.d.Eval(ref, theme); err == nil {
			values[ref] = value
		}
	}
	c.resolved[key] = values
	return values
}

func (c *bindingChecker) literals(n *Node) []BindingFinding {
	if c.context == nil {
		return nil
	}
	var findings []BindingFinding
	for _, property := range checkedOrder {
		spec := checkedProperties[property]
		raw, ok := n.get(property)
		if !ok || spec.textOnly && n.Type != "text" {
			continue
		}
		for _, entry := range literalEntries(property, spec, raw) {
			if c.d.keptValue(n.ID, entry.property, entry.value) {
				continue
			}
			if tokens := c.matchingTokens(n, property, spec, entry.value); len(tokens) > 0 {
				findings = append(findings, BindingFinding{NodeID: n.ID, Property: entry.property, Kind: FindingLiteral, Value: entry.value, SuggestedTokens: tokens})
			}
		}
	}
	return findings
}

type literalEntry struct {
	property string
	value    any
}

func literalEntries(property string, spec checkedProperty, raw any) []literalEntry {
	if spec.kind == "color" {
		if color, ok := PaintColor(raw).(string); ok {
			if _, bound := VarName(color); !bound {
				return []literalEntry{{property, color}}
			}
		}
		return nil
	}
	if list, ok := raw.([]any); ok && property == "padding" {
		var entries []literalEntry
		for i, item := range list {
			if _, bound := VarName(item); !bound {
				entries = append(entries, literalEntry{fmt.Sprintf("padding[%d]", i), item})
			}
		}
		return entries
	}
	if _, bound := VarName(raw); bound {
		return nil
	}
	return []literalEntry{{property, raw}}
}

func (c *bindingChecker) matchingTokens(n *Node, property string, spec checkedProperty, value any) []string {
	want, ok := comparableValue(spec.kind, value)
	if !ok || zeroIsDefault[property] && want == "0" {
		return nil
	}
	theme := c.d.NodeTheme(n)
	key := suggestionKey{theme: fmt.Sprint(theme), property: property, want: want, surface: surface(n, property)}
	if matches, ok := c.suggestions[key]; ok {
		return slices.Clone(matches)
	}
	values := c.resolvedTokens(key.theme, theme)
	var matches []string
	for _, ref := range c.candidates(key.surface, spec, property) {
		if got, ok := comparableValue(spec.kind, values[ref]); ok && got == want {
			matches = append(matches, ref)
		}
	}
	c.suggestions[key] = matches
	return slices.Clone(matches)
}

// surface is whether property fills a surface: an on-colour token never does.
func surface(n *Node, property string) bool {
	return property == "fill" && n.Type != "text" && n.Type != "icon"
}

// candidates are the tokens a property may bind: text-style tokens for type,
// ordinary tokens of the right type for everything else. Value alone is not
// enough, so spacing and radius tokens are told apart by the words in their
// name and group, and on-colour tokens never fill a surface.
func (c *bindingChecker) candidates(surface bool, spec checkedProperty, property string) []string {
	if spec.typography {
		return c.styleRefs[property]
	}
	var refs []string
	for _, ref := range c.refs {
		if c.context.Tokens[ref].Type != spec.kind || spec.kind == "number" && c.typography[ref] {
			continue
		}
		if surface && isOnColor(ref) {
			continue
		}
		refs = append(refs, ref)
	}
	if len(spec.roles) == 0 {
		return refs
	}
	// Prefer tokens that name the property's role. A system that names none
	// of its tokens that way still gets suggestions, minus tokens that name
	// another property's role.
	if fitting := c.filterWords(refs, spec.roles, true); len(fitting) > 0 {
		return fitting
	}
	return c.filterWords(refs, spec.others, false)
}

func (c *bindingChecker) filterWords(refs, words []string, want bool) []string {
	var out []string
	for _, ref := range refs {
		text := strings.ToLower(ref + " " + c.tokens[ref].group)
		if slices.ContainsFunc(words, func(w string) bool { return strings.Contains(text, w) }) == want {
			out = append(out, ref)
		}
	}
	return out
}

// isOnColor reports a token named as the colour used on top of a surface:
// a segment such as onAccent, on-primary or foreground.
func isOnColor(ref string) bool {
	_, name, _ := strings.Cut(ref, ":")
	if name == "" {
		name = ref
	}
	for _, segment := range strings.FieldsFunc(name, func(r rune) bool { return r == '.' || r == '-' || r == '_' || r == '/' }) {
		lower := strings.ToLower(segment)
		if lower == "on" || lower == "foreground" || lower == "fg" ||
			len(segment) > 2 && strings.HasPrefix(segment, "on") && segment[2] >= 'A' && segment[2] <= 'Z' {
			return true
		}
	}
	return false
}

// comparableValue normalises a value so equal values compare equal: colours
// without case or an opaque alpha, numbers (also numeric strings) exactly.
func comparableValue(kind string, value any) (string, bool) {
	switch kind {
	case "color":
		color, ok := value.(string)
		return normalizeColor(color), ok && normalizeColor(color) != ""
	case "number":
		if f, ok := Number(value); ok {
			return strconv.FormatFloat(f, 'g', -1, 64), true
		}
		if s, ok := value.(string); ok {
			if f, err := strconv.ParseFloat(s, 64); err == nil {
				return strconv.FormatFloat(f, 'g', -1, 64), true
			}
		}
	case "string":
		s, ok := value.(string)
		return s, ok && s != ""
	}
	return "", false
}

// normalizeColor returns lower-case #rrggbb[aa] with an opaque alpha dropped,
// or "" for anything that is not a hex colour.
func normalizeColor(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "#") {
		return ""
	}
	r, g, b, a, ok := ParseHexColor(s)
	if !ok {
		return ""
	}
	if a == 255 {
		return fmt.Sprintf("#%02x%02x%02x", r, g, b)
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", r, g, b, a)
}

func (c *bindingChecker) missingTokens(n *Node) []BindingFinding {
	var findings []BindingFinding
	var theme Theme
	var seen map[string]bool
	for _, property := range sortedKeys(n.props) {
		if property == "theme" || property == "ref" || literalProp(property) {
			continue
		}
		clear(seen)
		eachVariableRef(n.props[property], func(name string) {
			if seen[name] {
				return
			}
			if seen == nil {
				seen = map[string]bool{}
			}
			seen[name] = true
			if _, variable := c.d.VariableDefinition(name); variable == nil {
				findings = append(findings, BindingFinding{
					NodeID: n.ID, Property: property, Kind: FindingMissingToken, Value: "$" + name,
					SuggestedTokens: c.sameTokenInSystem(property, name),
				})
				return
			}
			// A defined token can still have no value in the mode this node
			// shows, such as a design listing a mode its system lacks.
			if theme == nil {
				theme = c.d.NodeTheme(n)
			}
			if _, err := c.d.Eval("$"+name, theme); err != nil {
				findings = append(findings, BindingFinding{
					NodeID: n.ID, Property: property, Kind: FindingUnresolvedToken, Value: "$" + name, Problem: err.Error(),
				})
			}
		})
	}
	return findings
}

// sameTokenInSystem suggests the system's token when only its alias is missing,
// for properties a fix can rebind.
func (c *bindingChecker) sameTokenInSystem(property, name string) []string {
	if _, fixable := checkedProperties[property]; !fixable || c.context == nil || strings.Contains(name, ":") {
		return nil
	}
	qualified := "$" + c.context.Alias
	if c.context.Alias != "" {
		qualified += ":"
	}
	if _, ok := c.tokens[qualified+name]; ok {
		return []string{qualified + name}
	}
	return nil
}

// detachedFrom names the system component n copies. A detached instance
// keeps no link, so the match is structural: the same node types and styling
// as the expanded component, ignoring text content and the root's position,
// size and name.
func (c *bindingChecker) detachedFrom(n *Node) string {
	if c.context == nil || len(n.children) == 0 {
		return ""
	}
	if c.components == nil {
		c.components = []detachable{}
		for _, id := range slices.Sorted(maps.Keys(c.context.Components)) {
			origin := c.d.Reusable(id)
			if origin == nil {
				continue
			}
			// The expansion takes no part of the node it stands in for that
			// mirrors compares, so one expansion serves every candidate.
			if expanded := c.d.expandRef(&Node{ID: id, Type: "ref", props: map[string]any{"ref": id}}); expanded != nil {
				c.components = append(c.components, detachable{id, origin, expanded.Node, comparableProps(expanded.Node, true)})
			}
		}
	}
	var props string
	for _, comp := range c.components {
		e := comp.expanded
		if comp.origin.Type != n.Type || len(comp.origin.children) != len(n.children) ||
			e.Type != n.Type || len(e.children) != len(n.children) {
			continue
		}
		if props == "" {
			props = comparableProps(n, true)
		}
		if props == comp.props && mirrorsChildren(n, e) {
			return comp.id
		}
	}
	return ""
}

func mirrorsChildren(n, expanded *Node) bool {
	for i, child := range n.children {
		if !mirrors(child, expanded.children[i], false) {
			return false
		}
	}
	return true
}

func mirrors(n, expanded *Node, root bool) bool {
	if n.Type != expanded.Type || len(n.children) != len(expanded.children) || comparableProps(n, root) != comparableProps(expanded, root) {
		return false
	}
	for i, child := range n.children {
		if !mirrors(child, expanded.children[i], false) {
			return false
		}
	}
	return true
}

func comparableProps(n *Node, root bool) string {
	props := maps.Clone(n.props)
	for _, key := range []string{"reusable", "content"} {
		delete(props, key)
	}
	if root {
		for _, key := range []string{"x", "y", "width", "height", "name"} {
			delete(props, key)
		}
	}
	raw, _ := json.Marshal(props)
	return string(raw)
}

// BindToken binds one checked property of a node to a token as a single undo
// step. A "padding[i]" property rebinds that list entry.
func (w *Workspace) BindToken(nodeID, property, token string) error {
	return w.Edit("Bind "+property, func(d *Document) error { return d.bindToken(nodeID, property, token) })
}

// BindLiterals binds every literal finding of CheckBindings that in accepts to
// the token it suggests first, and returns how many it bound. It edits the
// document directly, so callers wrap it in their own edit.
func (d *Document) BindLiterals(in func(BindingFinding) bool) int {
	bound := 0
	for _, f := range d.CheckBindings() {
		if f.Kind == FindingLiteral && len(f.SuggestedTokens) > 0 && in(f) && d.bindToken(f.NodeID, f.Property, f.SuggestedTokens[0]) == nil {
			bound++
		}
	}
	return bound
}

// BindMatching is BindLiterals as one undo step.
func (w *Workspace) BindMatching(in func(BindingFinding) bool) (int, error) {
	bound := 0
	err := w.Edit("Connect tokens", func(d *Document) error {
		bound = d.BindLiterals(in)
		return nil
	})
	return bound, err
}

// ConnectTokens binds every literal that has a suggested token (the first
// suggestion wins) as one undo step and returns how many it bound. Passing
// node ids limits it to those nodes; none means the whole design.
func (w *Workspace) ConnectTokens(nodeIDs ...string) (int, error) {
	return w.BindMatching(func(f BindingFinding) bool {
		return len(nodeIDs) == 0 || slices.Contains(nodeIDs, f.NodeID)
	})
}

// ChooseToken points every use of the token reference from in one property of a
// node at the token reference to, as one undo step.
func (w *Workspace) ChooseToken(nodeID, property, from, to string) error {
	return w.Edit("Choose token", func(d *Document) error {
		name, isToken := VarName(to)
		_, variable := d.VariableDefinition(name)
		if kind := PropertyTokenType(property); !isToken || variable == nil || kind != "" && variable.Type != kind {
			return fmt.Errorf("choose a %s token for %s", PropertyTokenType(property), property)
		}
		n := d.FindLocal(nodeID)
		if n == nil {
			return fmt.Errorf("no node %q", nodeID)
		}
		n.Set(property, MapVariableRefs(n.props[property], func(used string) string {
			if "$"+used == from {
				return name
			}
			return used
		}))
		return nil
	})
}

func (d *Document) bindToken(nodeID, property, token string) error {
	name, index, indexed := splitIndexedProperty(property)
	spec, ok := checkedProperties[name]
	if !ok {
		return fmt.Errorf("%s cannot be bound to a token", property)
	}
	tokenName, isToken := VarName(token)
	if _, variable := d.VariableDefinition(tokenName); !isToken || variable == nil || variable.Type != spec.kind {
		return fmt.Errorf("choose a %s token for %s", spec.kind, property)
	}
	n := d.FindLocal(nodeID)
	if n == nil {
		return fmt.Errorf("no node %q", nodeID)
	}
	switch {
	case spec.kind == "color":
		n.Set(name, WithPaintColor(n.props[name], token))
	case indexed:
		list, _ := n.props[name].([]any)
		if index >= len(list) {
			return fmt.Errorf("%s has no entry %d", name, index)
		}
		list = slices.Clone(list)
		list[index] = token
		n.Set(name, list)
	default:
		n.Set(name, token)
	}
	return nil
}

func splitIndexedProperty(property string) (name string, index int, indexed bool) {
	name, rest, found := strings.Cut(property, "[")
	if !found {
		return property, 0, false
	}
	index, err := strconv.Atoi(strings.TrimSuffix(rest, "]"))
	return name, index, err == nil
}

// PaintColor reads the colour of a fill or stroke: the value itself, or the
// first layer's colour of a paint object or list.
func PaintColor(value any) any {
	switch value := value.(type) {
	case map[string]any:
		if fill, ok := value["fill"]; ok {
			return PaintColor(fill)
		}
		return value["color"]
	case []any:
		if len(value) > 0 {
			return PaintColor(value[0])
		}
		return nil
	}
	return value
}

// WithPaintColor replaces the colour of a fill or stroke value with color.
func WithPaintColor(value, color any) any {
	switch value := CloneValue(value).(type) {
	case map[string]any:
		if fill, ok := value["fill"]; ok {
			value["fill"] = WithPaintColor(fill, color)
			return value
		}
		if value["type"] == nil || value["type"] == "color" {
			value["color"] = color
			return value
		}
	case []any:
		if len(value) > 0 {
			value[0] = WithPaintColor(value[0], color)
			return value
		}
	}
	return color
}

// overflowTolerance absorbs sub-pixel rounding from text measurement and
// fractional layout.
const overflowTolerance = 0.5

// OverflowFindings reports each frame whose children extend past its edges,
// so they spill out of it. A clipping frame hides what passes its edge on
// purpose, so it is not reported.
func (l *LaidOut) OverflowFindings() []BindingFinding {
	by := make([][]BindingFinding, len(l.Roots))
	for i, root := range l.Roots {
		by[i] = l.RootOverflowFindings(root)
	}
	return slices.Concat(by...)
}

// RootOverflowFindings is OverflowFindings for one of l.Roots. They depend
// only on the root's own boxes, so a root that a later Relayout keeps keeps
// its findings too.
func (l *LaidOut) RootOverflowFindings(root *Expanded) []BindingFinding {
	var findings []BindingFinding
	var walk func(e *Expanded)
	walk = func(e *Expanded) {
		for _, child := range e.Children {
			walk(child)
		}
		if e.Node.Type != "frame" || len(e.Children) == 0 {
			return
		}
		if clips, _ := l.doc.EvalBool(e.Node, "clip", nil); clips {
			return
		}
		frame := l.Boxes[e]
		var by [4]float64 // left, top, right, bottom
		var spilling []string
		for _, child := range e.Children {
			box := l.Boxes[child]
			sides := [4]float64{frame.X - box.X, frame.Y - box.Y, box.X + box.W - (frame.X + frame.W), box.Y + box.H - (frame.Y + frame.H)}
			past := false
			for i, v := range sides {
				if v > overflowTolerance {
					by[i], past = max(by[i], v), true
				}
			}
			if past {
				spilling = append(spilling, address(child))
			}
		}
		if len(spilling) == 0 {
			return
		}
		var edges []string
		for i, name := range []string{"left", "top", "right", "bottom"} {
			if by[i] > overflowTolerance {
				edges = append(edges, fmt.Sprintf("%s by %g", name, math.Round(by[i])))
			}
		}
		all := slices.Clone(spilling)
		if len(spilling) > 3 {
			spilling = append(spilling[:3], fmt.Sprintf("%d more", len(spilling)-3))
		}
		id := address(e)
		// A finding names a layer of this design, so one inside an instance is
		// on the instance; the message gives the inner path.
		owner := e
		for owner.Parent != nil && !l.isLocal(owner) {
			owner = owner.Parent
		}
		past := strings.Join(edges, ", ")
		findings = append(findings, BindingFinding{NodeID: owner.Node.ID, Kind: FindingOverflow, Value: past, Spilling: all, Problem: fmt.Sprintf(
			"content of %q (%s) extends past it on the %s (%s); let it fit its content (\"fit_content\"), make it larger, or shrink or wrap the content",
			e.Name(), id, past, strings.Join(spilling, ", "))})
	}
	walk(root)
	return findings
}

// address names e for a message: its id, or its path when it is a layer
// inside an instance.
func address(e *Expanded) string {
	if inInstance(e) {
		return e.Path()
	}
	return e.Node.ID
}

func inInstance(e *Expanded) bool { return e.Ref != nil && e.Node.ID != e.Ref.ID }

// isLocal reports whether e is a layer of this design itself: not inside an
// instance, or the root of an instance placed in the design.
func (l *LaidOut) isLocal(e *Expanded) bool {
	if e.Ref == nil {
		return true
	}
	if e.Node.ID != e.Ref.ID {
		return false
	}
	// Walking up from the ref is a check of its own depth; finding it by id
	// searches the whole design for every frame that overflows.
	root := e.Ref
	for root.parent != nil {
		root = root.parent
	}
	return slices.Contains(l.doc.Children, root)
}

// OverlapFindings reports each pair of top-level nodes whose boxes share
// positive area; touching edges do not overlap. The finding is on the first
// node of the pair.
func (l *LaidOut) OverlapFindings() []BindingFinding {
	var findings []BindingFinding
	for i, a := range l.Roots {
		for _, b := range l.Roots[i+1:] {
			ra, rb := l.Boxes[a], l.Boxes[b]
			x, y := max(ra.X, rb.X), max(ra.Y, rb.Y)
			w, h := min(ra.X+ra.W, rb.X+rb.W)-x, min(ra.Y+ra.H, rb.Y+rb.H)-y
			if w <= 0 || h <= 0 {
				continue
			}
			findings = append(findings, BindingFinding{NodeID: a.Node.ID, Kind: FindingOverlap, With: b.Node.ID, Problem: fmt.Sprintf(
				"%q (%s) overlaps %q (%s) at x=%g y=%g width=%g height=%g; move one clear",
				a.Node.Name(), a.Node.ID, b.Node.Name(), b.Node.ID, x, y, w, h)})
		}
	}
	return findings
}
