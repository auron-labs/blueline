package icons

// iconify.go holds the Iconify artwork the session has loaded. Parsing and
// lookup here are synchronous and network-free; fetching lives in internal/session.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// IconifyLibrary is the `library` value for artwork from iconify.design.
const IconifyLibrary = "iconify"

// IconifyState is where one icon is in the load lifecycle.
type IconifyState int

const (
	// IconifyUnloaded means nothing has tried to load the icon yet.
	IconifyUnloaded IconifyState = iota
	// IconifyLoading means a fetch is in flight.
	IconifyLoading
	// IconifyReady means artwork is in memory.
	IconifyReady
	// IconifyMissing means the API answered that it has no such icon.
	IconifyMissing
	// IconifyFailed means loading or parsing failed; it may be retried after a delay.
	IconifyFailed
)

// IconifyStatus is the in-memory state of one Iconify icon.
type IconifyStatus struct {
	State   IconifyState
	Problem string
}

type iconifyArtwork struct {
	svg            *ui.SVG
	drawing        Drawing
	preserveColors bool
	variantSVGs    sync.Map // iconifyVariantKey to SVG, for palette rendering
}

type iconifyVariantKey struct {
	r, g, b, a uint8
	opacity    uint32
}

type iconifyEntry struct {
	state   IconifyState
	problem string
	artwork *iconifyArtwork
}

var iconifyCache = struct {
	sync.RWMutex
	entries map[string]iconifyEntry
}{entries: map[string]iconifyEntry{}}

// validIconifyPart applies Iconify's naming rule: lowercase letters and
// digits, with single hyphens between them.
func validIconifyPart(s string) bool {
	if s == "" || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	lastHyphen := false
	for i := range len(s) {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z' || c >= '0' && c <= '9':
			lastHyphen = false
		case c == '-' && !lastHyphen:
			lastHyphen = true
		default:
			return false
		}
	}
	return !lastHyphen
}

// ParseIconifyName validates the public API form "prefix:name" and returns it
// in its canonical form. Iconify names are case-sensitive and lowercase, so
// unlike the bundled sets this is not forgiving about spelling or separators.
func ParseIconifyName(name string) (string, bool) {
	prefix, icon, found := strings.Cut(name, ":")
	if !found || strings.Contains(icon, ":") || !validIconifyPart(prefix) || !validIconifyPart(icon) {
		return "", false
	}
	return prefix + ":" + icon, true
}

// IsIconifyLibrary reports whether library names the Iconify library.
func IsIconifyLibrary(library string) bool {
	lib, ok := FindLibrary(library)
	return ok && lib.iconify
}

// IsIconify reports whether the reference is an Iconify icon.
func (r Ref) IsIconify() bool { return r.lib != nil && r.lib.iconify }

// IconifyStatus returns the state of a resolved Iconify icon.
func (r Ref) IconifyStatus() IconifyStatus { return IconifyStatusOf(r.name) }

// IconifyStatusOf returns the state of an icon name, which must already be valid.
func IconifyStatusOf(name string) IconifyStatus {
	if _, ok := ParseIconifyName(name); !ok {
		return IconifyStatus{State: IconifyFailed, Problem: "invalid Iconify icon name"}
	}
	iconifyCache.RLock()
	defer iconifyCache.RUnlock()
	entry, ok := iconifyCache.entries[name]
	if !ok {
		return IconifyStatus{State: IconifyUnloaded}
	}
	return IconifyStatus{State: entry.state, Problem: entry.problem}
}

// StartIconifyLoad marks a valid icon as loading unless it is already ready.
func StartIconifyLoad(name string) {
	if _, ok := ParseIconifyName(name); !ok {
		return
	}
	iconifyCache.Lock()
	defer iconifyCache.Unlock()
	entry := iconifyCache.entries[name]
	if entry.state == IconifyReady {
		return
	}
	iconifyCache.entries[name] = iconifyEntry{state: IconifyLoading}
}

// FailIconifyLoad records a load failure; missing means the API has no such icon.
func FailIconifyLoad(name, problem string, missing bool) {
	if _, ok := ParseIconifyName(name); !ok {
		return
	}
	state := IconifyFailed
	if missing {
		state = IconifyMissing
	}
	iconifyCache.Lock()
	iconifyCache.entries[name] = iconifyEntry{state: state, problem: problem}
	iconifyCache.Unlock()
}

