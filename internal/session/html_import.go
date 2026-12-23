package session

// html_import.go reads a pasted HTML snippet into the DOMCapture that
// ImportDOMCapture turns into layers. The markup is never laid out or run, so
// only inline styles and a few element defaults apply, and layers size
// themselves instead of taking a page's geometry.

import (
	"blueline/internal/ble"
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"image"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	maxHTMLBytes    = maxCaptureImageBytes
	maxHTMLElements = 5000
	maxHTMLImages   = 60
	htmlPageWidth   = 800.0
	// htmlGlyphWidth estimates a character's width as a share of the font
	// size, to tell which text has to wrap.
	htmlGlyphWidth = 0.6

	sizeFill = "fill_container"
	sizeFit  = "fit_content"

	htmlPlaceholderColor = "#E5E7EB"
)

// ErrHTMLTooLarge reports a snippet beyond the size or element limits.
var ErrHTMLTooLarge = errors.New("HTML is too large to paste")

// domSizing is the layer width and height, a number or a sizing keyword, of an
// element that was never laid out.
type domSizing struct{ width, height any }

// htmlImage is an <img> waiting for its bytes to decide its size, or to become
// a placeholder.
type htmlImage struct {
	el        *domElement
	label     string
	maxWidth  float64
	width     float64 // 0 when the markup gives none
	height    float64
	fromStyle domSizing
}

var htmlElements = atomSet(
	atom.A, atom.Abbr, atom.Address, atom.Area, atom.Article, atom.Aside, atom.Audio, atom.B, atom.Base, atom.Bdi,
	atom.Bdo, atom.Blockquote, atom.Body, atom.Br, atom.Button, atom.Canvas, atom.Caption, atom.Center, atom.Cite,
	atom.Code, atom.Col, atom.Colgroup, atom.Data, atom.Datalist, atom.Dd, atom.Del, atom.Details, atom.Dfn,
	atom.Dialog, atom.Div, atom.Dl, atom.Dt, atom.Em, atom.Embed, atom.Fieldset, atom.Figcaption, atom.Figure,
	atom.Font, atom.Footer, atom.Form, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Head, atom.Header,
	atom.Hr, atom.Html, atom.I, atom.Iframe, atom.Img, atom.Input, atom.Ins, atom.Kbd, atom.Label, atom.Legend,
	atom.Li, atom.Link, atom.Main, atom.Map, atom.Mark, atom.Menu, atom.Meta, atom.Meter, atom.Nav, atom.Noscript,
	atom.Object, atom.Ol, atom.Optgroup, atom.Option, atom.Output, atom.P, atom.Picture, atom.Pre, atom.Progress,
	atom.Q, atom.S, atom.Samp, atom.Script, atom.Section, atom.Select, atom.Slot, atom.Small, atom.Source,
	atom.Span, atom.Strong, atom.Style, atom.Sub, atom.Summary, atom.Sup, atom.Table, atom.Tbody, atom.Td,
	atom.Template, atom.Textarea, atom.Tfoot, atom.Th, atom.Thead, atom.Time, atom.Title, atom.Tr, atom.Track,
	atom.U, atom.Ul, atom.Var, atom.Video, atom.Wbr,
)

var htmlDropped = atomSet(
	atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Head, atom.Link, atom.Meta, atom.Title, atom.Base,
	atom.Iframe, atom.Object, atom.Embed, atom.Audio, atom.Video, atom.Canvas, atom.Wbr, atom.Datalist,
)

// htmlPhrasing is the markup that formats text: it joins the surrounding text
// run, and on its own is as wide as its content.
var htmlPhrasing = atomSet(
	atom.A, atom.Abbr, atom.B, atom.Bdi, atom.Bdo, atom.Cite, atom.Code, atom.Data, atom.Del, atom.Dfn, atom.Em,
	atom.Font, atom.I, atom.Ins, atom.Kbd, atom.Label, atom.Mark, atom.Q, atom.S, atom.Samp, atom.Small, atom.Span,
	atom.Strong, atom.Sub, atom.Sup, atom.Time, atom.U, atom.Var,
)

// htmlInlineBoxes are boxes that, like phrasing, are only as wide as their
// content.
var htmlInlineBoxes = atomSet(atom.Button, atom.Img, atom.Svg, atom.Input, atom.Select, atom.Textarea)

// htmlTextBlocks always read their inline markup as part of their text.
var htmlTextBlocks = atomSet(atom.P, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Pre)

