package editor

// html_react.go: writes the htmlElem tree as TSX function components, one per
// selected layer, from the same style model as the HTML export.

import (
	"bytes"
	"encoding/json"
	"errors"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"penpoc/internal/pen"
)

// componentFile is the name of the TSX file in a React export.
const componentFile = "components.tsx"

func isReactMode(mode string) bool { return mode == htmlReact || mode == htmlReactTailwind }

// buildReact renders each selected layer (every top-level layer when nothing
// is selected) as a component. Token-bound values stay as var(--token). Plain
// mode defines the variables in a style element inside each component, so a
// pasted component works as it is; Tailwind mode uses theme utilities, which
// only exist once the @theme block heading the file is in the project's CSS.
func (s *session) buildReact(opts htmlOptions) (*htmlExport, error) {
	tailwind := opts.Mode == htmlReactTailwind
	b := &htmlBuilder{s: s, tokens: newHTMLTokens(s.doc), assets: newHTMLAssets(opts.Assets == assetsEmbed)}
	rules := map[string]cssDecl{}
	var st styler = reactStyler{}
	if tailwind {
		st = reactTailwindStyler{rules: rules}
	}

	type component struct {
		name string
		root *htmlElem
	}
	var parts []component
	used := map[string]bool{}
	for _, e := range s.selectionRoots() {
		if root := b.component(e); root != nil {
			parts = append(parts, component{componentName(layerName(e), used), root})
		}
	}
	if len(parts) == 0 {
		return nil, errors.New("nothing to export")
	}

	tokens := b.tokens.rootCSS()
	if tailwind {
		tokens = ""
	}
	var out strings.Builder
	if tailwind {
		if theme := b.tokens.themeCSS(); theme != "" {
			out.WriteString("// Add to your Tailwind v4 stylesheet; the classes below use these tokens:\n//\n")
			out.WriteString("// " + strings.ReplaceAll(strings.TrimRight(theme, "\n"), "\n", "\n// ") + "\n\n")
		}
	} else if tokens != "" {
		out.WriteString("const tokens = " + jsTemplate(tokens) + ";\n\n")
	}
	for i, c := range parts {
		if i > 0 {
			out.WriteString("\n")
		}
		out.WriteString("export function " + c.name + "() {\n  return (\n")
		depth := 2
		var styles []string
		if tokens != "" {
			styles = append(styles, "tokens")
		}
		if !tailwind {
			scope := `[data-component="` + c.name + `"]`
			c.root.attr("data-component", c.name)
			styles = append(styles, jsString(scope+","+scope+" *,"+scope+" ::before,"+scope+" ::after{box-sizing:border-box}"+scope+" svg,"+scope+" img{display:block}"))
		}
		if len(styles) > 0 {
			out.WriteString("    <>\n      <style>{" + strings.Join(styles, " + ") + "}</style>\n")
			depth = 3
		}
		writeJSX(&out, c.root, st, depth)
		if depth == 3 {
			out.WriteString("    </>\n")
		}
		out.WriteString("  );\n}\n")
	}

	export := &htmlExport{Files: map[string][]byte{componentFile: []byte(out.String())}, Warnings: b.assets.warnings}
	for name, data := range b.assets.files {
		export.Files[name] = data
	}
	return export, nil
}

// component builds a layer as the root of a component: placed in normal flow
// with the page defaults that the HTML page gives its container.
func (b *htmlBuilder) component(e *pen.Expanded) *htmlElem {
	r, ok := b.s.boxes[e]
	if !ok {
		return nil
	}
	el := b.node(e, parentCtx{box: r, absolute: true})
	if el == nil {
		return nil
	}
	kept := el.Decls[:0]
	for _, d := range el.Decls {
		switch d.Prop {
		case "left", "top":
			continue
		case "position":
			d.Value = "relative"
		}
		kept = append(kept, d)
	}
	el.Decls = kept
	for axis, mode := range b.themeDiff(e) {
		el.attr("data-"+cssIdent(axis), mode)
	}
	defaults := []cssDecl{{Prop: "line-height", Value: "normal"}, {Prop: "font-family", Value: "sans-serif"}}
	for _, d := range defaults {
		if !hasDecl(el.Decls, d.Prop) {
			el.Decls = append(el.Decls, d)
		}
	}
	return el
}

func hasDecl(decls []cssDecl, prop string) bool {
	for _, d := range decls {
		if d.Prop == prop {
			return true
		}
	}
	return false
}

