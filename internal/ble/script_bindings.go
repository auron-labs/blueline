package ble

// script_bindings.go: what a script can call. The "blueline" module looks up
// the design system's tokens, text styles, components and icons and returns
// references to them, so generated layers stay bound to the system, and
// measures text with the layout's measurer. console output is kept in the
// run's logs.

import (
	"blueline/internal/icons"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/MoeForge/moejs"
)

// bluelineModuleSource is the module a script imports from "blueline". It
// forwards to the native functions installed for the run.
const bluelineModuleSource = `
const native = globalThis.__blueline;
export const defineScript = (script) => script;
export const token = native.token;
export const textStyle = native.textStyle;
export const component = native.component;
export const icon = native.icon;
export const measureText = native.measureText;
`

const (
	maxScriptLogs     = 50
	maxScriptLogBytes = 500
)

var randomPrelude = sync.OnceValues(func() (*moejs.Script, error) {
	return moejs.CompileScript("prelude", `Math.random = globalThis.__random; delete globalThis.__random;`)
})

// install gives rt the native functions of a run and replaces Math.random with
// the node's seeded generator.
func (env *scriptEnv) install(rt *moejs.Runtime) error {
	seed := scriptSeed(env.n.ID)
	random := moejs.NativeFunc(func(*moejs.Realm, moejs.Value, []moejs.Value) (moejs.Value, error) {
		seed ^= seed << 13
		seed ^= seed >> 17
		seed ^= seed << 5
		return moejs.Number(float64(seed) / 4294967296.0), nil
	})
	native := map[string]any{
		"token":       env.nativeLookup(rt, 1, func(e *scriptEnv, a []any) (any, error) { return e.token(a[0]) }),
		"textStyle":   env.nativeLookup(rt, 1, func(e *scriptEnv, a []any) (any, error) { return e.textStyle(a[0]) }),
		"component":   env.nativeLookup(rt, 1, func(e *scriptEnv, a []any) (any, error) { return e.component(a[0]) }),
		"icon":        env.nativeLookup(rt, 2, func(e *scriptEnv, a []any) (any, error) { return e.icon(a[0], a[1]) }),
		"measureText": env.nativeLookup(rt, 3, func(e *scriptEnv, a []any) (any, error) { return e.measureText(a[0], a[1], a[2]) }),
	}
	console := map[string]any{}
	for _, level := range []string{"log", "warn", "error"} {
		console[level] = env.nativeLog(rt, level)
	}
	for name, v := range map[string]any{"__blueline": native, "__random": random, "console": console} {
		if err := rt.SetGlobal(name, v); err != nil {
			return fmt.Errorf("set global %s: %w", name, err)
		}
	}
	prelude, err := randomPrelude()
	if err != nil {
		return err
	}
	if _, err := rt.RunScript(prelude); err != nil {
		return fmt.Errorf("run script prelude: %w", err)
	}
	return nil
}

// nativeLookup wraps a lookup as a native function taking up to arity
// arguments. Each call is recorded, so that a cached run is used again only
// while the lookups it made answer as before.
func (env *scriptEnv) nativeLookup(rt *moejs.Runtime, arity int, lookup func(*scriptEnv, []any) (any, error)) moejs.NativeFunc {
	return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		goArgs := make([]any, arity)
		for i := range goArgs {
			if i < len(args) {
				v, err := rt.ToGo(args[i])
				if err != nil {
					return moejs.Value{}, fmt.Errorf("convert argument %d: %w", i, err)
				}
				goArgs[i] = v
			}
		}
		v, err := env.record(func(e *scriptEnv) (any, error) { return lookup(e, goArgs) })
		if err != nil {
			return moejs.Value{}, err
		}
		return rt.FromGo(v)
	}
}