// htmlDefaults stands in for the browser's own styles where an element would
// otherwise be unrecognisable. Inline styles override them.
var htmlDefaults = map[atom.Atom]string{
	atom.H1:       "font-size:32px;font-weight:700",
	atom.H2:       "font-size:24px;font-weight:700",
	atom.H3:       "font-size:19px;font-weight:700",
	atom.H4:       "font-weight:700",
	atom.H5:       "font-size:13px;font-weight:700",
	atom.H6:       "font-size:11px;font-weight:700",
	atom.B:        "font-weight:700",
	atom.Strong:   "font-weight:700",
	atom.Th:       "font-weight:700",
	atom.I:        "font-style:italic",
	atom.Em:       "font-style:italic",
	atom.U:        "text-decoration:underline",
	atom.Center:   "text-align:center",
	atom.Tr:       "display:flex",
	atom.Button:   "display:flex;justify-content:center;padding:8px 16px;border:1px solid #c4c4c4;border-radius:6px;background:#efefef",
	atom.Input:    "display:flex;padding:6px 8px;border:1px solid #c4c4c4;border-radius:4px",
	atom.Select:   "display:flex;padding:6px 8px;border:1px solid #c4c4c4;border-radius:4px",
	atom.Textarea: "padding:6px 8px;border:1px solid #c4c4c4;border-radius:4px",
}

func atomSet(atoms ...atom.Atom) map[atom.Atom]bool {
	set := make(map[atom.Atom]bool, len(atoms))
	for _, a := range atoms {
		set[a] = true
	}
	return set
}

// IsHTMLSnippet reports whether text is markup that starts with an HTML
// element, after any doctype and comments. SVG is not HTML here.
func IsHTMLSnippet(text string) bool {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "<") {
		return false
	}
	name := firstTag(text)
	if htmlElements[atom.Lookup([]byte(name))] {
		return true
	}
	// A custom element, as opposed to an address in angle brackets.
	return strings.Contains(name, "-") && strings.Contains(strings.ToLower(text), "</"+name+">")
}

// firstTag is the name of the element that opens markup, "" when something
// other than a doctype, comment or space comes first.
func firstTag(markup string) string {
	z := html.NewTokenizer(strings.NewReader(markup))
	for {
		token := z.Next()
		if token == html.StartTagToken || token == html.SelfClosingTagToken {
			name, _ := z.TagName()
			return string(name)
		}
		blank := token == html.TextToken && strings.TrimSpace(string(z.Text())) == ""
		if !blank && token != html.CommentToken && token != html.DoctypeToken {
			return ""
		}
	}
}

// ParseHTMLSnippet reads an HTML fragment or document for ImportDOMCapture. It
// does no I/O; call LoadHTMLImages before importing.
func ParseHTMLSnippet(markup string) (*DOMCapture, error) {
	if len(markup) > maxHTMLBytes {
		return nil, ErrHTMLTooLarge
	}
	switch firstTag(markup) {
	case "thead", "tbody", "tfoot", "tr", "td", "th":
		markup = "<table>" + markup + "</table>" // the parser drops table parts outside one
	}
	doc, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		return nil, fmt.Errorf("parse HTML: %w", err)
	}
	body := findElement(doc, atom.Body)
	if body == nil {
		return nil, errors.New("parse HTML: no body")
	}
	r := &htmlReader{capture: &DOMCapture{Images: map[string]string{}, label: "Paste"}}
	page := htmlParent{font: domFont{Size: 16, Color: "#000000"}, width: htmlPageWidth, definite: true}
	root := r.element(body, page)
	if r.elements > maxHTMLElements {
		return nil, ErrHTMLTooLarge
	}
	if root == nil || len(root.Children) == 0 {
		return nil, errors.New("parse HTML: nothing to show")
	}
	if only := root.Children[0]; len(root.Children) == 1 && len(only.Children) > 0 && htmlAttr(body, "style") == "" {
		root = only
	}
	if root.sizing.width == sizeFill {
		root.sizing.width = htmlPageWidth
	}
	root.BG = cmp.Or(root.BG, "#FFFFFF")
	var title string
	if t := findElement(doc, atom.Title); t != nil {
		title = strings.Join(strings.Fields(textContent(t)), " ")
	}
	identified := ""
	if strings.ContainsAny(root.Name, "#.") {
		identified = root.Name
	}
	root.Name = cmp.Or(Truncate(title, 64), identified, "Pasted HTML")
	r.capture.Root = root
	return r.capture, nil
}

