package ble

// check_taste.go reports the patterns that make a design look generated: the
// reflex fonts and colours, decoration habits, flat or scattered type, and
// placeholder or stock copy. Most are advisory: wrong unless the request or
// the system asked for them.

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Taste finding kinds. FindingFontFallback is reported by the session, which
// knows the installed fonts.
const (
	FindingFontFallback    = "font-fallback"
	FindingDefaultFont     = "default-font"
	FindingStockAccent     = "stock-accent"
	FindingWarmDefault     = "warm-default"
	FindingBorderAndShadow = "border-and-shadow"
	FindingNestedCards     = "nested-cards"
	FindingHeavyShadow     = "heavy-shadow"
	FindingSideStripe      = "side-stripe"
	FindingGradientText    = "gradient-text"
	FindingEmojiIcon       = "emoji-icon"
	FindingTrackedCaps     = "tracked-caps"
	FindingTypeSizes       = "type-sizes"
	FindingFlatType        = "flat-type"
	FindingTextAtEdge      = "text-at-edge"
	FindingPlaceholderCopy = "placeholder-copy"
	FindingCopyTell        = "copy-tell"
	FindingEmptyPicture    = "empty-picture"
)

// Thresholds. Colours are judged in OKLCH: lightness 0 to 1, chroma, hue in
// degrees.
const (
	saturatedChroma     = 0.1
	stockHueMin         = 270.0 // indigo, violet and purple, the component-kit accents; saturated blues sit at 260 to 266
	stockHueMax         = 305.0
	warmPageLightness   = 0.9
	warmPageMinChroma   = 0.004 // below this a page has no hue to be warm
	warmPageHueMin      = 50.0
	warmPageHueMax      = 105.0
	warmAccentHueMin    = 10.0
	warmAccentHueMax    = 60.0
	heavyShadowBlur     = 40.0
	sideStripeWidth     = 3.0
	trackedCapsMaxSize  = 15.0
	trackedCapsSpacing  = 0.03 // of the font size
	maxTypeSizes        = 6
	typeStepRatio       = 1.25
	textEdgeMinDistance = 8.0
	nestedCardMinHeight = 48.0 // taller than a control
	nestedCardMinWidth  = 0.5  // of its parent's width
)

// reflexFonts mirrors the "These mean you stopped looking" list in
// skills/direction.md; a test keeps the two the same.
var reflexFonts = []string{
	"Inter", "Roboto", "Open Sans", "Lato", "Poppins", "Montserrat", "Nunito", "Raleway", "Work Sans", "DM Sans",
	"Plus Jakarta Sans", "Outfit", "Space Grotesk", "Geist", "Manrope",
	"Playfair Display", "Fraunces", "Cormorant", "Lora", "DM Serif Display", "Instrument Serif", "Newsreader",
	"Bebas Neue", "Syne", "Space Mono",
}

// IsReflexFont reports whether family is one of the faces an agent reaches
// for by default.
func IsReflexFont(family string) bool {
	return slices.ContainsFunc(reflexFonts, func(f string) bool { return strings.EqualFold(f, family) })
}

// copyTells mirrors the first two lists under "Words that give it away" in
// skills/copy.md; a test keeps them the same.
var copyTells = []string{
	"seamless", "effortless", "powerful", "robust", "cutting-edge", "next-generation", "all-in-one", "supercharge",
	"unlock", "unleash", "empower", "elevate", "streamline", "reimagine", "revolutionise", "harness", "delve",
	"leverage", "holistic", "bespoke", "journey", "game-changer",
	"world-class", "best-in-class", "industry-leading", "enterprise-grade", "mission-critical", "future-proof",
	"trusted by leading", "built for the modern",
}

var (
	copyTellPattern    = wordPattern(copyTells)
	placeholderPattern = regexp.MustCompile(`(?i)\b(lorem ipsum|dolor sit amet|john doe|jane doe|john smith|jane smith|acme|item \d+|(title|text|heading) (goes )?here)\b`)
	// emojiIconSets are the Iconify sets that draw emoji rather than icons.
	emojiIconSets = []string{"twemoji", "noto", "noto-v1", "fluent-emoji", "fluent-emoji-flat", "fluent-emoji-high-contrast", "openmoji", "emojione", "emojione-v1", "emojione-monotone", "fxemoji", "streamline-emojis"}
)

func wordPattern(words []string) *regexp.Regexp {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = regexp.QuoteMeta(w)
	}
	return regexp.MustCompile(`(?i)\b(` + strings.Join(quoted, "|") + `)\b`)
}