func (env *scriptEnv) nativeLog(rt *moejs.Runtime, level string) moejs.NativeFunc {
	return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		if len(env.run.Logs) >= maxScriptLogs {
			return moejs.Undefined(), nil
		}
		parts := make([]string, len(args))
		for i, a := range args {
			if v, err := rt.ToGo(a); err == nil {
				if s, ok := v.(string); ok {
					parts[i] = s
					continue
				}
			}
			b, err := rt.AppendJSON(nil, a)
			if err != nil {
				b = []byte("[unprintable]")
			}
			parts[i] = string(b)
		}
		line := strings.Join(parts, " ")
		if level != "log" {
			line = level + ": " + line
		}
		if len(line) > maxScriptLogBytes {
			line = strings.ToValidUTF8(line[:maxScriptLogBytes], "") + "…"
		}
		env.run.Logs = append(env.run.Logs, line)
		return moejs.Undefined(), nil
	}
}

type scriptLookup struct {
	call   func(*scriptEnv) (any, error)
	result string
}

func lookupResult(v any, err error) string { return fmt.Sprintf("%v|%v", v, err) }

func (env *scriptEnv) record(call func(*scriptEnv) (any, error)) (any, error) {
	v, err := call(env)
	env.run.lookups = append(env.run.lookups, scriptLookup{call, lookupResult(v, err)})
	return v, err
}

func nameArg(fn string, v any) (string, error) {
	s, ok := v.(string)
	if !ok || s == "" {
		return "", fmt.Errorf("%s: a name is required", fn)
	}
	return s, nil
}

// scriptSystem is the design system that owns the design's tokens, text
// styles and components, with the prefix its references carry: the design
// itself when it is a system, else the attached one. owner is nil without one.
func (d *Document) scriptSystem() (owner *Document, prefix string, err error) {
	if d.DesignSystem() != nil {
		return d, "", nil
	}
	if d.Blueline == nil || d.Blueline.DesignSystemAlias == "" {
		return nil, "", nil
	}
	alias := d.Blueline.DesignSystemAlias
	owner = d.Library(alias)
	if owner == nil || owner.DesignSystem() == nil {
		return nil, "", fmt.Errorf("the attached design system %q could not be loaded", alias)
	}
	return owner, alias + ":", nil
}

func (env *scriptEnv) token(arg any) (any, error) {
	name, err := nameArg("token", arg)
	if err != nil {
		return nil, err
	}
	owner, prefix, err := env.d.scriptSystem()
	if err != nil {
		return nil, err
	}
	if owner != nil && owner.Variables[name] != nil {
		return "$" + prefix + name, nil
	}
	if env.d.Variables[name] != nil {
		return "$" + name, nil
	}
	var names []string
	if owner != nil {
		names = sortedKeys(owner.Variables)
	}
	return nil, unknownError("token", name, append(names, sortedKeys(env.d.Variables)...))
}

// textStyle returns the style's properties, token references to spread into a
// text node.
func (env *scriptEnv) textStyle(arg any) (any, error) {
	name, err := nameArg("textStyle", arg)
	if err != nil {
		return nil, err
	}
	return env.d.TextStyleProps(name)
}

// TextStyleProps returns the token references of the named text style of the
// design's own or attached system, qualified with the system's alias.
func (d *Document) TextStyleProps(name string) (map[string]any, error) {
	owner, prefix, err := d.scriptSystem()
	if err != nil {
		return nil, err
	}
	if owner == nil {
		return nil, errors.New("this design has no design system, so it has no text styles")
	}
	style, ok := owner.DesignSystem().TextStyles[name]
	if !ok {
		return nil, fmt.Errorf("unknown text style %q; available: %s", name, strings.Join(sortedKeys(owner.DesignSystem().TextStyles), ", "))
	}
	props := make(map[string]any, len(style.Properties))
	for property, ref := range style.Properties {
		props[property] = MapVariableRefs(ref, func(n string) string { return prefix + n })
	}
	return props, nil
}

// component returns the reference for a reusable component: a qualified id
// ("alias:id") of an imported system or library, or a component of the design
// itself. An id without an alias is looked up in the imports, then in the design.
func (env *scriptEnv) component(arg any) (any, error) {
	id, err := nameArg("component", arg)
	if err != nil {
		return nil, err
	}
	d := env.d
	if d.Reusable(id) != nil && strings.Contains(id, ":") {
		return id, nil
	}
	var known []string
	for _, alias := range sortedKeys(d.Imports) {
		lib := d.Library(alias)
		if lib == nil {
			continue
		}
		for _, c := range lib.Components() {
			if c.ID == id {
				return alias + ":" + id, nil
			}
			known = append(known, alias+":"+c.ID)
		}
	}
	if d.Reusable(id) != nil {
		return id, nil
	}
	for _, c := range d.Components() {
		known = append(known, c.ID)
	}
	return nil, unknownError("component", id, known)
}