// StoreIconifySVG parses artwork and puts it in memory. A parse failure is
// recorded as a failed load and returned.
func StoreIconifySVG(name string, data []byte) error {
	canonical, ok := ParseIconifyName(name)
	if !ok {
		return errors.New("invalid Iconify icon name")
	}
	artwork, err := parseIconifyArtwork(data)
	iconifyCache.Lock()
	defer iconifyCache.Unlock()
	if err != nil {
		iconifyCache.entries[canonical] = iconifyEntry{state: IconifyFailed, problem: err.Error()}
		return err
	}
	iconifyCache.entries[canonical] = iconifyEntry{state: IconifyReady, artwork: artwork}
	return nil
}

func (r Ref) iconifyArtwork() *iconifyArtwork {
	if !r.IsIconify() {
		return nil
	}
	iconifyCache.RLock()
	defer iconifyCache.RUnlock()
	entry := iconifyCache.entries[r.name]
	if entry.state != IconifyReady {
		return nil
	}
	return entry.artwork
}

// PaletteSVG returns artwork for a palette icon with currentColor bound to
// current and the node's opacity baked in. Palette icons render through
// Painter.Image, whose own opacity state rendering cannot set, so the alpha is
// part of the vector artwork instead. Monotone icons do not need this:
// Painter.Icon multiplies their tint.
func (r Ref) PaletteSVG(current ui.Color, opacity float64) *ui.SVG {
	artwork := r.iconifyArtwork()
	if artwork == nil {
		return nil
	}
	usesCurrent := artwork.drawing.UsesCurrentColor
	if opacity >= 1 && !usesCurrent {
		return artwork.svg
	}
	if opacity < 0 {
		opacity = 0
	}
	key := iconifyVariantKey{opacity: uint32(math.Round(opacity * 1000))}
	if usesCurrent {
		key.r, key.g, key.b, key.a = current.R, current.G, current.B, current.A
	}
	if cached, ok := artwork.variantSVGs.Load(key); ok {
		return cached.(*ui.SVG)
	}
	inner := artwork.drawing.Inner
	if usesCurrent {
		inner = recolorXMLCurrentColor(inner, iconifySVGColor(current))
	}
	if opacity < 1 {
		inner = fmt.Sprintf(`<g opacity="%g">%s</g>`, float64(key.opacity)/1000, inner)
	}
	data := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="%s">%s</svg>`, artwork.drawing.ViewBox, inner)
	svg, err := ui.ParseSVG([]byte(data))
	if err != nil {
		return artwork.svg
	}
	cached, _ := artwork.variantSVGs.LoadOrStore(key, svg)
	return cached.(*ui.SVG)
}

func iconifySVGColor(c ui.Color) string {
	if c.A == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", c.R, c.G, c.B, float64(c.A)/255)
}

// PreservesColors reports whether the icon's own palette is part of the
// artwork. Such icons do not follow the node's fill.
func (r Ref) PreservesColors() bool {
	artwork := r.iconifyArtwork()
	return artwork != nil && artwork.preserveColors
}

func iconifyProblem(name string, status IconifyStatus) string {
	switch status.State {
	case IconifyLoading:
		return fmt.Sprintf("the Iconify icon %q is still loading", name)
	case IconifyMissing:
		return fmt.Sprintf("there is no Iconify icon named %q", name)
	case IconifyFailed:
		if status.Problem != "" {
			return fmt.Sprintf("the Iconify icon %q could not be loaded: %s", name, status.Problem)
		}
		return fmt.Sprintf("the Iconify icon %q could not be loaded", name)
	case IconifyReady:
		return ""
	case IconifyUnloaded:
		return fmt.Sprintf("the Iconify icon %q has not been loaded yet", name)
	}
	return fmt.Sprintf("the Iconify icon %q is not available", name)
}

func parseIconifyArtwork(data []byte) (*iconifyArtwork, error) {
	viewBox, err := strictSVGViewBox(data)
	if err != nil {
		return nil, err
	}
	inner, err := extractInnerSVG(data)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(inner) == "" {
		return nil, errors.New("the SVG has no artwork")
	}
	svg, err := ui.ParseSVG(data)
	if err != nil {
		return nil, fmt.Errorf("the SVG cannot be drawn: %w", err)
	}
	current, hardcoded := scanIconifyColors(inner)
	preserve := hardcoded || !current
	drawing := Drawing{
		ViewBox: viewBox, Inner: inner, Iconify: true,
		PreserveColors: preserve, UsesCurrentColor: current,
	}
	return &iconifyArtwork{svg: svg, drawing: drawing, preserveColors: preserve}, nil
}

// strictSVGViewBox parses the document with namespace and entity checking and
// returns the root's viewBox, which vector export needs.
func strictSVGViewBox(data []byte) (string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	seenRoot := false
	viewBox := ""
	for {
		tok, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("malformed SVG: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if seenRoot || t.Name.Local != "svg" {
					return "", errors.New("the document's root is not one SVG element")
				}
				seenRoot = true
				for _, attr := range t.Attr {
					if attr.Name.Local == "viewBox" {
						viewBox = attr.Value
					}
				}
			}
		case xml.EndElement:
			depth--
		}
	}
	if !seenRoot {
		return "", errors.New("the document is not an SVG")
	}
	if viewBox == "" {
		return "", errors.New("the SVG has no viewBox")
	}
	if !validViewBox(viewBox) {
		return "", fmt.Errorf("the SVG viewBox %q is unusable", viewBox)
	}
	return viewBox, nil
}

func validViewBox(value string) bool {
	fields := strings.Fields(strings.ReplaceAll(value, ",", " "))
	if len(fields) != 4 {
		return false
	}
	numbers := make([]float64, 4)
	for i, field := range fields {
		n, err := strconv.ParseFloat(field, 64)
		if err != nil {
			return false
		}
		numbers[i] = n
	}
	return numbers[2] > 0 && numbers[3] > 0
}

// extractInnerSVG returns the root element's contents. RawToken keeps namespace
// prefixes; the document has already been validated strictly by strictSVGViewBox.
// Script-like, animated and document-global style content does not belong in
// artwork and is omitted, as are event handlers and links or resources outside
// the artwork itself. Comments, processing instructions and directives are
// dropped: HTML parses them differently from XML, so one can hide live markup.
func extractInnerSVG(data []byte) (string, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	inside := false
	depth := 0
	skip := 0
	var out strings.Builder
	for {
		tok, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("malformed SVG: %w", err)
		}
		if !inside {
			if start, ok := tok.(xml.StartElement); ok && start.Name.Local == "svg" {
				inside, depth = true, 1
			}
			continue
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if skip > 0 {
				skip++
				continue
			}
			if omittedSVGElement(t.Name) {
				skip = 1
				continue
			}
			writeXMLStart(&out, t)
			depth++
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			depth--
			if depth == 0 {
				return out.String(), nil
			}
			writeXMLEnd(&out, t)
		case xml.CharData:
			if skip == 0 {
				out.WriteString(escapeXMLText(string(t)))
			}
		}
	}
	return "", errors.New("the SVG root is not closed")
}

// omittedSVGElement keeps only static SVG artwork elements. Anything else,
// including HTML elements that break out of inline SVG in an HTML export, is
// dropped with its subtree.
func omittedSVGElement(name xml.Name) bool {
	if name.Space != "" {
		return true
	}
	local := strings.ToLower(name.Local)
	if strings.HasPrefix(local, "fe") {
		return false
	}
	switch local {
	case "g", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon",
		"defs", "use", "symbol", "lineargradient", "radialgradient", "stop",
		"clippath", "mask", "pattern", "marker", "filter", "image",
		"text", "tspan", "textpath", "title", "desc":
		return false
	}
	return true
}

func writeXMLName(out *strings.Builder, name xml.Name) {
	if name.Space != "" {
		out.WriteString(name.Space)
		out.WriteByte(':')
	}
	out.WriteString(name.Local)
}

func writeXMLStart(out *strings.Builder, start xml.StartElement) {
	writeXMLStartAttrs(out, start, start.Attr)
}

func writeXMLStartAttrs(out *strings.Builder, start xml.StartElement, attrs []xml.Attr) {
	out.WriteByte('<')
	writeXMLName(out, start.Name)
	hasHref := slices.ContainsFunc(attrs, func(a xml.Attr) bool { return a.Name.Space == "" && a.Name.Local == "href" })
	for _, attr := range attrs {
		if omittedXMLAttribute(attr) {
			continue
		}
		// The root's xmlns:xlink is not carried over, so write SVG 2's plain href.
		if attr.Name.Space == "xlink" && attr.Name.Local == "href" {
			if hasHref {
				continue
			}
			attr.Name.Space = ""
		}
		out.WriteByte(' ')
		writeXMLName(out, attr.Name)
		out.WriteString(`="`)
		out.WriteString(escapeXMLAttr(attr.Value))
		out.WriteByte('"')
	}
	out.WriteByte('>')
}

