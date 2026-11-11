package mqt

// component_binding.go binds a vendored component library's token contract to
// a project design system. A binding is real data in the vendored copy: the
// contract variable's value becomes "$<alias>:<token>" (or a literal) and the
// copy imports the design system. The metadata records the variable's value
// from before it was bound so unbinding is exact and so the content hash can
// ignore bindings (see ComponentLibraryHash).

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// TokenBinding is one bound contract token: the value now held by its
// variable, and the library's own value from before the first binding.
type TokenBinding struct {
	Value   any `json:"value"`
	Default any `json:"default"`
}

// BindingImport is the design-system import the bindings use. Added is false
// when the copy already imported that file, so unbinding leaves the import.
type BindingImport struct {
	Alias string `json:"alias"`
	Added bool   `json:"added,omitempty"`
}

// BindingTarget is what a contract token is bound to: the design-system token
// Token, or Literal when Token is empty.
type BindingTarget struct {
	Token   string
	Literal any
}

var hexColor = regexp.MustCompile(`^#([0-9A-Fa-f]{3,4}|[0-9A-Fa-f]{6}|[0-9A-Fa-f]{8})$`)

// ParseLiteral reads text as a literal of the variable type vtype.
func ParseLiteral(vtype, text string) (any, error) {
	text = strings.TrimSpace(text)
	switch vtype {
	case "color":
		if hexColor.MatchString(text) {
			return text, nil
		}
		return nil, fmt.Errorf("%q is not a hex colour like #2563EB", text)
	case "number":
		if _, err := strconv.ParseFloat(text, 64); err != nil {
			return nil, fmt.Errorf("%q is not a number", text)
		}
		return json.Number(text), nil
	case "boolean":
		b, err := strconv.ParseBool(text)
		if err != nil {
			return nil, fmt.Errorf("%q is not true or false", text)
		}
		return b, nil
	case "string":
		return text, nil
	}
	return nil, fmt.Errorf("unknown token type %q", vtype)
}

// BoundToken is the design-system token a binding points at under alias.
func (b TokenBinding) BoundToken(alias string) (string, bool) {
	s, ok := b.Value.(string)
	if !ok || alias == "" || !strings.HasPrefix(s, "$"+alias+":") {
		return "", false
	}
	return strings.TrimPrefix(s, "$"+alias+":"), true
}

func (m *ComponentLibraryMetadata) bindingAlias() string {
	if m.BindingImport == nil {
		return ""
	}
	return m.BindingImport.Alias
}

// unbindAll restores every bound variable to its default and drops the
// binding import it added, in place.
func (d *Document) unbindAll() {
	lib := d.ComponentLibrary()
	if lib == nil {
		return
	}
	for name, b := range lib.Bindings {
		if v := d.Variables[name]; v != nil {
			v.Value = CloneValue(b.Default)
		}
	}
	if bi := lib.BindingImport; bi != nil && bi.Added {
		delete(d.Imports, bi.Alias)
		if len(d.Imports) == 0 {
			d.Imports = nil
		}
	}
	lib.Bindings, lib.BindingImport = nil, nil
}

// readBindingSystem loads the design system at path for binding.
func readBindingSystem(path string) (*Document, error) {
	system, err := ReadDesignSystem(path)
	if err != nil {
		return nil, err
	}
	if system.ComponentLibrary() != nil {
		return nil, fmt.Errorf("%s is a component library; bind to a design system", filepath.Base(path))
	}
	return system, nil
}

func checkBindingTarget(contract ContractToken, target BindingTarget, system *Document) error {
	if target.Token == "" {
		if _, err := ParseLiteral(contract.Type, fmt.Sprint(target.Literal)); err != nil {
			return fmt.Errorf("$%s: %w", contract.Name, err)
		}
		return nil
	}
	if system == nil {
		return fmt.Errorf("$%s: choose a design system to bind to", contract.Name)
	}
	v := system.Variables[target.Token]
	if v == nil {
		return fmt.Errorf("$%s: the design system has no token %s", contract.Name, target.Token)
	}
	if v.Type != contract.Type {
		return fmt.Errorf("$%s is a %s but %s is a %s", contract.Name, contract.Type, target.Token, v.Type)
	}
	return nil
}