// NeedsFetch reports whether loading the snippet's images uses the network.
func (c *DOMCapture) NeedsFetch() bool {
	for _, img := range c.htmlImages {
		if !strings.HasPrefix(img.el.Src, "data:") {
			return true
		}
	}
	return false
}

// LoadHTMLImages gathers a parsed snippet's images, sizing each from its bytes
// and turning those that cannot be read into placeholders. It blocks on the
// network when NeedsFetch.
func (c *DOMCapture) LoadHTMLImages() {
	c.loadImages()
	for _, img := range c.htmlImages {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(c.imageData[img.el.Src]))
		if err != nil || cfg.Width == 0 || cfg.Height == 0 {
			img.placeholder()
			c.placeholders++
			continue
		}
		w, h := img.width, img.height
		ratio := float64(cfg.Height) / float64(cfg.Width)
		switch {
		case w == 0 && h == 0:
			w = min(float64(cfg.Width), img.maxWidth)
			h = w * ratio
		case w == 0:
			w = h / ratio
		case h == 0:
			h = w * ratio
		}
		img.el.W, img.el.H = w, h
		img.el.sizing = &domSizing{
			width:  cmp.Or(img.fromStyle.width, any(ble.RoundTo(w, 2))),
			height: cmp.Or(img.fromStyle.height, any(ble.RoundTo(h, 2))),
		}
	}
}

// placeholder stands a labelled box in for an image there are no bytes for.
func (img htmlImage) placeholder() {
	el := img.el
	el.Src = ""
	el.BG = cmp.Or(el.BG, htmlPlaceholderColor)
	el.Flex = &domFlex{Dir: "column", Justify: "center", Align: "center", Padding: [4]float64{8, 8, 8, 8}}
	el.Children = []*domElement{{
		Tag: "#text", Name: "text", Text: img.label, Lines: 1,
		Font: &domFont{Size: 12, Color: "#4B5563"},
	}}
}

func findElement(n *html.Node, a atom.Atom) *html.Node {
	if n.Type == html.ElementNode && n.DataAtom == a {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findElement(c, a); found != nil {
			return found
		}
	}
	return nil
}

func htmlAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasHTMLAttr(n *html.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Key == key {
			return true
		}
	}
	return false
}

func textContent(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	if htmlDropped[n.DataAtom] && n.DataAtom != atom.Title {
		return ""
	}
	var out strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out.WriteString(textContent(c))
	}
	return out.String()
}

type htmlReader struct {
	capture  *DOMCapture
	elements int
}

// htmlParent is what an element takes from the one around it.
type htmlParent struct {
	font     domFont
	width    float64 // room for content, in pixels
	row      bool    // lays its children out horizontally
	definite bool    // its width does not come from its content
	preserve bool    // keeps white space
}

func (r *htmlReader) element(n *html.Node, parent htmlParent) *domElement {
	if htmlDropped[n.DataAtom] || hasHTMLAttr(n, "hidden") || n.DataAtom == atom.Input && htmlAttr(n, "type") == "hidden" {
		return nil
	}
	style := parseStyle(htmlDefaults[n.DataAtom] + ";" + htmlAttr(n, "style"))
	if style["display"] == "none" || style["visibility"] == "hidden" {
		return nil
	}
	if r.elements++; r.elements > maxHTMLElements {
		return nil
	}
	el := &domElement{Tag: n.Data, Name: htmlName(n)}
	paintFromStyle(el, style)
	el.Flex = flexFromStyle(style)
	sizing := htmlSizing(n, style, parent)
	el.sizing = &sizing

	inside := htmlParent{
		font:     fontFromStyle(parent.font, style),
		width:    parent.width,
		row:      el.Flex.Dir == "row",
		definite: sizing.width != sizeFit,
		preserve: parent.preserve || n.DataAtom == atom.Pre,
	}
	if w, ok := sizing.width.(float64); ok {
		inside.width = w
	}
	inside.width -= el.Flex.Padding[1] + el.Flex.Padding[3]
	if inside.row {
		count := 0
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && !htmlDropped[c.DataAtom] {
				count++
			}
		}
		if count > 1 {
			inside.width = (inside.width - el.Flex.Gap*float64(count-1)) / float64(count)
		}
	}
	inside.width = max(inside.width, 40)

	switch n.Data {
	case "img":
		r.image(el, n, style, parent)
	case "svg":
		svgPlaceholder(el, n)
	case "input", "textarea", "select":
		control(el, n, inside)
	case "hr":
		el.BG = cmp.Or(el.BG, "#C4C4C4")
		el.sizing.height = 1.0
	default:
		el.Children = r.children(n, inside)
	}
	return el
}

