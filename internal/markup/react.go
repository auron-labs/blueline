package markup

// react.go: writes the htmlElem tree as TSX function components, one per
// selected layer, from the same style model as the HTML export.

import (
	"blueline/internal/ble"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"html"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const componentFile = "components.tsx"

func IsReactMode(mode string) bool { return mode == ModeReact || mode == ModeReactTailwind }

// buildReact renders each selected layer (every top-level layer when nothing
// is selected) as a component. Token-bound values stay as var(--token). Plain
// mode defines the variables in a style element inside each component, so a
// pasted component works as it is; Tailwind mode uses theme utilities, which
// only exist once the @theme block heading the file is in the project's CSS.
func buildReact(src Source, opts Options) (*Result, error) {
	tailwind := opts.Mode == ModeReactTailwind
	b := newBuilder(src, opts.Assets == AssetsEmbed)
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
	for _, e := range src.Roots {
		if root := b.component(e); root != nil {
			parts = append(parts, component{componentName(e.Name(), used), root})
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

	export := &Result{Files: map[string][]byte{componentFile: []byte(out.String())}, Main: componentFile, Warnings: b.assets.warnings}
	for name, data := range b.assets.files {
		export.Files[name] = data
	}
	return export, nil
}

// component builds a layer as the root of a component: placed in normal flow
// with the page defaults that the HTML page gives its container.
func (b *htmlBuilder) component(e *ble.Expanded) *htmlElem {
	r, ok := b.layout.Boxes[e]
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
	diff := b.themeDiff(e)
	for _, axis := range slices.Sorted(maps.Keys(diff)) {
		el.attr("data-"+cssIdent(axis), diff[axis])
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

type reactStyler struct{}

func (reactStyler) attr(decls []cssDecl) string {
	var props []string
	index := map[string]int{}
	for _, d := range decls {
		prop := camelCase(d.Prop) + ": " + reactValue(d.Prop, d.Value)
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

type reactTailwindStyler struct{ rules map[string]cssDecl }

func (t reactTailwindStyler) attr(decls []cssDecl) string {
	return attrString("className", twClasses(decls, t.rules))
}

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
	numberValue = regexp.MustCompile(`^-?(\d+(\.\d+)?|\.\d+)$`)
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

func jsString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.Encode(s)
	return strings.TrimSuffix(buf.String(), "\n")
}

func jsTemplate(s string) string {
	s = strings.NewReplacer("\\", "\\\\", "`", "\\`", "${", "\\${").Replace(s)
	return "`\n" + s + "`"
}

func reactAttr(name string) string {
	if strings.HasPrefix(name, "data-") || strings.HasPrefix(name, "aria-") {
		return name
	}
	return camelCase(name)
}

func jsxifyXMLFragment(inner string) string {
	parts, err := parseXMLFragment(inner)
	if err != nil {
		return ""
	}
	var out strings.Builder
	for _, part := range parts {
		writeXMLPartAsJSX(&out, part)
	}
	return out.String()
}

func writeXMLPartAsJSX(out *strings.Builder, part *xmlPart) {
	if part.kind == xmlTextPart {
		out.WriteString("{" + jsString(part.text) + "}")
		return
	}
	if part.kind != xmlElementPart {
		return
	}
	out.WriteByte('<')
	out.WriteString(part.name.Local)
	for _, attr := range part.attrs {
		name, ok := jsxAttrName(attr)
		if !ok {
			continue
		}
		if attr.Name.Space == "" && attr.Name.Local == "style" {
			if style := reactStyleObject(attr.Value); style != "" {
				out.WriteByte(' ')
				out.WriteString(style)
			}
			continue
		}
		out.WriteByte(' ')
		out.WriteString(name)
		out.WriteByte('=')
		out.WriteString(jsxAttrValue(attr.Value))
	}
	if len(part.children) == 0 {
		out.WriteString(" />")
		return
	}
	out.WriteByte('>')
	for _, child := range part.children {
		writeXMLPartAsJSX(out, child)
	}
	out.WriteString("</")
	out.WriteString(part.name.Local)
	out.WriteByte('>')
}

func jsxAttrName(attr xml.Attr) (string, bool) {
	if attr.Name.Local == "xmlns" || attr.Name.Space == "xmlns" {
		return "", false
	}
	if attr.Name.Space == "xlink" && attr.Name.Local == "href" {
		return "xlinkHref", true
	}
	name := attr.Name.Local
	if attr.Name.Space != "" {
		name = attr.Name.Space + "-" + name
	}
	if attr.Name.Space == "" {
		switch name {
		case "class":
			return "className", true
		case "for":
			return "htmlFor", true
		}
		if strings.HasPrefix(name, "data-") || strings.HasPrefix(name, "aria-") {
			return name, true
		}
	}
	return camelCase(name), true
}

func jsxAttrValue(value string) string {
	if safeJSXAttrValue(value) {
		return `"` + value + `"`
	}
	return "{" + jsString(value) + "}"
}

func safeJSXAttrValue(value string) bool {
	if strings.ContainsAny(value, "\"&<>{}\n\r\t") {
		return false
	}
	for _, r := range value {
		if r < ' ' {
			return false
		}
	}
	return true
}

func reactStyleObject(style string) string {
	var props []string
	index := map[string]int{}
	for _, declaration := range splitCSSDeclarations(style) {
		prop, value, found := strings.Cut(declaration, ":")
		prop = strings.TrimSpace(prop)
		if !strings.HasPrefix(prop, "--") {
			prop = strings.ToLower(prop)
		}
		value = strings.TrimSpace(value)
		if !found || prop == "" || value == "" {
			continue
		}
		key := camelCase(prop)
		if strings.HasPrefix(prop, "--") || !validJSIdentifier(key) {
			key = jsString(prop)
		}
		item := key + ": " + reactValue(prop, value)
		if i, duplicate := index[prop]; duplicate {
			props[i] = item
			continue
		}
		index[prop] = len(props)
		props = append(props, item)
	}
	if len(props) == 0 {
		return ""
	}
	return "style={{ " + strings.Join(props, ", ") + " }}"
}

func splitCSSDeclarations(style string) []string {
	var out []string
	start := 0
	depth := 0
	var quote byte
	escaped := false
	for i := range len(style) {
		c := style[i]
		if escaped {
			escaped = false
			continue
		}
		if quote != 0 {
			switch c {
			case '\\':
				escaped = true
			case quote:
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"':
			quote = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				out = append(out, style[start:i])
				start = i + 1
			}
		}
	}
	return append(out, style[start:])
}

func validJSIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		letter := c == '_' || c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
		if letter || i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}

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
		b.WriteString(">" + jsxifyXMLFragment(el.Inner) + "</" + el.Tag + ">\n")
	default:
		b.WriteString(" />\n")
	}
}