// BindContract binds the named contract tokens as one undoable edit. A target
// with a Token needs systemPath, the design system holding it; tokens already
// bound to another system move to this one. Rebinding keeps the token's
// original default.
func (w *Workspace) BindContract(systemPath string, targets map[string]BindingTarget) error {
	if w.Doc.dir == "" {
		return errors.New("save the library before binding it")
	}
	if w.Doc.ComponentLibrary() == nil {
		return errors.New("only a component library has a token contract")
	}
	var system *Document
	if systemPath != "" {
		systemPath = CanonicalDocumentPath(systemPath)
		var err error
		if system, err = readBindingSystem(systemPath); err != nil {
			return err
		}
	}
	return w.Edit("Bind library tokens", func(current *Document) error {
		d := current.Clone()
		if err := d.bindContract(systemPath, system, targets); err != nil {
			return err
		}
		if err := d.loadLibraries(map[string]bool{}); err != nil {
			return err
		}
		if err := d.libraryLoadError(); err != nil {
			return err
		}
		current.ReplaceWith(d)
		return nil
	})
}

func (d *Document) bindContract(systemPath string, system *Document, targets map[string]BindingTarget) error {
	lib := d.ComponentLibrary()
	for _, name := range sortedKeys(targets) {
		i := lib.ContractIndex(name)
		if i < 0 {
			return fmt.Errorf("no contract token %s", name)
		}
		if err := checkBindingTarget(lib.Contract[i], targets[name], system); err != nil {
			return err
		}
	}
	needsImport := slices.ContainsFunc(sortedKeys(targets), func(name string) bool { return targets[name].Token != "" })
	if needsImport {
		if err := d.useBindingSystem(systemPath); err != nil {
			return err
		}
	}
	if lib.Bindings == nil {
		lib.Bindings = map[string]TokenBinding{}
	}
	for _, name := range sortedKeys(targets) {
		target := targets[name]
		v := d.Variables[name]
		if v == nil {
			return fmt.Errorf("contract token %s has no variable", name)
		}
		b, bound := lib.Bindings[name]
		if !bound {
			b.Default = CloneValue(v.Value)
		}
		if target.Token != "" {
			b.Value = "$" + lib.bindingAlias() + ":" + target.Token
		} else {
			b.Value, _ = ParseLiteral(v.Type, fmt.Sprint(target.Literal))
		}
		v.Value = CloneValue(b.Value)
		lib.Bindings[name] = b
	}
	return nil
}

// useBindingSystem makes the copy import the system at path for its bindings.
// A different system than the current one replaces it, and the bound tokens
// follow to the new alias.
func (d *Document) useBindingSystem(path string) error {
	lib := d.ComponentLibrary()
	rel, err := d.relativeImport(path)
	if err != nil {
		return err
	}
	old := lib.BindingImport
	if old != nil && d.Imports[old.Alias] != "" && CanonicalDocumentPath(d.ImportPath(old.Alias)) == path {
		return nil
	}
	if d.Imports == nil {
		d.Imports = map[string]string{}
	}
	alias := d.importAlias(path, "system")
	added := d.Imports[alias] == ""
	if added {
		d.Imports[alias] = filepath.ToSlash(rel)
	}
	if old != nil {
		d.moveBindings(old.Alias, alias)
		if old.Added {
			delete(d.Imports, old.Alias)
		}
	}
	lib.BindingImport = &BindingImport{Alias: alias, Added: added}
	return nil
}

func (d *Document) moveBindings(from, to string) {
	lib := d.ComponentLibrary()
	rename := func(v any) any {
		if s, ok := v.(string); ok && strings.HasPrefix(s, "$"+from+":") {
			return "$" + to + ":" + strings.TrimPrefix(s, "$"+from+":")
		}
		return v
	}
	for name, b := range lib.Bindings {
		b.Value = rename(b.Value)
		lib.Bindings[name] = b
		if v := d.Variables[name]; v != nil {
			v.Value = rename(v.Value)
		}
	}
}

// UnbindContract restores the named tokens to their library defaults as one
// undoable edit, and drops the design-system import once nothing uses it.
func (w *Workspace) UnbindContract(names ...string) error {
	return w.Edit("Unbind library tokens", func(d *Document) error {
		lib := d.ComponentLibrary()
		if lib == nil {
			return errors.New("only a component library has a token contract")
		}
		for _, name := range names {
			b, ok := lib.Bindings[name]
			if !ok {
				return fmt.Errorf("$%s is not bound", name)
			}
			if v := d.Variables[name]; v != nil {
				v.Value = CloneValue(b.Default)
			}
			delete(lib.Bindings, name)
		}
		if len(lib.Bindings) == 0 {
			lib.Bindings = nil
		}
		d.dropUnusedBindingImport()
		return d.ReloadLibraries()
	})
}