// children reads an element's content: child elements, and the runs of text
// between them.
func (r *htmlReader) children(n *html.Node, in htmlParent) []*domElement {
	mixed := htmlTextBlocks[n.DataAtom] || in.preserve
	for c := n.FirstChild; c != nil && !mixed; c = c.NextSibling {
		mixed = c.Type == html.TextNode && strings.TrimSpace(c.Data) != ""
	}
	var out []*domElement
	var run strings.Builder
	flush := func() {
		if text := collapseHTMLText(run.String(), in.preserve); text != "" {
			out = append(out, textRun(text, in))
			r.elements++
		}
		run.Reset()
	}
	for c := n.FirstChild; c != nil && r.elements <= maxHTMLElements; c = c.NextSibling {
		switch {
		case c.Type == html.TextNode:
			run.WriteString(c.Data)
		case c.Type != html.ElementNode:
		case c.DataAtom == atom.Br:
			run.WriteByte(0) // survives white space collapsing; the parser leaves no NULs of its own
		case mixed && plainPhrasing(c):
			run.WriteString(textContent(c))
		default:
			flush()
			if el := r.element(c, in); el != nil {
				out = append(out, el)
			}
		}
	}
	flush()
	return out
}

// plainPhrasing reports whether n can join a text run without losing a box or
// an inline style.
func plainPhrasing(n *html.Node) bool {
	if !htmlPhrasing[n.DataAtom] || htmlAttr(n, "style") != "" || hasHTMLAttr(n, "hidden") {
		return false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && !plainPhrasing(c) {
			return false
		}
	}
	return true
}