// LayerTaste reports the taste findings inside the laid-out top-level layer
// root. Layers inside component instances are reported at the component, not
// at each instance, but count towards their screen's colour and type.
func (l *LaidOut) LayerTaste(root *Expanded) []BindingFinding {
	d := l.doc
	t := tasteWalk{l: l, d: d, sizes: map[float64]bool{}, colours: map[rgb]int{}}
	// A design with a system attached takes its fonts from the system; the
	// system itself, or a design without one, chose them here.
	t.fontsChosenHere = d.DesignSystem() != nil || d.Blueline == nil || d.Blueline.DesignSystemAlias == ""
	t.walk(root, nil, false)
	if root.Node.Type != "frame" || root.Node.Reusable() {
		return t.findings
	}
	id := address(root)
	if len(t.sizes) > maxTypeSizes {
		t.add(BindingFinding{NodeID: id, Kind: FindingTypeSizes, Value: len(t.sizes), Problem: fmt.Sprintf("%d font sizes (%s); keep to %d or fewer", len(t.sizes), sizeList(t.sizes), maxTypeSizes)})
	}
	if sizes := slices.Sorted(maps.Keys(t.sizes)); len(sizes) > 1 && !hasTypeStep(sizes) {
		t.add(BindingFinding{NodeID: id, Kind: FindingFlatType, Value: sizeList(t.sizes), Problem: fmt.Sprintf("Font sizes %s never step by %g times, so nothing leads", sizeList(t.sizes), typeStepRatio)})
	}
	if page, _, ok := d.solidFill(root.Node, d.ThemeAt(root)); ok {
		pl, pc, ph := oklchOf(page)
		accent, uses := rgb{}, 0
		for c, n := range t.colours {
			if n > uses || n == uses && hexOf(c) < hexOf(accent) {
				accent, uses = c, n
			}
		}
		_, _, ah := oklchOf(accent)
		if pl > warmPageLightness && pc >= warmPageMinChroma && ph >= warmPageHueMin && ph <= warmPageHueMax && uses > 0 && ah >= warmAccentHueMin && ah <= warmAccentHueMax {
			t.add(BindingFinding{NodeID: id, Property: "fill", Kind: FindingWarmDefault, Value: hexOf(page), Problem: fmt.Sprintf("Warm near-white page (%s) with a warm accent (%s)", hexOf(page), hexOf(accent))})
		}
	}
	return t.findings
}

type tasteWalk struct {
	l               *LaidOut
	d               *Document
	fontsChosenHere bool
	findings        []BindingFinding
	sizes           map[float64]bool // font sizes in the layer
	colours         map[rgb]int      // saturated solid colours in the layer, by use
}

func (t *tasteWalk) add(f BindingFinding) {
	if f.Kind != FindingPlaceholderCopy {
		f.Advisory = true
	}
	t.findings = append(t.findings, f)
}

// walk visits e; surface is the nearest filled or stroked ancestor, nil when
// there is none, and internal says e is inside a component instance.
func (t *tasteWalk) walk(e *Expanded, surface *Expanded, internal bool) {
	d, n, theme := t.d, e.Node, t.d.ThemeAt(e)
	id := address(e)
	fills := ResolvePaints(nil, d, n.Value("fill"), theme)
	strokes := ResolvePaints(nil, d, n.Value("stroke"), theme)
	for _, p := range append(slices.Clone(fills), strokes...) {
		if p.Kind == SolidPaint && p.HasColor {
			if c := (rgb{float64(p.Color.R), float64(p.Color.G), float64(p.Color.B)}); saturated(c) {
				t.colours[c]++
			}
		}
	}
	if n.Type == "text" {
		size, ok := d.EvalNum(n, "fontSize", theme)
		if !ok || size == 0 {
			size = defaultFontSize
		}
		t.sizes[math.Round(size*100)/100] = true
	}
	if !internal {
		t.node(e, id, theme, fills, strokes, surface)
	}
	// Each instance's slot is its own content to fill, so slots inside
	// instances are reported too.
	if direction, ok := d.EmptyPictureSlot(n, theme); ok {
		t.add(BindingFinding{NodeID: id, Property: "fill", Kind: FindingEmptyPicture, Value: direction, Problem: "Picture slot to fill: " + direction})
	}
	next := surface
	if (len(fills) > 0 || len(strokes) > 0) && n.Type != "text" && n.Type != "icon" {
		next = e
	}
	for _, child := range e.Children {
		t.walk(child, next, internal || e.Ref != nil)
	}
}

