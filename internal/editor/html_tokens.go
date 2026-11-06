package editor

// html_tokens.go: the design's variables as CSS custom properties for HTML
// export. Nodes bound to a variable reference it with var(--name), and the
// :root block plus one block per theme mode carry the values, so the exported
// page stays bound to the same tokens as the design.

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"

	"penpoc/internal/pen"
)

// tokenKey names a variable by the document that defines it, so a library's
// variable and a local one of the same name stay distinct.
type tokenKey struct {
	owner *pen.Document
	name  string
}

// tokenKind is the kind of CSS value a property takes, which decides whether
// a variable can stand in for it.
type tokenKind int

const (
	tokenColor   tokenKind = iota // a colour
	tokenLength                   // a length in pixels
	tokenNumber                   // a unitless number
	tokenFamily                   // a font family
	tokenBoolean                  // never bound
)

// htmlTokens assigns CSS names to the variables an export references and
// renders their declarations.
type htmlTokens struct {
	root  *pen.Document
	base  pen.Theme
	names map[tokenKey]string
	taken map[string]bool
	keys  []tokenKey
}

// newHTMLTokens registers every variable of the document and of its attached
// design system. Variables of other imports are registered when a node uses
// them.
func newHTMLTokens(root *pen.Document) *htmlTokens {
	ts := &htmlTokens{root: root, base: root.DefaultTheme(), names: map[tokenKey]string{}, taken: map[string]bool{}}
	ts.registerAll(root)
	if root.Penpoc != nil && root.Penpoc.DesignSystemAlias != "" {
		if lib := root.Library(root.Penpoc.DesignSystemAlias); lib != nil {
			ts.registerAll(lib)
		}
	}
	return ts
}

func (ts *htmlTokens) registerAll(owner *pen.Document) {
	names := make([]string, 0, len(owner.Variables))
	for name := range owner.Variables {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		ts.name(owner, name)
	}
}

var cssNameUnsafe = regexp.MustCompile(`[^A-Za-z0-9-]+`)

// cssIdent turns a token name such as "color.surface.page" into the
// identifier "color-surface-page".
func cssIdent(name string) string {
	return strings.Trim(cssNameUnsafe.ReplaceAllString(name, "-"), "-")
}

// name returns the custom property (without the leading dashes) for a
// variable, registering it on first use. A library variable whose name is
// already taken is prefixed with its import alias.
func (ts *htmlTokens) name(owner *pen.Document, local string) string {
	key := tokenKey{owner, local}
	if name, ok := ts.names[key]; ok {
		return name
	}
	name := cssIdent(local)
	if name == "" {
		name = "token"
	}
	if ts.taken[name] && owner != ts.root {
		name = ts.aliasOf(owner) + "-" + name
	}
	for base, i := name, 2; ts.taken[name]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	ts.taken[name] = true
	ts.names[key] = name
	ts.keys = append(ts.keys, key)
	return name
}

// aliasOf is the name the root document imports owner under.
func (ts *htmlTokens) aliasOf(owner *pen.Document) string {
	aliases := make([]string, 0, len(ts.root.Imports))
	for alias := range ts.root.Imports {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)
	for _, alias := range aliases {
		if ts.root.Library(alias) == owner {
			return cssIdent(alias)
		}
	}
	return "lib"
}

// bound returns the custom property a raw property value is bound to, or ""
// when it is a literal, names no variable, cannot be resolved for theme t, or
// holds the wrong kind of value for the property.
func (ts *htmlTokens) bound(raw any, t pen.Theme, kind tokenKind) string {
	ref, ok := pen.VarName(raw)
	if !ok {
		return ""
	}
	if _, err := ts.root.Eval(raw, t); err != nil {
		return ""
	}
	owner, def := ts.root.VariableDefinition(ref)
	if def == nil || owner == nil || !tokenFits(owner, ref[strings.LastIndexByte(ref, ':')+1:], def, kind) {
		return ""
	}
	return ts.name(owner, ref[strings.LastIndexByte(ref, ':')+1:])
}

// tokenFits reports whether a variable can fill a property of kind.
func tokenFits(owner *pen.Document, local string, def *pen.Variable, kind tokenKind) bool {
	switch kind {
	case tokenColor:
		return def.Type == "color"
	case tokenFamily:
		return def.Type == "string"
	case tokenLength:
		return def.Type == "number" && !tokenUnitless(owner, local)
	case tokenNumber:
		return def.Type == "number" && tokenUnitless(owner, local)
	}
	return false
}

// tokenUnitless reports whether a number variable is a plain number (a font
// weight, a ratio) rather than a length in pixels. Variables the design
// system does not describe are lengths.
func tokenUnitless(owner *pen.Document, local string) bool {
	system := owner.DesignSystem()
	if system == nil {
		return false
	}
	switch system.Tokens[local].DTCGType {
	case "number", "fontWeight", "duration", "cubicBezier":
		return true
	}
	return false
}