func omittedXMLAttribute(attr xml.Attr) bool {
	local := strings.ToLower(attr.Name.Local)
	if strings.HasPrefix(local, "on") {
		return true
	}
	if local == "href" {
		value := strings.ToLower(strings.TrimSpace(attr.Value))
		return !strings.HasPrefix(value, "#") && !strings.HasPrefix(value, "data:image/")
	}
	// A CSS escape can spell url( without matching it; artwork never needs one.
	return strings.Contains(attr.Value, `\`) || externalXMLURL(attr.Value)
}

// externalXMLURL reports whether a CSS value takes a resource outside the
// artwork. Fragment URLs name gradients, clips and reusable shapes inside the
// SVG; other URLs are links or external resources, not icon artwork.
func externalXMLURL(value string) bool {
	lower := strings.ToLower(value)
	for pos := 0; ; {
		i := strings.Index(lower[pos:], "url(")
		if i < 0 {
			return false
		}
		i += pos + len("url(")
		for i < len(value) && (value[i] == ' ' || value[i] == '\t' || value[i] == '\n' || value[i] == '\r') {
			i++
		}
		if i < len(value) && (value[i] == '\'' || value[i] == '"') {
			i++
		}
		for i < len(value) && (value[i] == ' ' || value[i] == '\t' || value[i] == '\n' || value[i] == '\r') {
			i++
		}
		if i >= len(value) || value[i] != '#' {
			return true
		}
		pos = i
	}
}

func writeXMLEnd(out *strings.Builder, end xml.EndElement) {
	out.WriteString("</")
	writeXMLName(out, end.Name)
	out.WriteByte('>')
}

var currentColorPattern = regexp.MustCompile(`(?i)currentcolor`)

// recolorXMLCurrentColor returns inner with currentColor paint replaced by
// replacement. The fragment comes from extractInnerSVG, so re-encoding it with
// the same writer preserves its namespaces and sanitisation.
func recolorXMLCurrentColor(inner, replacement string) string {
	decoder := xml.NewDecoder(strings.NewReader(inner))
	var out strings.Builder
	for {
		tok, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			return out.String()
		}
		if err != nil {
			return inner
		}
		switch t := tok.(type) {
		case xml.StartElement:
			writeXMLStartAttrs(&out, t, recoloredXMLAttributes(t.Attr, replacement))
		case xml.EndElement:
			writeXMLEnd(&out, t)
		case xml.CharData:
			out.WriteString(escapeXMLText(string(t)))
		}
	}
}

func recoloredXMLAttributes(attrs []xml.Attr, replacement string) []xml.Attr {
	var out []xml.Attr
	for i, attr := range attrs {
		local := strings.ToLower(attr.Name.Local)
		value := attr.Value
		if paintAttribute(local) && strings.EqualFold(strings.TrimSpace(value), "currentcolor") {
			value = replacement
		} else if local == "style" {
			value = currentColorPattern.ReplaceAllString(value, replacement)
		}
		if value == attr.Value {
			continue
		}
		if out == nil {
			out = append([]xml.Attr{}, attrs...)
		}
		out[i].Value = value
	}
	if out != nil {
		return out
	}
	return attrs
}

var (
	xmlTextEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	xmlAttrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
)

func escapeXMLText(s string) string { return xmlTextEscaper.Replace(s) }
func escapeXMLAttr(s string) string { return xmlAttrEscaper.Replace(s) }

// scanIconifyColors reports whether the artwork uses currentColor and whether
// it carries hardcoded paint. Artwork with neither is treated as hardcoded by
// the caller because SVG's implicit black would not follow the node's fill.
func scanIconifyColors(inner string) (current, hardcoded bool) {
	decoder := xml.NewDecoder(strings.NewReader(inner))
	for {
		tok, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			return current, hardcoded
		}
		if err != nil {
			return current, true
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		for _, attr := range start.Attr {
			name := strings.ToLower(attr.Name.Local)
			if paintAttribute(name) {
				c, h := scanPaintValue(attr.Value)
				current, hardcoded = current || c, hardcoded || h
			}
			if name == "style" {
				for _, declaration := range strings.Split(attr.Value, ";") {
					key, value, found := strings.Cut(declaration, ":")
					if !found || !paintAttribute(strings.ToLower(strings.TrimSpace(key))) {
						continue
					}
					c, h := scanPaintValue(value)
					current, hardcoded = current || c, hardcoded || h
				}
			}
		}
	}
}

func paintAttribute(name string) bool {
	switch name {
	case "fill", "stroke", "stop-color", "color", "flood-color", "lighting-color":
		return true
	}
	return false
}

func scanPaintValue(value string) (current, hardcoded bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	switch {
	case v == "currentcolor":
		return true, false
	case v == "" || v == "none" || v == "inherit" || v == "initial" || v == "unset" || strings.HasPrefix(v, "url("):
		return false, false
	}
	return false, true
}