func (env *scriptEnv) icon(nameArgv, libraryArg any) (any, error) {
	name, err := nameArg("icon", nameArgv)
	if err != nil {
		return nil, err
	}
	library, _ := libraryArg.(string)
	// Scripts stay network-free, so only the form is checked; check_design
	// reports names Iconify does not serve.
	if _, problem := icons.Resolve(library, name); problem != "" {
		return nil, errors.New(problem)
	}
	return name, nil
}

var measureStyleProps = []string{"fontFamily", "fontSize", "fontWeight", "letterSpacing", "lineHeight"}

// measureText sizes content as the layout would, in a text style or with
// explicit font properties, wrapped at maxWidth when it is given.
func (env *scriptEnv) measureText(contentArg, styleArg, maxWidthArg any) (any, error) {
	content, ok := contentArg.(string)
	if !ok {
		return nil, errors.New("measureText: content must be a string")
	}
	props := map[string]any{"content": content}
	style, _ := styleArg.(map[string]any)
	if name, ok := style["textStyle"].(string); ok {
		styled, err := env.d.TextStyleProps(name)
		if err != nil {
			return nil, err
		}
		for k, v := range styled {
			props[k] = v
		}
	}
	for _, k := range measureStyleProps {
		if v, ok := style[k]; ok {
			props[k] = v
		}
	}
	node := &Node{ID: "measure", Type: "text", props: props, doc: env.d, parent: env.n}
	theme := env.d.NodeTheme(env.n)
	meas := env.meas
	if meas == nil {
		meas = EstimateMeasurer{}
	}
	_, lineHeight := meas.MeasureText(node, env.d, theme, "Ag", -1, "auto")
	growth, wrap := "auto", -1.0
	if maxWidth, ok := Number(maxWidthArg); ok && maxWidth > 0 {
		growth, wrap = "fixed-width", maxWidth
	}
	w, h := meas.MeasureText(node, env.d, theme, content, wrap, growth)
	lines := 0
	if content != "" && lineHeight > 0 {
		lines = max(1, int(math.Round(h/lineHeight)))
	}
	return map[string]any{"width": w, "height": h, "lineCount": float64(lines)}, nil
}

// unknownError words a lookup of a name that does not exist, with the closest
// names that do.
func unknownError(kind, name string, known []string) error {
	msg := fmt.Sprintf("unknown %s %q", kind, name)
	if similar := closestNames(name, known, 3); len(similar) > 0 {
		msg += "; similar: " + strings.Join(similar, ", ")
	}
	return errors.New(msg)
}

// closestNames returns up to limit of names that resemble name, closest first.
// A name resembles another when one contains the other or they are a few edits
// apart; an "alias:" prefix does not count against a name that has none.
func closestNames(name string, names []string, limit int) []string {
	name = strings.ToLower(name)
	type match struct {
		name string
		rank int // 0 when one contains the other, else the edit distance
	}
	var matches []match
	for _, candidate := range slices.Compact(slices.Sorted(slices.Values(names))) {
		key := strings.ToLower(candidate)
		if !strings.Contains(name, ":") {
			key = key[strings.LastIndexByte(key, ':')+1:]
		}
		switch d := editDistance(name, key); {
		case strings.Contains(key, name) || strings.Contains(name, key):
			matches = append(matches, match{candidate, 0})
		case d <= max(2, utf8.RuneCountInString(name)/3):
			matches = append(matches, match{candidate, d})
		}
	}
	sort.SliceStable(matches, func(i, j int) bool { return matches[i].rank < matches[j].rank })
	out := make([]string, 0, min(limit, len(matches)))
	for _, m := range matches[:min(limit, len(matches))] {
		out = append(out, m.name)
	}
	return out
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}