func collapseHTMLText(raw string, preserve bool) string {
	lines := strings.Split(raw, "\x00")
	if preserve {
		return strings.Trim(strings.Join(lines, "\n"), "\n")
	}
	for i, line := range lines {
		lines[i] = strings.Join(strings.FieldsFunc(line, func(c rune) bool { return strings.ContainsRune(" \t\n\r\f", c) }), " ")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// textRun is a text layer. Text that has to wrap, or to align within its
// parent, takes the parent's width in pixels: auto layout cannot size a
// content-fitted frame around text of unknown width.
func textRun(text string, in htmlParent) *domElement {
	font := in.font
	el := &domElement{Tag: "#text", Name: "text", Text: text, Font: &font, Lines: 1}
	longest := 0
	for line := range strings.SplitSeq(text, "\n") {
		longest = max(longest, utf8.RuneCountInString(line))
	}
	aligned := in.definite && !in.row && (font.Align == "center" || font.Align == "right" || font.Align == "end")
	if aligned || float64(longest)*font.Size*htmlGlyphWidth > in.width {
		el.Lines, el.W = 2, in.width
	}
	return el
}

func (r *htmlReader) image(el *domElement, n *html.Node, style map[string]string, parent htmlParent) {
	src := strings.TrimSpace(htmlAttr(n, "src"))
	label := strings.TrimSpace(htmlAttr(n, "alt"))
	if label == "" && src != "" && !strings.HasPrefix(src, "data:") {
		file, _, _ := strings.Cut(src, "?")
		label = path.Base(file)
	}
	label = Truncate(cmp.Or(label, "Image"), 64)
	el.Name = label

	img := htmlImage{el: el, label: label, maxWidth: parent.width}
	img.width, _ = cssLength(cmp.Or(style["width"], htmlAttr(n, "width")), 0)
	img.height, _ = cssLength(cmp.Or(style["height"], htmlAttr(n, "height")), 0)
	if style["width"] == "100%" {
		img.fromStyle.width, img.width = sizeFill, parent.width
	}
	if img.width > 0 {
		el.sizing.width = cmp.Or(img.fromStyle.width, any(img.width))
	}
	if img.height > 0 {
		el.sizing.height = img.height
	}

	lower := strings.ToLower(src)
	loadable := strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
	if !loadable || len(r.capture.htmlImages) >= maxHTMLImages {
		img.placeholder()
		r.capture.placeholders++
		return
	}
	el.Src = src
	if strings.HasPrefix(src, "data:") {
		r.capture.Images[src] = src
	}
	r.capture.htmlImages = append(r.capture.htmlImages, img)
}

// svgPlaceholder keeps an inline SVG's space: its shapes need a browser to
// resolve them.
func svgPlaceholder(el *domElement, n *html.Node) {
	el.Name = cmp.Or(htmlAttr(n, "aria-label"), el.Name)
	el.BG = cmp.Or(el.BG, htmlPlaceholderColor)
	for _, side := range []struct {
		attr string
		size *any
	}{{"width", &el.sizing.width}, {"height", &el.sizing.height}} {
		if _, set := (*side.size).(float64); set {
			continue
		}
		v, ok := cssLength(htmlAttr(n, side.attr), 0)
		if !ok {
			v = 24
		}
		*side.size = v
	}
}

// control shows a form control as its box and the text a browser would put in
// it.
func control(el *domElement, n *html.Node, in htmlParent) {
	kind := strings.ToLower(htmlAttr(n, "type"))
	typed := false // a field to type in, which has a width of its own
	var text string
	switch {
	case n.DataAtom == atom.Textarea:
		text, typed = strings.TrimSpace(textContent(n)), true
	case n.DataAtom == atom.Select:
		text = selectedOption(n)
	case kind == "checkbox" || kind == "radio":
		el.sizing = &domSizing{width: 16.0, height: 16.0}
		if kind == "radio" {
			el.Radius = []float64{8, 8, 8, 8}
		}
		return
	case kind == "submit" || kind == "button" || kind == "reset":
		text = cmp.Or(htmlAttr(n, "value"), map[string]string{"submit": "Submit", "reset": "Reset"}[kind])
	default:
		text, typed = htmlAttr(n, "value"), true
		if kind == "password" {
			text = strings.Repeat("•", utf8.RuneCountInString(text))
		}
	}
	if typed && el.sizing.width == sizeFit {
		el.sizing.width = 200.0
	}
	if text == "" {
		if text = htmlAttr(n, "placeholder"); text != "" {
			in.font.Color = "#767676"
		}
	}
	if text != "" {
		el.Children = []*domElement{textRun(text, in)}
		return
	}
	if el.sizing.height == sizeFit {
		el.sizing.height = 32.0
	}
}

func selectedOption(n *html.Node) string {
	var first, selected *html.Node
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.DataAtom == atom.Option {
			first = cmp.Or(first, n)
			if hasHTMLAttr(n, "selected") {
				selected = cmp.Or(selected, n)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(n)
	if option := cmp.Or(selected, first); option != nil {
		return strings.TrimSpace(textContent(option))
	}
	return ""
}

// htmlName names a layer as the browser capture does: tag#id or tag.class.
func htmlName(n *html.Node) string {
	if id := htmlAttr(n, "id"); id != "" {
		return n.Data + "#" + id
	}
	if classes := strings.Fields(htmlAttr(n, "class")); len(classes) > 0 {
		return n.Data + "." + classes[0]
	}
	return n.Data
}

func htmlSizing(n *html.Node, style map[string]string, parent htmlParent) domSizing {
	s := domSizing{width: sizeFit, height: sizeFit}
	grow, _ := strconv.ParseFloat(cmp.Or(style["flex-grow"], firstField(style["flex"])), 64)
	inline := htmlPhrasing[n.DataAtom] || htmlInlineBoxes[n.DataAtom] || strings.HasPrefix(style["display"], "inline")
	switch {
	case parent.row && (grow > 0 || n.DataAtom == atom.Td || n.DataAtom == atom.Th):
		s.width = sizeFill
	case !parent.row && !inline:
		s.width = sizeFill
	}
	if !parent.row && grow > 0 {
		s.height = sizeFill
	}
	for _, side := range []struct {
		value string
		size  *any
	}{{style["width"], &s.width}, {style["height"], &s.height}} {
		if side.value == "100%" {
			*side.size = sizeFill
		} else if v, ok := cssLength(side.value, parent.font.Size); ok {
			*side.size = v
		}
	}
	return s
}

// parseStyle reads declarations by property; a later one wins.
func parseStyle(css string) map[string]string {
	style := map[string]string{}
	for _, declaration := range splitTopLevel(css, ';') {
		property, value, ok := strings.Cut(declaration, ":")
		value, _, _ = strings.Cut(value, "!")
		if value = strings.TrimSpace(value); ok && value != "" {
			style[strings.ToLower(strings.TrimSpace(property))] = value
		}
	}
	return style
}

// cssLength reads a non-negative length in px, rem or em (of emSize, 16 when
// 0). A bare number is px.
func cssLength(value string, emSize float64) (float64, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	scale := 1.0
	if v, ok := strings.CutSuffix(value, "rem"); ok {
		value, scale = v, 16
	} else if v, ok := strings.CutSuffix(value, "em"); ok {
		value, scale = v, cmp.Or(emSize, 16)
	} else {
		value = strings.TrimSuffix(value, "px")
	}
	v, err := strconv.ParseFloat(value, 64)
	// The bound also rejects Inf and NaN, which a layer cannot store.
	if err != nil || !(v >= 0 && v <= 1e5) {
		return 0, false
	}
	return v * scale, true
}

func firstField(s string) string {
	if fields := strings.Fields(s); len(fields) > 0 {
		return fields[0]
	}
	return ""
}

// cssBox expands the one to four values of a shorthand such as padding.
func cssBox(value string) (box [4]float64) {
	fields := strings.Fields(value)
	v := make([]float64, 0, len(fields))
	for _, field := range fields {
		length, _ := cssLength(field, 0)
		v = append(v, length)
	}
	switch len(v) {
	case 1:
		return [4]float64{v[0], v[0], v[0], v[0]}
	case 2:
		return [4]float64{v[0], v[1], v[0], v[1]}
	case 3:
		return [4]float64{v[0], v[1], v[2], v[1]}
	case 4:
		return [4]float64{v[0], v[1], v[2], v[3]}
	}
	return box
}

var cssSides = [4]string{"top", "right", "bottom", "left"}

func flexFromStyle(style map[string]string) *domFlex {
	f := &domFlex{Dir: "column", Padding: cssBox(style["padding"])}
	for i, side := range cssSides {
		if v, ok := cssLength(style["padding-"+side], 0); ok {
			f.Padding[i] = v
		}
	}
	if display := style["display"]; display == "flex" || display == "inline-flex" {
		direction := cmp.Or(style["flex-direction"], firstField(style["flex-flow"]), "row")
		if strings.HasPrefix(direction, "row") {
			f.Dir = "row"
		}
		f.Reverse = strings.HasSuffix(direction, "reverse")
		f.Justify, f.Align = style["justify-content"], style["align-items"]
	}
	gap := style["column-gap"]
	if f.Dir == "column" {
		gap = style["row-gap"]
	}
	if gap == "" {
		// "gap: row column"
		if fields := strings.Fields(style["gap"]); len(fields) > 0 {
			gap = fields[0]
			if f.Dir == "row" {
				gap = fields[len(fields)-1]
			}
		}
	}
	f.Gap, _ = cssLength(gap, 0)
	return f
}

func paintFromStyle(el *domElement, style map[string]string) {
	el.BG = cmp.Or(style["background-color"], style["background"])
	if radius := cssBox(style["border-radius"]); radius != [4]float64{} {
		el.Radius = radius[:]
	}
	el.Shadow = style["box-shadow"]
	el.Opacity, _ = strconv.ParseFloat(style["opacity"], 64)
	el.Clip = style["overflow"] == "hidden"

	var border domBorder
	for i, side := range cssSides {
		for _, token := range splitTopLevel(cmp.Or(style["border-"+side], style["border"]), ' ') {
			if w, ok := cssLength(token, 0); ok {
				border.Widths[i] = w
			} else if _, ok := captureColor(token); ok {
				border.Colors[i] = token
			} else {
				border.Styles[i] = token
			}
		}
		if border.Widths[i] > 0 {
			el.Border = &border
		}
	}
}

func fontFromStyle(font domFont, style map[string]string) domFont {
	if v, ok := cssLength(style["font-size"], font.Size); ok && v > 0 {
		font.Size = v
	}
	font.Color = cmp.Or(style["color"], font.Color)
	font.Family = cmp.Or(style["font-family"], font.Family)
	font.Weight = cmp.Or(style["font-weight"], font.Weight)
	font.Style = cmp.Or(style["font-style"], font.Style)
	font.Align = cmp.Or(style["text-align"], font.Align)
	font.Decoration = cmp.Or(style["text-decoration"], style["text-decoration-line"], font.Decoration)
	return font
}