// node reports the findings about e itself.
func (t *tasteWalk) node(e *Expanded, id string, theme Theme, fills, strokes []Paint, surface *Expanded) {
	d, n := t.d, e.Node
	for _, use := range []struct {
		prop   string
		paints []Paint
	}{{"fill", fills}, {"stroke", strokes}} {
		prop := use.prop
		for _, p := range use.paints {
			if p.Kind != SolidPaint || !p.HasColor {
				continue
			}
			c := rgb{float64(p.Color.R), float64(p.Color.G), float64(p.Color.B)}
			if _, _, h := oklchOf(c); saturated(c) && h >= stockHueMin && h <= stockHueMax {
				t.add(BindingFinding{NodeID: id, Property: prop, Kind: FindingStockAccent, Value: hexOf(c), Problem: hexOf(c) + " is the indigo or violet every component kit ships"})
				break
			}
		}
	}
	stroked := len(strokes) > 0 && d.StrokeWidth(n, theme) > 0
	rounded := false
	if r, _, ok := d.CornerRadii(n, theme); ok && r > 0 {
		rounded = true
	}
	if n.Type == "frame" || n.Type == "rectangle" {
		t.decoration(e, id, theme, stroked, rounded)
	}
	if n.Type == "frame" && e.Parent != nil && e.Parent.Parent != nil && rounded && (len(fills) > 0 || stroked) && isCard(d, e.Parent) && t.cardSized(e) {
		t.add(BindingFinding{NodeID: id, Kind: FindingNestedCards, Problem: "Card inside a card; drop one of the two surfaces"})
	}
	switch n.Type {
	case "text":
		t.text(e, id, theme, fills, surface)
	case "icon":
		if library, _ := d.EvalStr(n, "library", theme); slices.Contains(emojiIconSets, strings.ToLower(library)) {
			t.add(BindingFinding{NodeID: id, Property: "library", Kind: FindingEmojiIcon, Value: library, Problem: "Emoji used as an icon"})
		}
	}
}

// cardSized reports whether e is big enough in its parent to be a card
// rather than a control such as a button, chip or input.
func (t *tasteWalk) cardSized(e *Expanded) bool {
	box, parent := t.l.Boxes[e], t.l.Boxes[e.Parent]
	return box.H > nestedCardMinHeight && box.W >= parent.W*nestedCardMinWidth
}

// isCard reports whether e is a filled or stroked rounded frame.
func isCard(d *Document, e *Expanded) bool {
	n, theme := e.Node, d.ThemeAt(e)
	if n.Type != "frame" {
		return false
	}
	r, _, ok := d.CornerRadii(n, theme)
	if !ok || r <= 0 {
		return false
	}
	return len(ResolvePaints(nil, d, n.Value("fill"), theme)) > 0 ||
		len(ResolvePaints(nil, d, n.Value("stroke"), theme)) > 0 && d.StrokeWidth(n, theme) > 0
}

func (t *tasteWalk) decoration(e *Expanded, id string, theme Theme, stroked, rounded bool) {
	d, n := t.d, e.Node
	shadow, heavy := false, 0.0
	for _, effect := range EffectList(n.Value("effect")) {
		if !EffectEnabled(effect) || EffectKind(effect) != EffectDropShadow {
			continue
		}
		shadow = true
		m, _ := effect.(map[string]any)
		if v, err := d.Eval(m["blur"], theme); err == nil {
			if blur, ok := Number(v); ok {
				heavy = math.Max(heavy, blur)
			}
		}
	}
	if stroked && shadow && n.Type == "frame" {
		t.add(BindingFinding{NodeID: id, Property: "effect", Kind: FindingBorderAndShadow, Problem: "Border and drop shadow on one frame; use one"})
	}
	if heavy >= heavyShadowBlur {
		t.add(BindingFinding{NodeID: id, Property: "effect", Kind: FindingHeavyShadow, Value: heavy, Problem: fmt.Sprintf("Drop shadow blur %g; keep it under %g", heavy, heavyShadowBlur)})
	}
	if sides, ok := n.Value("strokeWidth").(map[string]any); ok && stroked && rounded {
		var drawn []string
		width := 0.0
		for _, side := range []string{"top", "right", "bottom", "left"} {
			if w, _ := Number(sides[side]); w > 0 {
				drawn, width = append(drawn, side), w
			}
		}
		if len(drawn) == 1 && width >= sideStripeWidth {
			t.add(BindingFinding{NodeID: id, Property: "strokeWidth", Kind: FindingSideStripe, Value: drawn[0], Problem: "Thick stroke on one side of a rounded frame"})
		}
	}
}

