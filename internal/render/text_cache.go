package render

// text_cache.go: wrapped lines and sizes of text, shaped once. A zoomed paint
// (every canvas frame, and every export) lays wrapped text out line by line at
// document size, and laying a design out again after an edit measures every
// text of the edited layer; shaping a paragraph costs far more than either.

import (
	"blueline/internal/fonts"
	"sync/atomic"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
	"github.com/jellydator/ttlcache/v3"
)

// maxWrappedTexts bounds each cache; past it the least recently used text is
// shaped again when next shown.
const maxWrappedTexts = 1 << 14

type wrapKey struct {
	text, font, features string
	size, letterSpacing  float32
	lineHeight           float32
	weight               s.Weight
	italic               bool
	width                float32
}

// shapeKey is what a span's line breaks and size depend on: colours and
// decorations do not move them.
func shapeKey(span ui.Span, width float32) wrapKey {
	look := s.Resolve(span.Style)
	return wrapKey{
		text: span.Text, font: look.Font(), features: look.FontFeatures(),
		size: look.FontSize(), letterSpacing: look.LetterSpacing(), lineHeight: look.LineHeight(), weight: look.FontWeight(), italic: look.Italic(),
		width: width,
	}
}

var (
	shapedLines = ttlcache.New(ttlcache.WithCapacity[wrapKey, []textLine](maxWrappedTexts))
	shapedSizes = ttlcache.New(ttlcache.WithCapacity[wrapKey, [2]float32](maxWrappedTexts))
	shapedFonts atomic.Uint64 // the fonts.Generation the entries were shaped with
)

// dropStaleShapes empties the caches once a font has been registered since
// they were filled: that font can shape and so wrap the same text differently.
func dropStaleShapes() {
	if g := fonts.Generation(); shapedFonts.Swap(g) != g {
		shapedLines.DeleteAll()
		shapedSizes.DeleteAll()
	}
}

// cachedWrappedLines is wrappedLines, kept for the next paint. The result is
// shared and must not be modified.
func cachedWrappedLines(span ui.Span, width float32) []textLine {
	dropStaleShapes()
	key := shapeKey(span, width)
	if it := shapedLines.Get(key); it != nil {
		return it.Value()
	}
	lines := wrappedLines(span, width)
	shapedLines.Set(key, lines, ttlcache.NoTTL)
	return lines
}

// MeasureSpan is the width and height span takes wrapped at wrap (none for
// 0), laid out as RichText lays it out.
func MeasureSpan(span ui.Span, wrap float32) (w, h float32) {
	dropStaleShapes()
	key := shapeKey(span, wrap)
	if it := shapedSizes.Get(key); it != nil {
		size := it.Value()
		return size[0], size[1]
	}
	w, h = shapeSpan(span, wrap)
	shapedSizes.Set(key, [2]float32{w, h}, ttlcache.NoTTL)
	return w, h
}

// shapeSpan is MeasureSpan without the cache, for text sized by the zoom,
// which would fill it with sizes never measured again.
func shapeSpan(span ui.Span, wrap float32) (w, h float32) {
	l := ui.ShapeRichText([]ui.Span{span}, span.Style, wrap)
	return l.Width, l.Height
}
