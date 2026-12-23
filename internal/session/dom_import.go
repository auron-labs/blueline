package session

// dom_import.go turns a captured page (see dom_capture.js, or a payload from
// a browser extension) into editable layers: frames with auto layout for flex
// containers, strokes, radii, shadows, text, image fills copied into the
// project, and vector paths for inline SVG. The payload is untrusted data:
// no page script runs in the native process.

import (
	"blueline/internal/ble"
	"blueline/internal/fonts"
	"blueline/internal/rgba"
	"blueline/internal/webfetch"
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// DOMCapture is a recorded DOM subtree plus the images it references, as
// produced by the in-page capture script and imported by ImportDOMCapture.
type DOMCapture struct {
	Root   *domElement       `json:"root"`
	Images map[string]string `json:"images"`
	// Trimmed is how many items of long repeated lists the capture left out.
	Trimmed int `json:"trimmed"`
	// imageData is Images decoded, plus what the app fetched itself.
	imageData map[string][]byte
	// htmlImages, placeholders and label are set for pasted HTML: images to
	// size once loaded, those replaced by a placeholder, and the undo label.
	htmlImages   []htmlImage
	placeholders int
	label        string
}

// domElement is a box of the page, positioned relative to its parent's box,
// or a run of text (Tag "#text").
type domElement struct {
	Tag      string  `json:"tag"`
	Name     string  `json:"name"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	W        float64 `json:"w"`
	H        float64 `json:"h"`
	Opacity  float64 `json:"opacity"` // 0 when not captured
	BG       string  `json:"bg"`
	BGImage  string  `json:"bgImage"`
	BGFit    string  `json:"bgFit"`
	Radius   []float64
	Border   *domBorder `json:"border"`
	Shadow   string     `json:"shadow"`
	Clip     bool       `json:"clip"`
	Absolute bool       `json:"absolute"` // out of the parent's flex flow
	Grow     float64    `json:"grow"`
	Src      string     `json:"src"`
	Fit      string     `json:"fit"`
	Text     string     `json:"text"`
	Lines    int        `json:"lines"`
	Font     *domFont   `json:"font"`
	Flex     *domFlex   `json:"flex"`
	SVG      *domSVG    `json:"svg"`
	Children []*domElement
	// sizing replaces W and H as the layer's size when set.
	sizing *domSizing
}

// domBorder lists top, right, bottom and left.
type domBorder struct {
	Widths [4]float64 `json:"widths"`
	Colors [4]string  `json:"colors"`
	Styles [4]string  `json:"styles"`
}

type domFont struct {
	Family        string  `json:"family"`
	Size          float64 `json:"size"`
	Weight        string  `json:"weight"`
	Style         string  `json:"style"`
	LineHeight    float64 `json:"lineHeight"` // px, 0 for normal
	LetterSpacing float64 `json:"letterSpacing"`
	Color         string  `json:"color"`
	Align         string  `json:"align"`
	Decoration    string  `json:"decoration"`
}

type domFlex struct {
	Dir     string     `json:"dir"` // "row" or "column"
	Reverse bool       `json:"reverse"`
	Gap     float64    `json:"gap"`
	Padding [4]float64 `json:"padding"`
	Justify string     `json:"justify"`
	Align   string     `json:"align"`
}

type domSVG struct {
	ViewBox [4]float64 `json:"viewBox"`
	Shapes  []struct {
		D           string  `json:"d"`
		Fill        string  `json:"fill"`
		Stroke      string  `json:"stroke"`
		StrokeWidth float64 `json:"strokeWidth"`
		Opacity     float64 `json:"opacity"`
		Cap         string  `json:"cap"`
		Join        string  `json:"join"`
	} `json:"shapes"`
}

const (
	maxCaptureImageBytes = 8 << 20
	imageFetchTimeout    = 15 * time.Second
)

type importSummary struct {
	Layers        int
	Bound         int // literals bound to design system tokens
	MissingImages int // images that could not be copied into the project
	Trimmed       int // repeated list items the capture left out
}

func (r importSummary) String() string {
	msg := fmt.Sprintf("Imported %d layers", r.Layers)
	if r.Bound > 0 {
		msg += fmt.Sprintf(", %d values bound to tokens", r.Bound)
	}
	if r.MissingImages > 0 {
		msg += fmt.Sprintf("; %d images could not be copied", r.MissingImages)
	}
	if r.Trimmed > 0 {
		msg += fmt.Sprintf("; left out %d items of long repeated lists", r.Trimmed)
	}
	return msg + "."
}

// PrepareDOMCapture parses a payload and gathers the image bytes it refers
// to, fetching from the network what the page could not hand over. It does
// blocking I/O, so callers keep it off the UI thread.
func PrepareDOMCapture(data []byte) (*DOMCapture, error) {
	var capture DOMCapture
	if err := json.Unmarshal(data, &capture); err != nil { //nolint:musttag // the capture payload's keys match the fields case-insensitively
		return nil, fmt.Errorf("dom capture: %w", err)
	}
	if capture.Root == nil {
		return nil, errors.New("dom capture: no visible elements")
	}
	if capture.Trimmed < 0 {
		return nil, errors.New("dom capture: trimmed must not be negative")
	}
	capture.loadImages()
	return &capture, nil
}

func (c *DOMCapture) imageSources() []string {
	var sources []string
	var visit func(el *domElement)
	visit = func(el *domElement) {
		for _, src := range []string{el.Src, el.BGImage} {
			if src != "" && !slices.Contains(sources, src) {
				sources = append(sources, src)
			}
		}
		for _, child := range el.Children {
			visit(child)
		}
	}
	visit(c.Root)
	return sources
}

func (c *DOMCapture) loadImages() {
	c.imageData = map[string][]byte{}
	ctx, cancel := context.WithTimeout(context.Background(), imageFetchTimeout)
	defer cancel()
	for _, src := range c.imageSources() {
		var data []byte
		var err error
		if dataURL, ok := c.Images[src]; ok {
			data, err = decodeDataURL(dataURL)
		} else {
			data, err = fetchImage(ctx, src)
		}
		if err == nil {
			c.imageData[src] = data
		}
	}
}

func decodeDataURL(raw string) ([]byte, error) {
	meta, payload, ok := strings.Cut(strings.TrimPrefix(raw, "data:"), ",")
	if !ok || !strings.HasPrefix(raw, "data:") {
		return nil, errors.New("not a data URL")
	}
	if strings.HasSuffix(meta, ";base64") {
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, fmt.Errorf("decode data URL: %w", err)
		}
		return decoded, nil
	}
	text, err := url.PathUnescape(payload)
	return []byte(text), err
}

func fetchImage(ctx context.Context, src string) ([]byte, error) {
	u, err := url.Parse(src)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("cannot fetch %q", src)
	}
	resp, err := webfetch.Get(ctx, "dom_import.image", src, maxCaptureImageBytes, map[string]string{"Accept": "image/*"})
	if errors.Is(err, webfetch.ErrTooLarge) {
		return nil, fmt.Errorf("image %s is larger than %d MB", src, maxCaptureImageBytes>>20)
	}
	return resp.Body, err
}

// storeImages stores the captured images the project can decode and returns
// their URLs by source.
func (s *Session) storeImages(c *DOMCapture) (files map[string]string, missing int, err error) {
	files = map[string]string{}
	for _, src := range c.imageSources() {
		data, ok := c.imageData[src]
		if !ok {
			missing++
			continue
		}
		_, format, decodeErr := image.DecodeConfig(bytes.NewReader(data))
		if decodeErr != nil {
			missing++
			continue
		}
		name, err := s.storeImage(data, format)
		if err != nil {
			return nil, 0, err
		}
		files[src] = name
	}
	return files, missing, nil
}

// DOMImport describes the result of importing a DOM capture: the id of the
// new root node, its name, and a summary of what the import did.
type DOMImport struct {
	RootID  string
	Name    string
	Summary importSummary
}

// ImportDOMCapture converts a captured DOM subtree into Blueline layers,
// placed with their top-left corner at (x, y) in document coordinates.
func (s *Session) ImportDOMCapture(capture *DOMCapture, x, y float64) (DOMImport, error) {
	files, missing, err := s.storeImages(capture)
	if err != nil {
		return DOMImport{}, err
	}
	summary := importSummary{MissingImages: missing + capture.placeholders, Trimmed: capture.Trimmed}
	var root *ble.Node
	err = s.WS.Edit(cmp.Or(capture.label, "Import page"), func(d *ble.Document) error {
		b := &domBuilder{newID: d.IDAllocator(), files: files}
		root = b.element(capture.Root, nil)
		root.Set("x", x)
		root.Set("y", y)
		d.AddChild(s.DrawParent(), root)
		added := map[string]bool{}
		root.Each(func(n *ble.Node) bool { added[n.ID] = true; return true })
		summary.Layers = len(added)
		summary.Bound = d.BindLiterals(func(f ble.BindingFinding) bool { return added[f.NodeID] })
		return nil
	})
	if err != nil {
		return DOMImport{}, err
	}
	if e := s.FindPath(root.ID); e != nil {
		s.Sel = []string{e.Path()}
		s.RevealSelection = true
	}
	s.Status = summary.String()
	return DOMImport{RootID: root.ID, Name: root.Str("name"), Summary: summary}, nil
}

// CanvasBounds returns the union of the top-level layers and sections, or
// false when there are none.
func (s *Session) CanvasBounds() (ble.Rect, bool) {
	u, ok := s.Layout().Bounds()
	for _, n := range s.Doc.Sections() {
		if !ok {
			u, ok = n.SectionBox(), true
		} else {
			u = u.Union(n.SectionBox())
		}
	}
	return u, ok
}

// FreeSpot is the top-left for imported content: level with and to the right
// of what is already on the canvas, or the origin on an empty canvas.
func (s *Session) FreeSpot() (x, y float64) {
	if s.DrawParent() != nil {
		return 0, 0
	}
	return s.TopLevelFreeSpot()
}

// TopLevelFreeSpot is a point to the right of the top-level layers and sections,
// level with the highest of them, or the origin in an empty design.
func (s *Session) TopLevelFreeSpot() (x, y float64) {
	box, ok := s.CanvasBounds()
	if !ok {
		return 0, 0
	}
	return box.X + box.W + 80, box.Y
}

type domBuilder struct {
	newID func(prefix string) string
	files map[string]string // image source -> stored image URL
}

func (b *domBuilder) element(el *domElement, flex *domFlex) *ble.Node {
	if el.Tag == "#text" {
		return b.text(el, flex)
	}
	n := ble.NewNode(b.newID(idPrefix(el.Tag)), "rectangle", map[string]any{"name": el.Name, "context": el.Tag})
	b.place(n, el, flex)
	b.paint(n, el)
	switch {
	case el.SVG != nil:
		b.svg(n, el)
	case el.Src != "" || len(el.Children) == 0:
		// An image or an empty box stays a single rectangle.
	default:
		n.Type = "frame"
		n.Set("layout", "none")
		if el.Flex != nil {
			b.flexLayout(n, el)
		}
		children := el.Children
		if el.Flex != nil && el.Flex.Reverse {
			children = slices.Clone(children)
			slices.Reverse(children)
		}
		for _, child := range children {
			layer := b.element(child, el.Flex)
			if child.Tag == "#text" {
				layer.Set("context", el.Tag)
			}
			n.AppendChild(layer)
		}
	}
	return n
}

func idPrefix(tag string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(tag) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			out.WriteRune(r)
		}
	}
	if out.Len() == 0 {
		return "node"
	}
	return out.String()
}

func (b *domBuilder) place(n *ble.Node, el *domElement, flex *domFlex) {
	if el.sizing != nil {
		position(n, el, flex)
		n.Set("width", el.sizing.width)
		n.Set("height", el.sizing.height)
		return
	}
	n.Set("width", ble.RoundTo(el.W, 2))
	n.Set("height", ble.RoundTo(el.H, 2))
	if !position(n, el, flex) {
		return
	}
	switch {
	case el.Grow > 0 && flex.Dir == "column":
		n.Set("height", "fill_container")
	case el.Grow > 0:
		n.Set("width", "fill_container")
	}
}

// position places a node by coordinates and reports false, unless it is a
// child in a flex flow, which the parent's layout positions.
func position(n *ble.Node, el *domElement, flex *domFlex) (inFlow bool) {
	if flex != nil && !el.Absolute {
		return true
	}
	if flex != nil {
		n.Set("layoutPosition", "absolute")
	}
	n.Set("x", ble.RoundTo(el.X, 2))
	n.Set("y", ble.RoundTo(el.Y, 2))
	return false
}

func (b *domBuilder) paint(n *ble.Node, el *domElement) {
	var fills []any
	if color, ok := captureColor(el.BG); ok {
		fills = append(fills, color)
	}
	if file, ok := b.files[el.BGImage]; ok && el.BGImage != "" {
		fills = append(fills, imageFill(file, el.BGFit))
	}
	if file, ok := b.files[el.Src]; ok && el.Src != "" {
		fills = append(fills, imageFill(file, el.Fit))
	}
	switch len(fills) {
	case 0:
	case 1:
		n.Set("fill", fills[0])
	default:
		n.Set("fill", fills)
	}
	if radius := cornerRadius(el.Radius); radius != nil {
		n.Set("cornerRadius", radius)
	}
	b.stroke(n, el.Border)
	if effects := boxShadows(el.Shadow); len(effects) > 0 {
		n.Set("effect", effects)
	}
	if el.Opacity > 0 && el.Opacity < 1 {
		n.Set("opacity", ble.RoundTo(el.Opacity, 2))
	}
	if el.Clip {
		n.Set("clip", true)
	}
}

func imageFill(file, fit string) map[string]any {
	mode := "cover"
	switch fit {
	case "contain", "scale-down":
		mode = "contain"
	case "fill":
		mode = "stretch"
	}
	return map[string]any{"type": "image", "url": file, "mode": mode}
}

func cornerRadius(radii []float64) any {
	if len(radii) != 4 || radii[0] == 0 && radii[1] == 0 && radii[2] == 0 && radii[3] == 0 {
		return nil
	}
	if radii[0] == radii[1] && radii[1] == radii[2] && radii[2] == radii[3] {
		return ble.RoundTo(radii[0], 2)
	}
	return []any{ble.RoundTo(radii[0], 2), ble.RoundTo(radii[1], 2), ble.RoundTo(radii[2], 2), ble.RoundTo(radii[3], 2)}
}

// stroke maps borders onto the node's stroke. The model has one stroke
// colour, so the first visible side's colour wins; widths stay per side.
func (b *domBuilder) stroke(n *ble.Node, border *domBorder) {
	if border == nil {
		return
	}
	var widths [4]float64
	color := ""
	for i, w := range border.Widths {
		if w <= 0 || border.Styles[i] == "none" || border.Styles[i] == "hidden" {
			continue
		}
		c, ok := captureColor(border.Colors[i])
		if !ok {
			continue
		}
		widths[i] = ble.RoundTo(w, 2)
		if color == "" {
			color = c
		}
	}
	if color == "" {
		return
	}
	n.Set("stroke", color)
	n.Set("strokeAlignment", "inner")
	if widths[0] == widths[1] && widths[1] == widths[2] && widths[2] == widths[3] {
		n.Set("strokeWidth", widths[0])
		return
	}
	n.Set("strokeWidth", map[string]any{"top": widths[0], "right": widths[1], "bottom": widths[2], "left": widths[3]})
}

// flexLayout maps a flex container to auto layout. Borders are strokes in
// the model, so they count as padding to keep children where the page has them.
func (b *domBuilder) flexLayout(n *ble.Node, el *domElement) {
	f := el.Flex
	n.Set("layout", map[string]string{"row": "horizontal", "column": "vertical"}[f.Dir])
	if gap := measuredGap(el); gap > 0 {
		n.Set("gap", ble.RoundTo(gap, 2))
	}
	padding := f.Padding
	if el.Border != nil {
		for i, w := range el.Border.Widths {
			padding[i] += w
		}
	}
	if padding != [4]float64{} {
		if padding[0] == padding[1] && padding[1] == padding[2] && padding[2] == padding[3] {
			n.Set("padding", ble.RoundTo(padding[0], 2))
		} else {
			n.Set("padding", []any{ble.RoundTo(padding[0], 2), ble.RoundTo(padding[1], 2), ble.RoundTo(padding[2], 2), ble.RoundTo(padding[3], 2)})
		}
	}
	if justify := flexJustify(f.Justify, f.Reverse); justify != "" {
		n.Set("justifyContent", justify)
	}
	if align := flexAlign(f.Align); align != "" {
		n.Set("alignItems", align)
	}
}

// measuredGap is the space between a flex container's children. The page's
// own spacing is not the gap property alone: margins, which the model has no
// equivalent of, add to or cancel it. When the children sit evenly apart that
// distance is used, otherwise the gap property is.
func measuredGap(el *domElement) float64 {
	f := el.Flex
	if strings.HasPrefix(f.Justify, "space-") {
		return f.Gap
	}
	var items []*domElement
	for _, child := range el.Children {
		if child.Tag == "#text" || child.sizing != nil {
			return f.Gap // text boxes are not the line boxes, and pasted HTML has no measurements
		}
		if !child.Absolute {
			items = append(items, child)
		}
	}
	if len(items) < 2 {
		return f.Gap
	}
	start := func(c *domElement) float64 { return c.Y }
	size := func(c *domElement) float64 { return c.H }
	if f.Dir == "row" {
		start, size = func(c *domElement) float64 { return c.X }, func(c *domElement) float64 { return c.W }
	}
	slices.SortStableFunc(items, func(a, b *domElement) int { return cmp.Compare(start(a), start(b)) })
	first := start(items[1]) - start(items[0]) - size(items[0])
	for i := 2; i < len(items); i++ {
		if math.Abs(start(items[i])-start(items[i-1])-size(items[i-1])-first) > 0.5 {
			return f.Gap
		}
	}
	if first < 0 {
		return f.Gap
	}
	return first
}

func flexJustify(value string, reversed bool) string {
	switch value {
	case "center":
		return "center"
	case "flex-end", "end", "right":
		if reversed {
			return ""
		}
		return "end"
	case "space-between":
		return "space_between"
	case "space-around", "space-evenly":
		return "space_around"
	case "flex-start", "start", "left", "normal", "":
		if reversed {
			return "end"
		}
	}
	return ""
}

func flexAlign(value string) string {
	switch value {
	case "center":
		return "center"
	case "flex-end", "end", "self-end":
		return "end"
	}
	return "" // start, stretch and baseline keep the default
}

func (b *domBuilder) text(el *domElement, flex *domFlex) *ble.Node {
	n := ble.NewNode(b.newID("text"), "text", map[string]any{
		"name": Truncate(el.Text, 32), "content": el.Text,
	})
	position(n, el, flex)
	n.Set("height", "fit_content")
	if el.Lines > 1 {
		n.Set("textGrowth", "fixed-width")
		n.Set("width", ble.RoundTo(el.W, 2))
	} else {
		n.Set("width", "fit_content")
	}
	if f := el.Font; f != nil {
		b.font(n, f)
	}
	return n
}

func (b *domBuilder) font(n *ble.Node, f *domFont) {
	if color, ok := captureColor(f.Color); ok {
		n.Set("fill", color)
	}
	if family := importedFontFamily(f.Family, fonts.Available); family != "" {
		n.Set("fontFamily", family)
	}
	if f.Size > 0 {
		n.Set("fontSize", ble.RoundTo(f.Size, 2))
		if f.LineHeight > 0 {
			n.Set("lineHeight", math.Round(f.LineHeight/f.Size*1000)/1000)
		}
	}
	if weight, _ := ble.ParseFontWeight(f.Weight); weight > 0 {
		n.Set("fontWeight", weight)
	}
	if f.Style == "italic" || f.Style == "oblique" {
		n.Set("fontStyle", "italic")
	}
	if f.LetterSpacing != 0 {
		n.Set("letterSpacing", ble.RoundTo(f.LetterSpacing, 2))
	}
	switch f.Align {
	case "center", "right", "justify":
		n.Set("textAlign", f.Align)
	case "end":
		n.Set("textAlign", "right")
	}
	if strings.Contains(f.Decoration, "underline") {
		n.Set("underline", true)
	}
	if strings.Contains(f.Decoration, "line-through") {
		n.Set("strikethrough", true)
	}
}

// pageFontSubstitutes lists installed fonts that stand in for the names pages
// give to common system fonts (fontconfig makes the same substitutions).
var pageFontSubstitutes = map[string][]string{
	"arial":           {"Liberation Sans", "Arimo", "Nimbus Sans"},
	"helvetica":       {"Liberation Sans", "Arimo", "Nimbus Sans"},
	"helvetica neue":  {"Liberation Sans", "Arimo", "Nimbus Sans"},
	"courier new":     {"Liberation Mono", "Cousine", "Nimbus Mono PS"},
	"times new roman": {"Liberation Serif", "Tinos", "Nimbus Roman"},
}

// importedFontFamily picks the family for a page's font stack. A stack
// that starts with a system font keyword (system-ui, -apple-system,
// ui-monospace) names no face, and the renderer shows its own default for
// it, whose metrics differ from the page's: text laid out beside inline
// markup then overlaps. For those stacks the first installed family of the
// stack is used instead. A stack that starts with a named family keeps it,
// so a missing web font still shows up as missing.
func importedFontFamily(css string, installed func(string) bool) string {
	stack := fonts.Families(css)
	if len(stack) == 0 {
		return ""
	}
	if !fonts.NamesNoFace(stack[0]) {
		return stack[0]
	}
	for _, family := range stack[1:] {
		if fonts.NamesNoFace(family) {
			continue
		}
		if installed(family) {
			return family
		}
		for _, substitute := range pageFontSubstitutes[strings.ToLower(family)] {
			if installed(substitute) {
				return substitute
			}
		}
	}
	return stack[0]
}

// svg turns inline SVG into one path layer per shape, each mapped from the
// SVG's view box onto the element's box.
func (b *domBuilder) svg(n *ble.Node, el *domElement) {
	n.Type = "frame"
	n.Set("layout", "none")
	vb := el.SVG.ViewBox
	scale := 1.0
	if vb[2] > 0 {
		scale = el.W / vb[2]
	}
	for _, shape := range el.SVG.Shapes {
		p := ble.NewNode(b.newID("path"), "path", map[string]any{
			"name": "path", "x": 0.0, "y": 0.0, "width": ble.RoundTo(el.W, 2), "height": ble.RoundTo(el.H, 2),
			"geometry": shape.D, "viewBox": []any{vb[0], vb[1], vb[2], vb[3]},
		})
		if color, ok := captureColor(shape.Fill); ok {
			p.Set("fill", color)
		}
		if color, ok := captureColor(shape.Stroke); ok && shape.StrokeWidth > 0 {
			p.Set("stroke", color)
			p.Set("strokeWidth", ble.RoundTo(shape.StrokeWidth*scale, 2))
			if shape.Cap == "round" || shape.Cap == "square" {
				p.Set("strokeLinecap", shape.Cap)
			}
			if shape.Join == "round" || shape.Join == "bevel" {
				p.Set("strokeLinejoin", shape.Join)
			}
		}
		if shape.Opacity > 0 && shape.Opacity < 1 {
			p.Set("opacity", ble.RoundTo(shape.Opacity, 2))
		}
		n.AppendChild(p)
	}
}

// captureColor converts a CSS colour to the document's #RRGGBB[AA] form,
// reporting false for anything invisible or not a colour.
func captureColor(css string) (string, bool) {
	c, ok := rgba.ParseCSS(css)
	if !ok || c.A == 0 {
		return "", false
	}
	return c.Hex(), true
}

// Truncate shortens s to at most limit runes, adding an ellipsis when it had
// to cut something.
func Truncate(s string, limit int) string {
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	return string(runes[:limit]) + "…"
}

func boxShadows(css string) []any {
	var effects []any
	for _, part := range splitTopLevel(css, ',') {
		var lengths []float64
		var color string
		inner := false
		for _, token := range splitTopLevel(part, ' ') {
			if token == "inset" {
				inner = true
			} else if v, err := strconv.ParseFloat(strings.TrimSuffix(token, "px"), 64); err == nil {
				lengths = append(lengths, v)
			} else if c, ok := captureColor(token); ok {
				color = c
			}
		}
		if len(lengths) < 2 || color == "" {
			continue
		}
		for len(lengths) < 4 {
			lengths = append(lengths, 0)
		}
		shadowType := "outer"
		if inner {
			shadowType = "inner"
		}
		effects = append(effects, map[string]any{
			"type": "shadow", "shadowType": shadowType,
			"offset": map[string]any{"x": ble.RoundTo(lengths[0], 2), "y": ble.RoundTo(lengths[1], 2)},
			"blur":   ble.RoundTo(lengths[2], 2), "spread": ble.RoundTo(lengths[3], 2), "color": color,
		})
	}
	return effects
}

func splitTopLevel(s string, sep rune) []string {
	var parts []string
	depth, start := 0, 0
	flush := func(end int) {
		if part := strings.TrimSpace(s[start:end]); part != "" {
			parts = append(parts, part)
		}
	}
	for i, r := range s {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case r == sep && depth == 0:
			flush(i)
			start = i + len(string(r))
		}
	}
	flush(len(s))
	return parts
}

// AddScreenshot places a captured PNG of the given size in the design at (x, y) as an image
// layer, as one undoable edit, and selects it. A pageURL, the address the
// screenshot was taken at, is recorded as the design's "url" metadata.
func (s *Session) AddScreenshot(png []byte, width, height, x, y float64, pageURL string) (*ble.Node, error) {
	file, err := s.storeImage(png, "png")
	if err != nil {
		return nil, err
	}
	var node *ble.Node
	err = s.WS.Edit("Add screenshot", func(d *ble.Document) error {
		node = ble.NewNode(d.NewID("screenshot"), "rectangle", map[string]any{
			"name": "Screenshot", "x": x, "y": y,
			"width": ble.RoundTo(width, 2), "height": ble.RoundTo(height, 2),
			"fill": []any{imageFill(file, "cover")},
		})
		d.AddChild(s.DrawParent(), node)
		if pageURL != "" && pageURL != "about:blank" {
			d.SetMetadata("url", pageURL)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if e := s.FindPath(node.ID); e != nil {
		s.Sel = []string{e.Path()}
	}
	return node, nil
}