func (d *Document) dropUnusedBindingImport() {
	lib := d.ComponentLibrary()
	bi := lib.BindingImport
	if bi == nil {
		return
	}
	for _, b := range lib.Bindings {
		if _, ok := b.BoundToken(bi.Alias); ok {
			return
		}
	}
	if bi.Added {
		delete(d.Imports, bi.Alias)
		if len(d.Imports) == 0 {
			d.Imports = nil
		}
	}
	lib.BindingImport = nil
}

// BindingIssue explains why a bound token will not resolve as intended: its
// design-system token is missing or has another type. Empty when it is fine
// or not bound to a design-system token.
func (d *Document) BindingIssue(name string) string {
	lib := d.ComponentLibrary()
	if lib == nil {
		return ""
	}
	token, ok := lib.Bindings[name].BoundToken(lib.bindingAlias())
	if !ok {
		return ""
	}
	system := d.Library(lib.BindingImport.Alias)
	if system == nil {
		return "The design system is unavailable"
	}
	v := system.Variables[token]
	if v == nil {
		return token + " is missing from the design system"
	}
	if i := lib.ContractIndex(name); i >= 0 && v.Type != lib.Contract[i].Type {
		return fmt.Sprintf("Type mismatch: %s is a %s, the contract needs a %s", token, v.Type, lib.Contract[i].Type)
	}
	return ""
}

// BindingProposal pairs a contract token with a design-system token that
// probably means the same thing. Reason is "name" or "alias".
type BindingProposal struct {
	Contract, Token, Reason string
}

// contractAliasGroups are names that mean the same thing in either direction.
var contractAliasGroups = [][]string{
	{"primary", "brand"},
	{"background", "surface", "bg"},
	{"foreground", "text", "fg"},
	{"radius", "radius-md", "rounded"},
	{"font-sans", "font", "font-family", "body-font"},
	{"border", "outline"},
	{"destructive", "danger", "error"},
	{"card", "surface-raised", "panel", "elevated"},
	{"muted", "surface-muted", "subtle"},
	{"muted-foreground", "text-muted", "muted-text", "text-secondary", "subtle-text"},
	{"destructive-foreground", "on-destructive", "on-danger", "on-error"},
	{"primary-foreground", "on-primary", "brand-foreground", "text-inverse"},
	{"secondary-foreground", "on-secondary"},
	{"ring", "focus", "focus-ring"},
}

// contractFallbacks are one-way guesses tried after the groups: a design
// system's name that often stands in for a contract token without being its
// synonym (a shadcn-style "input" border is usually just the border colour).
var contractFallbacks = map[string][]string{
	"primary":           {"accent"},
	"card":              {"surface"},
	"card-foreground":   {"foreground", "text", "fg"},
	"input":             {"border", "outline"},
	"ring":              {"brand", "primary"},
	"secondary":         {"surface-alt", "neutral"},
	"muted":             {"surface-alt"},
	"accent":            {"highlight", "surface-alt"},
	"accent-foreground": {"foreground", "text", "fg"},
}

func contractAliases(name string) []string {
	var out []string
	for _, group := range contractAliasGroups {
		if slices.Contains(group, name) {
			for _, other := range group {
				if other != name {
					out = append(out, other)
				}
			}
		}
	}
	return append(out, contractFallbacks[name]...)
}

// ProposeBindings suggests, for each unbound contract token, a token of
// system with the same type: the same name first, then the alias table. A
// design-system token also matches by its last dotted segment (color.brand is
// "brand"). Nothing is applied; the caller shows these for confirmation.
func (d *Document) ProposeBindings(system *Document) []BindingProposal {
	lib := d.ComponentLibrary()
	if lib == nil || system == nil {
		return nil
	}
	names := sortedKeys(system.Variables)
	find := func(vtype, want string) string {
		for _, byLast := range []bool{false, true} {
			for _, n := range names {
				key := n
				if byLast {
					key = n[strings.LastIndexByte(n, '.')+1:]
				}
				if key == want && system.Variables[n].Type == vtype && system.DesignSystem().Tokens[n].RenamedTo == "" {
					return n
				}
			}
		}
		return ""
	}
	var out []BindingProposal
	for _, token := range lib.Contract {
		if _, bound := lib.Bindings[token.Name]; bound {
			continue
		}
		if match := find(token.Type, token.Name); match != "" {
			out = append(out, BindingProposal{token.Name, match, "name"})
			continue
		}
		for _, alt := range contractAliases(token.Name) {
			if match := find(token.Type, alt); match != "" {
				out = append(out, BindingProposal{token.Name, match, "alias"})
				break
			}
		}
	}
	return out
}

// OpenBindingSystem loads the design system at path for proposing bindings.
func OpenBindingSystem(path string) (*Document, error) { return readBindingSystem(path) }