// componentName turns a layer name into a PascalCase identifier that no
// other component in the file uses.
func componentName(layer string, used map[string]bool) string {
	var name strings.Builder
	for _, word := range strings.FieldsFunc(layer, func(r rune) bool {
		return r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		name.WriteString(strings.ToUpper(word[:1]) + word[1:])
	}
	base := name.String()
	switch {
	case base == "":
		base = "Component"
	case base[0] >= '0' && base[0] <= '9':
		base = "Layer" + base
	}
	candidate := base
	for i := 2; used[candidate]; i++ {
		candidate = base + strconv.Itoa(i)
	}
	used[candidate] = true
	return candidate
}

// reactStyler writes declarations as a style object.
type reactStyler struct{}

func (reactStyler) attr(decls []cssDecl) string {
	var props []string
	index := map[string]int{}
	for _, d := range decls {
		prop := reactProp(d.Prop) + ": " + reactValue(d.Prop, d.Value)
		// Repeated keys are an error in a TS object literal; the last wins, as in CSS.
		if i, dup := index[d.Prop]; dup {
			props[i] = prop
			continue
		}
		index[d.Prop] = len(props)
		props = append(props, prop)
	}
	if len(props) == 0 {
		return ""
	}
	return " style={{ " + strings.Join(props, ", ") + " }}"
}

// reactTailwindStyler writes declarations as utility classes.
type reactTailwindStyler struct{ rules map[string]cssDecl }

func (t reactTailwindStyler) attr(decls []cssDecl) string {
	return attrString("className", twClasses(decls, t.rules))
}

// reactProp is a CSS property as a style object key.
func reactProp(prop string) string { return camelCase(prop) }

// camelCase joins hyphenated words.
func camelCase(s string) string {
	var b strings.Builder
	for i, word := range strings.Split(s, "-") {
		if i > 0 && word != "" {
			word = strings.ToUpper(word[:1]) + word[1:]
		}
		b.WriteString(word)
	}
	return b.String()
}

// reactUnitless are the properties whose numbers React leaves without a unit,
// so a pixel length there has to stay a string.
var reactUnitless = map[string]bool{
	"line-height": true, "opacity": true, "font-weight": true, "flex": true, "flex-grow": true,
	"flex-shrink": true, "z-index": true, "order": true, "stroke-width": true, "zoom": true,
}

var (
	numberValue = regexp.MustCompile(`^-?\d+(\.\d+)?$`)
	pixelValue  = regexp.MustCompile(`^(-?\d+(\.\d+)?)px$`)
)

// reactValue is a CSS value as a JavaScript expression: a number when React
// would write the same CSS from it, otherwise a string.
func reactValue(prop, value string) string {
	if numberValue.MatchString(value) {
		return value
	}
	if m := pixelValue.FindStringSubmatch(value); m != nil && !reactUnitless[prop] {
		return m[1]
	}
	return jsString(value)
}

// jsString quotes s as a JavaScript string literal.
func jsString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

// jsTemplate quotes s as a multi-line template literal.
func jsTemplate(s string) string {
	s = strings.NewReplacer("\\", "\\\\", "`", "\\`", "${", "\\${").Replace(s)
	return "`\n" + s + "`"
}

var hyphenAttr = regexp.MustCompile(`(\s)([a-z]+(?:-[a-z]+)+)=`)

// reactAttr is an HTML or SVG attribute name as JSX spells it.
func reactAttr(name string) string {
	if strings.HasPrefix(name, "data-") || strings.HasPrefix(name, "aria-") {
		return name
	}
	return camelCase(name)
}

// writeJSX writes an element and its children, one element per line.
func writeJSX(b *strings.Builder, el *htmlElem, st styler, depth int) {
	indent := strings.Repeat("  ", depth)
	b.WriteString(indent + "<" + el.Tag)
	for _, a := range el.Attrs {
		b.WriteString(" " + reactAttr(a[0]) + `="` + xmlEscape(a[1]) + `"`)
	}
	b.WriteString(st.attr(el.Decls))
	switch {
	case len(el.Children) > 0:
		b.WriteString(">\n")
		for _, k := range el.Children {
			writeJSX(b, k, st, depth+1)
		}
		b.WriteString(indent + "</" + el.Tag + ">\n")
	case el.Text != "":
		b.WriteString(">{" + jsString(html.UnescapeString(el.Text)) + "}</" + el.Tag + ">\n")
	case el.Inner != "":
		inner := hyphenAttr.ReplaceAllStringFunc(el.Inner, func(m string) string {
			return m[:1] + camelCase(m[1:len(m)-1]) + "="
		})
		b.WriteString(">" + inner + "</" + el.Tag + ">\n")
	default:
		b.WriteString(" />\n")
	}
}
