package ble

// script_bindings.go: what a script can call. The "blueline" module looks up
// the design system's tokens, text styles, components and icons and returns
// references to them, so generated layers stay bound to the system, and
// measures text with the layout's measurer. console output is kept in the
// run's logs.

import (
	"blueline/internal/icons"
	"blueline/internal/jsrun"
	"errors"
	"fmt"
	"maps"
	"math"
	"strings"
	"sync"

	"github.com/MoeForge/moejs"
)

// scriptFunction is a function of the "blueline" module: its declaration in
// blueline.d.ts and the lookup it runs.
type scriptFunction struct {
	name, doc string
	params    []string // TypeScript parameters, one per argument
	result    string   // TypeScript result type
	call      func(e *scriptEnv, args []any) (any, error)
}

// scriptFunctions is the "blueline" module's host API. The module source,
// the natives a run installs and blueline.d.ts are all made from it.
var scriptFunctions = []scriptFunction{
	{
		"token", "`\"$alias:name\"` for a token of the attached design system, else `\"$name\"` for a variable of the design.",
		[]string{"name: TokenName"},
		"string",
		func(e *scriptEnv, a []any) (any, error) { return e.token(a[0]) },
	},
	{
		"textStyle", "The text style's properties, token references to spread into a text node.",
		[]string{"name: TextStyleName"},
		"TextStyleProps",
		func(e *scriptEnv, a []any) (any, error) { return e.textStyle(a[0]) },
	},
	{
		"component", "The reference of a reusable component, for a `ref` node.",
		[]string{"id: ComponentName"},
		"string",
		func(e *scriptEnv, a []any) (any, error) { return e.component(a[0]) },
	},
	{
		"icon", "A checked icon name in an Iconify icon set (Lucide by default).",
		[]string{"name: string", "library?: IconLibrary"},
		"string",
		func(e *scriptEnv, a []any) (any, error) { return e.icon(a[0], a[1]) },
	},
	{
		"measureText", "Sizes text as the layout would.",
		[]string{"content: string", "style: { textStyle: TextStyleName } | TextFont", "maxWidth?: number"},
		"{ width: number; height: number; lineCount: number }",
		func(e *scriptEnv, a []any) (any, error) { return e.measureText(a[0], a[1], a[2]) },
	},
}

// scriptFunctionsMarker is the line of blueline.d.ts that the declarations of
// scriptFunctions replace.
const scriptFunctionsMarker = "  // scriptFunctions\n"

// scriptFunctionDeclarations are the declarations of scriptFunctions for
// blueline.d.ts.
func scriptFunctionDeclarations() string {
	var b strings.Builder
	for _, f := range scriptFunctions {
		fmt.Fprintf(&b, "  /** %s */\n  export function %s(%s): %s;\n", f.doc, f.name, strings.Join(f.params, ", "), f.result)
	}
	return b.String()
}

var bluelineModule = sync.OnceValues(func() (*moejs.Module, error) {
	var src strings.Builder
	src.WriteString("const native = globalThis.__blueline;\nexport const defineScript = (script) => script;\n")
	for _, f := range scriptFunctions {
		fmt.Fprintf(&src, "export const %[1]s = native.%[1]s;\n", f.name)
	}
	return moejs.Compile("blueline", src.String())
})

// install gives the run the native functions the "blueline" module forwards
// to.
func (env *scriptEnv) install() error {
	native := make(map[string]any, len(scriptFunctions))
	for _, f := range scriptFunctions {
		native[f.name] = env.nativeLookup(len(f.params), f.call)
	}
	if err := env.js.SetGlobal("__blueline", native); err != nil {
		return fmt.Errorf("set global __blueline: %w", err)
	}
	return nil
}

// nativeLookup wraps a lookup as a native function taking up to arity
// arguments. Each call is recorded, so that a cached run is used again only
// while the lookups it made answer as before.
func (env *scriptEnv) nativeLookup(arity int, lookup func(*scriptEnv, []any) (any, error)) moejs.NativeFunc {
	return func(_ *moejs.Realm, _ moejs.Value, args []moejs.Value) (moejs.Value, error) {
		goArgs := make([]any, arity)
		for i := range goArgs {
			if i < len(args) {
				v, err := env.js.ToGo(args[i])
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
		return env.js.FromGo(v)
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
		maps.Copy(props, styled)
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
	if similar := jsrun.Similar(name, known, 3); len(similar) > 0 {
		msg += "; similar: " + strings.Join(similar, ", ")
	}
	return errors.New(msg)
}
