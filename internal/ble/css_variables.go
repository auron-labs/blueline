package ble

// css_variables.go reads CSS custom properties (a stylesheet's :root, Tailwind
// @theme, and dark/light selectors) into a design system's tokens and modes.
// Tokens go through the same plan and apply path as the token JSON import.

import (
	"blueline/internal/rgba"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// CSSDeclaration is one custom property with the rules enclosing it, outermost
// first (selectors and at-rule preludes).
type CSSDeclaration struct {
	Name, Value string
	Scope       []string
}

var cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)

// ParseCSSDeclarations lists the --custom properties in css. Braces must
// balance; everything that is not a custom property is ignored.
func ParseCSSDeclarations(css string) ([]CSSDeclaration, error) {
	var (
		out     []CSSDeclaration
		scope   []string
		buf     strings.Builder
		parens  int
		quote   rune
		escaped bool
	)
	flush := func() {
		text := strings.TrimSpace(buf.String())
		buf.Reset()
		name, value, found := strings.Cut(text, ":")
		if !strings.HasPrefix(name, "--") || !found {
			return
		}
		value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "!important"))
		if name = strings.TrimSpace(name[2:]); name != "" && value != "" {
			out = append(out, CSSDeclaration{Name: name, Value: value, Scope: slices.Clone(scope)})
		}
	}
	for _, r := range cssComment.ReplaceAllString(css, "") {
		switch {
		case quote != 0:
			switch {
			case escaped:
				escaped = false
			case r == '\\':
				escaped = true
			case r == quote:
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(':
			parens++
		case r == ')':
			parens--
		case parens == 0 && r == '{':
			scope = append(scope, strings.TrimSpace(buf.String()))
			buf.Reset()
			continue
		case parens == 0 && r == '}':
			if len(scope) == 0 {
				return nil, errors.New("invalid CSS: unexpected }")
			}
			flush()
			scope = scope[:len(scope)-1]
			continue
		case parens == 0 && r == ';':
			flush()
			continue
		}
		buf.WriteRune(r)
	}
	if len(scope) > 0 {
		return nil, fmt.Errorf("invalid CSS: %q is not closed", scope[len(scope)-1])
	}
	flush()
	return out, nil
}

var (
	cssDarkWord  = regexp.MustCompile(`(?i)(^|[^a-z])dark([^a-z]|$)`)
	cssLightWord = regexp.MustCompile(`(?i)(^|[^a-z])light([^a-z]|$)`)
	cssRootLike  = regexp.MustCompile(`(?i)^(:root|html|body|\*|:host)`)
)

// cssScopeMode says which mode a declaration's scope sets: "" for the default
// mode, "Light" or "Dark" when a selector or prefers-color-scheme query names
// one. A scope that sets something else (a component class, a width query) is
// not a token and returns a reason.
func cssScopeMode(scope []string) (mode string, reason string) {
	for _, prelude := range scope {
		lower := strings.ToLower(prelude)
		switch {
		case strings.HasPrefix(lower, "@layer"), strings.HasPrefix(lower, "@theme"), strings.HasPrefix(lower, "@supports"):
			continue
		case strings.HasPrefix(lower, "@media") && strings.Contains(lower, "prefers-color-scheme"):
		case strings.HasPrefix(lower, "@"):
			return "", prelude + " is conditional on something other than the colour scheme"
		}
		named := ""
		dark, light := cssDarkWord.FindStringIndex(prelude), cssLightWord.FindStringIndex(prelude)
		switch {
		case dark != nil && (light == nil || dark[0] < light[0]):
			named = "Dark"
		case light != nil:
			named = "Light"
		case !strings.HasPrefix(lower, "@") && !cssRootLike.MatchString(prelude):
			return "", prelude + " is not a root or colour-scheme selector"
		}
		// The outermost scheme wins: a dark media query may exclude a light
		// attribute in its selector.
		if mode == "" {
			mode = named
		}
	}
	return mode, ""
}

// cssTokens types one mode's raw declarations. Alias targets that this mode
// does not declare are looked up in parent (the default mode) and inlined.
type cssTokens struct {
	raw      map[string]string
	parent   *cssTokens
	resolved map[string]*InterchangeToken // nil while resolving, to catch cycles
	failed   map[string]bool
	diags    *[]TokenDiagnostic
}

var (
	cssVarRef    = regexp.MustCompile(`^var\(\s*--([A-Za-z0-9_-]+)\s*(?:,\s*(.+?))?\s*\)$`)
	cssDimension = regexp.MustCompile(`^(-?(?:\d+\.?\d*|\.\d+))(px|rem)$`)
	cssNumber    = regexp.MustCompile(`^-?(?:\d+\.?\d*|\.\d+)$`)
	cssName      = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// cssPixels reads a px or rem length as pixels, a rem being 16px.
func cssPixels(raw string) (float64, bool) {
	m := cssDimension.FindStringSubmatch(raw)
	if m == nil {
		return 0, false
	}
	v, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, false
	}
	if m[2] == "rem" {
		v *= 16
	}
	return v, true
}

func (t *cssTokens) diag(name, message string) {
	*t.diags = append(*t.diags, TokenDiagnostic{Path: "--" + name, Message: message})
}

func (t *cssTokens) token(name string) (InterchangeToken, bool) {
	if t.failed[name] {
		return InterchangeToken{}, false
	}
	if done, seen := t.resolved[name]; seen {
		if done == nil {
			t.diag(name, "alias cycle; skipped")
			return InterchangeToken{}, false
		}
		return *done, true
	}
	raw, declared := t.raw[name]
	if !declared {
		return InterchangeToken{}, false
	}
	t.resolved[name] = nil
	entry, ok := t.convert(name, raw)
	if !ok {
		delete(t.resolved, name)
		t.failed[name] = true
		return InterchangeToken{}, false
	}
	t.resolved[name] = &entry
	return entry, true
}

func (t *cssTokens) literal(name string) (InterchangeToken, bool) {
	entry, ok := t.token(name)
	if !ok {
		return entry, false
	}
	if target, alias := VarName(entry.Value); alias {
		return t.literal(target)
	}
	return entry, true
}

func (t *cssTokens) convert(name, raw string) (InterchangeToken, bool) {
	if !cssName.MatchString(name) {
		t.diag(name, "not a usable token name; skipped")
		return InterchangeToken{}, false
	}
	switch strings.ToLower(raw) {
	case "initial", "inherit", "unset", "revert", "revert-layer":
		t.diag(name, raw+" is not a value; skipped")
		return InterchangeToken{}, false
	}
	if m := cssVarRef.FindStringSubmatch(raw); m != nil {
		return t.convertReference(name, raw, m[1], m[2])
	}
	return cssLiteralToken(name, raw), true
}

func (t *cssTokens) convertReference(name, raw, target, fallback string) (InterchangeToken, bool) {
	if target != name {
		if entry, ok := t.token(target); ok {
			entry.Name, entry.Path, entry.Value = name, "--"+name, "$"+target
			return entry, true
		}
		for parent := t.parent; parent != nil; parent = parent.parent {
			if entry, ok := parent.literal(target); ok {
				entry.Name, entry.Path = name, "--"+name
				return entry, true
			}
		}
	}
	if fallback != "" {
		return t.convert(name, fallback)
	}
	t.diag(name, "references --"+target+", which is not declared here; kept as text")
	return cssLiteralToken(name, raw), true
}

func cssLiteralToken(name, raw string) InterchangeToken {
	entry := InterchangeToken{Name: name, Path: "--" + name}
	if color, ok := rgba.ParseCSS(raw); ok {
		entry.Value, entry.NativeType, entry.DTCGType, entry.Group = color.Hex(), "color", "color", "Colors"
	} else if v, ok := cssPixels(raw); ok {
		entry.Value, entry.NativeType, entry.DTCGType, entry.Group = v, "number", "dimension", "Sizes"
	} else if v, err := strconv.ParseFloat(raw, 64); err == nil && cssNumber.MatchString(raw) {
		entry.Value, entry.NativeType, entry.DTCGType, entry.Group = v, "number", "number", "Numbers"
	} else {
		entry.Value, entry.NativeType, entry.Group = raw, "string", "Other"
		if strings.Contains(name, "font") {
			entry.DTCGType, entry.Group = "fontFamily", "Fonts"
		}
	}
	return entry
}

func (t *cssTokens) all() map[string]InterchangeToken {
	out := map[string]InterchangeToken{}
	for _, name := range sortedKeys(t.raw) {
		if entry, ok := t.token(name); ok {
			out[name] = entry
		}
	}
	return out
}

// ParseCSSTokens reads css's custom properties as tokens by mode, named as
// ImportCSSVariables names them: "" holds the default scopes (:root, html,
// @theme), "Light" and "Dark" the colour-scheme scopes. A scope that is not a
// token scope is skipped, as it is on import.
func ParseCSSTokens(css string) (map[string]map[string]InterchangeToken, error) {
	decls, err := ParseCSSDeclarations(css)
	if err != nil {
		return nil, err
	}
	raw := map[string]map[string]string{}
	for _, decl := range decls {
		mode, reason := cssScopeMode(decl.Scope)
		if reason != "" {
			continue
		}
		if raw[mode] == nil {
			raw[mode] = map[string]string{}
		}
		raw[mode][decl.Name] = decl.Value
	}
	var diags []TokenDiagnostic // an unusable token is left out; there is nobody to tell
	newTokens := func(raw map[string]string, parent *cssTokens) *cssTokens {
		return &cssTokens{raw: raw, parent: parent, resolved: map[string]*InterchangeToken{}, failed: map[string]bool{}, diags: &diags}
	}
	defaults := newTokens(raw[""], nil)
	tokens := map[string]map[string]InterchangeToken{"": defaults.all()}
	for _, scheme := range []string{"Light", "Dark"} {
		if raw[scheme] != nil {
			tokens[scheme] = newTokens(raw[scheme], defaults).all()
		}
	}
	return tokens, nil
}

// CSSImport is the result of importing CSS custom properties into a design
// system.
type CSSImport struct {
	Modes       []string
	Tokens      []string
	Skipped     int
	Diagnostics []TokenDiagnostic
}

// ImportCSSVariables imports css's custom properties into a design system as
// one undo step. Declarations scoped to the default selectors (:root, html,
// @theme) go to the default mode, or to mode when set; ones scoped to a dark
// or light selector go to the Dark or Light mode (an existing mode of that
// name in any case, else a new one copied from the default mode). A system
// with no modes gets Light as its default when css names a dark scheme. axis
// is the mode axis, as ModeAxis resolves it. A re-import updates tokens of the
// same name and type. Nothing changes if no token can be imported.
func (w *Workspace) ImportCSSVariables(css, axis, mode string) (*CSSImport, error) {
	if w.Doc.DesignSystem() == nil {
		return nil, errors.New("choose a native design system as the import destination")
	}
	decls, err := ParseCSSDeclarations(css)
	if err != nil {
		return nil, err
	}
	result := &CSSImport{}
	raw := map[string]map[string]string{}
	skippedScopes := map[string]bool{}
	for _, decl := range decls {
		scopeMode, reason := cssScopeMode(decl.Scope)
		if reason != "" {
			if !skippedScopes[reason] {
				skippedScopes[reason] = true
				result.Diagnostics = append(result.Diagnostics, TokenDiagnostic{Path: strings.Join(decl.Scope, " "), Message: reason + "; its custom properties were skipped"})
			}
			result.Skipped++
			continue
		}
		if raw[scopeMode] == nil {
			raw[scopeMode] = map[string]string{}
		}
		raw[scopeMode][decl.Name] = decl.Value
	}
	if len(raw) == 0 {
		return result, fmt.Errorf("no CSS custom properties to import: declare them in :root, @theme or a dark/light selector%s", diagnosticSuffix(result.Diagnostics))
	}
	err = w.Edit("Import CSS variables", func(d *Document) error {
		axis := d.ModeAxis(axis)
		copyFrom := d.DefaultTheme()
		base := copyFrom
		if mode = strings.TrimSpace(mode); mode != "" {
			base = Theme{axis: mode}
		} else if len(base) == 0 && (raw["Dark"] != nil || raw["Light"] != nil) {
			base = Theme{axis: "Light"}
		}
		// A token only a scheme declares also becomes the default mode's value,
		// so every mode resolves it.
		for _, scheme := range []string{"Light", "Dark"} {
			for name, value := range raw[scheme] {
				if _, inBase := raw[""][name]; !inBase && d.Variables[name] == nil {
					if raw[""] == nil {
						raw[""] = map[string]string{}
					}
					raw[""][name] = value
				}
			}
		}
		defaults := &cssTokens{raw: raw[""], resolved: map[string]*InterchangeToken{}, failed: map[string]bool{}, diags: &result.Diagnostics}
		for _, step := range []string{"", "Light", "Dark"} {
			if raw[step] == nil {
				continue
			}
			theme := base
			if step != "" {
				theme = Theme{}
				maps.Copy(theme, base)
				theme[axis] = existingMode(d.Themes[axis], step)
			}
			set := defaults
			if step != "" {
				set = &cssTokens{raw: raw[step], parent: defaults, resolved: map[string]*InterchangeToken{}, failed: map[string]bool{}, diags: &result.Diagnostics}
			}
			plan := PlanTokenImport(d, &TokenImport{Tokens: set.all()})
			result.Diagnostics = append(result.Diagnostics, plan.Diagnostics...)
			result.Skipped += plan.Skipped
			if len(plan.Tokens) == 0 {
				continue
			}
			existing := map[string]bool{}
			for name := range plan.Tokens {
				existing[name] = d.Variables[name] != nil
			}
			if err := d.applyTokenImport(plan, theme, copyFrom); err != nil {
				return err
			}
			// A new token resolves in every mode the system already has.
			for _, name := range sortedKeys(plan.Tokens) {
				for _, other := range d.Themes[axis] {
					if existing[name] || other == theme[axis] {
						continue
					}
					if err := d.SetVariableThemeValue(name, Theme{axis: other}, plan.Tokens[name].Value); err != nil {
						return err
					}
				}
			}
			result.Tokens = append(result.Tokens, sortedKeys(plan.Tokens)...)
		}
		if len(result.Tokens) == 0 {
			return fmt.Errorf("no supported CSS custom properties to import%s", diagnosticSuffix(result.Diagnostics))
		}
		slices.Sort(result.Tokens)
		result.Tokens = slices.Compact(result.Tokens)
		result.Modes = slices.Clone(d.Themes[axis])
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

func existingMode(modes []string, name string) string {
	for _, mode := range modes {
		if strings.EqualFold(mode, name) {
			return mode
		}
	}
	return name
}

func diagnosticSuffix(diags []TokenDiagnostic) string {
	if len(diags) == 0 {
		return ""
	}
	lines := make([]string, len(diags))
	for i, d := range diags {
		lines[i] = d.Path + ": " + d.Message
	}
	return " (" + strings.Join(lines, "; ") + ")"
}