// varValue renders a variable's value for theme t as a CSS value. Aliases
// stay var() references so they follow mode changes. ok is false for values
// CSS cannot hold, such as booleans.
func (ts *htmlTokens) varValue(key tokenKey, t pen.Theme) (string, bool) {
	def := key.owner.Variables[key.name]
	if def == nil {
		return "", false
	}
	raw, found := key.owner.VariableValue(key.name, t)
	if !found {
		return "", false
	}
	if ref, alias := pen.VarName(raw); alias {
		owner, target := key.owner.VariableDefinition(ref)
		if target == nil {
			return "", false
		}
		return "var(--" + ts.name(owner, ref[strings.LastIndexByte(ref, ':')+1:]) + ")", true
	}
	switch def.Type {
	case "color":
		s, ok := raw.(string)
		return s, ok && cssSafe(s)
	case "number":
		f, ok := pen.Number(raw)
		if !ok {
			return "", false
		}
		if tokenUnitless(key.owner, key.name) {
			return fmtNum(f), true
		}
		return fmtPx(f), true
	case "string":
		s, ok := raw.(string)
		if !ok || !cssSafe(s) {
			return "", false
		}
		if system := key.owner.DesignSystem(); system != nil && system.Tokens[key.name].DTCGType == "fontFamily" {
			return cssFamily(s), true
		}
		return s, true
	}
	return "", false
}

// cssSafe rejects values that could end a declaration or a rule.
func cssSafe(s string) bool { return !strings.ContainsAny(s, ";{}<>\n") }

// declarations lists the "--name:value" pairs of every registered variable
// for theme t, restricted to keep when it is non-nil. Registering an alias
// target can add variables, so it loops until the list stops growing.
func (ts *htmlTokens) declarations(t pen.Theme, keep func(tokenKey) bool) []string {
	var out []string
	done := map[tokenKey]bool{}
	for i := 0; i < len(ts.keys); i++ {
		key := ts.keys[i]
		if done[key] || (keep != nil && !keep(key)) {
			continue
		}
		done[key] = true
		if value, ok := ts.varValue(key, t); ok {
			out = append(out, "--"+ts.names[key]+":"+value)
		}
	}
	slices.Sort(out)
	return out
}

// modeBlock is the declarations one theme mode changes.
type modeBlock struct {
	Axis, Value string
	Decls       []string
}

// themeBlocks lists, for every theme axis and mode, the variables whose
// final value differs between that axis's modes. Dependents of a changing
// variable are included, since an alias is substituted where it is declared.
func (ts *htmlTokens) themeBlocks() []modeBlock {
	axes := ts.root.AvailableThemes()
	axisNames := make([]string, 0, len(axes))
	for axis := range axes {
		axisNames = append(axisNames, axis)
	}
	sort.Strings(axisNames)
	var blocks []modeBlock
	for _, axis := range axisNames {
		modes := axes[axis]
		if len(modes) < 2 {
			continue
		}
		themes := make([]pen.Theme, len(modes))
		for i, mode := range modes {
			themes[i] = maps.Clone(ts.base)
			themes[i][axis] = mode
		}
		varies := func(key tokenKey) bool {
			first := finalValue(key, themes[0])
			for _, t := range themes[1:] {
				if finalValue(key, t) != first {
					return true
				}
			}
			return false
		}
		for i, mode := range modes {
			decls := ts.declarations(themes[i], varies)
			if len(decls) > 0 {
				blocks = append(blocks, modeBlock{Axis: axis, Value: mode, Decls: decls})
			}
		}
	}
	return blocks
}

// finalValue is a variable's fully resolved value for a theme, for comparing
// modes.
func finalValue(key tokenKey, t pen.Theme) string {
	v, err := key.owner.Eval("$"+key.name, t)
	if err != nil {
		return ""
	}
	return fmt.Sprint(v)
}

// themeSelector selects the elements in one theme mode.
func themeSelector(axis, value string) string {
	return fmt.Sprintf(`[data-%s="%s"]`, cssIdent(axis), strings.ReplaceAll(value, `"`, ""))
}

// declarationBlocks renders the token CSS: the base values on :root and one
// block per mode. Inside @theme the base values are written as theme
// variables instead.
func (ts *htmlTokens) declarationBlocks(opener string) string {
	var b strings.Builder
	base := ts.declarations(ts.base, nil)
	if len(base) > 0 {
		b.WriteString(opener + "{\n")
		for _, d := range base {
			b.WriteString("  " + d + ";\n")
		}
		b.WriteString("}\n")
	}
	for _, block := range ts.themeBlocks() {
		b.WriteString(themeSelector(block.Axis, block.Value) + "{\n")
		for _, d := range block.Decls {
			b.WriteString("  " + d + ";\n")
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// rootCSS is the token CSS for plain stylesheets.
func (ts *htmlTokens) rootCSS() string { return ts.declarationBlocks(":root") }

// themeCSS is the token CSS for Tailwind v4: the base values in @theme, so
// utilities such as bg-surface-page exist for every colour token, and the
// mode overrides after it.
func (ts *htmlTokens) themeCSS() string { return ts.declarationBlocks("@theme static") }

// themeAttrs are the data attributes that select, for an element, the theme
// modes it sets itself. Document defaults need none.
func themeAttrs(props map[string]any) [][2]string {
	m, _ := props["theme"].(map[string]any)
	var out [][2]string
	for axis, v := range m {
		if mode, ok := v.(string); ok {
			out = append(out, [2]string{"data-" + cssIdent(axis), mode})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}