func (t *tasteWalk) text(e *Expanded, id string, theme Theme, fills []Paint, surface *Expanded) {
	d, n := t.d, e.Node
	content, _ := d.EvalStr(n, "content", theme)
	if t.fontsChosenHere {
		family, _ := d.EvalStr(n, "fontFamily", theme)
		family = strings.Trim(strings.TrimSpace(strings.Split(family, ",")[0]), `"'`)
		if IsReflexFont(family) {
			t.add(BindingFinding{NodeID: id, Property: "fontFamily", Kind: FindingDefaultFont, Value: family, Problem: family + " is a default face; choose one for this product"})
		}
	}
	if slices.ContainsFunc(fills, func(p Paint) bool { return p.Kind == GradientPaint }) {
		t.add(BindingFinding{NodeID: id, Property: "fill", Kind: FindingGradientText, Problem: "Gradient-filled text"})
	}
	if onlyEmoji(content) {
		t.add(BindingFinding{NodeID: id, Property: "content", Kind: FindingEmojiIcon, Value: content, Problem: "Emoji used as an icon"})
	}
	size, ok := d.EvalNum(n, "fontSize", theme)
	if !ok || size == 0 {
		size = defaultFontSize
	}
	spacing, _ := d.EvalNum(n, "letterSpacing", theme)
	if size <= trackedCapsMaxSize && spacing > trackedCapsSpacing*size && strings.ToUpper(content) == content && strings.ToLower(content) != content {
		t.add(BindingFinding{NodeID: id, Property: "letterSpacing", Kind: FindingTrackedCaps, Value: spacing, Problem: "Small tracked capitals"})
	}
	if m := placeholderPattern.FindString(content); m != "" {
		t.add(BindingFinding{NodeID: id, Property: "content", Kind: FindingPlaceholderCopy, Value: m, Problem: fmt.Sprintf("Placeholder copy %q", m)})
	}
	if m := copyTellPattern.FindString(content); m != "" {
		t.add(BindingFinding{NodeID: id, Property: "content", Kind: FindingCopyTell, Value: m, Problem: fmt.Sprintf("%q reads as generated copy", m)})
	}
	// Only the sides: controls routinely have less than this above and below
	// their label, and the line box adds space there. Centred text fills its
	// box, so its box edge says nothing about where the words are.
	if align, _ := d.EvalStr(n, "textAlign", theme); surface != nil && align != "center" {
		box, around := t.l.Boxes[e], t.l.Boxes[surface]
		for _, gap := range []float64{box.X - around.X, around.X + around.W - (box.X + box.W)} {
			if gap >= 0 && gap < textEdgeMinDistance {
				t.add(BindingFinding{NodeID: id, Kind: FindingTextAtEdge, Value: math.Round(gap), Problem: fmt.Sprintf("Text %g from the edge of its surface; give it at least %g", math.Round(gap), textEdgeMinDistance)})
				break
			}
		}
	}
}

func hasTypeStep(sorted []float64) bool {
	for i := 1; i < len(sorted); i++ {
		if sorted[i]/sorted[i-1] >= typeStepRatio {
			return true
		}
	}
	return false
}

func saturated(c rgb) bool {
	_, chroma, _ := oklchOf(c)
	return chroma >= saturatedChroma
}

func oklchOf(c rgb) (l, chroma, h float64) {
	return OKLCH(uint8(math.Round(c.r)), uint8(math.Round(c.g)), uint8(math.Round(c.b)))
}

// onlyEmoji reports whether s holds an emoji and nothing but emoji and the
// characters that join or modify them.
func onlyEmoji(s string) bool {
	found := false
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= 0x1F000 && r <= 0x1FAFF, r >= 0x2600 && r <= 0x27BF:
			found = true
		case r == 0x200D, r == 0xFE0F, unicode.IsSpace(r):
		default:
			return false
		}
	}
	return found
}

func sizeList(sizes map[float64]bool) string {
	sorted := slices.Sorted(maps.Keys(sizes))
	parts := make([]string, len(sorted))
	for i, s := range sorted {
		parts[i] = strconv.FormatFloat(s, 'f', -1, 64)
	}
	return strings.Join(parts, ", ")
}
