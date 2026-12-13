package render

// text_cache.go: wrapped lines and sizes of text, shaped once. A zoomed paint
// (every canvas frame, and every export) lays wrapped text out line by line at
// document size, and laying a design out again after an edit measures every
// text of the edited layer; shaping a paragraph costs far more than either.

import (
	"sync"

	s "github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// maxWrappedTexts bounds the cache; past it the cache starts over, which
// costs one reshaping of what is still shown.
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

var wrapped = struct {
	sync.Mutex
	lines map[wrapKey][]textLine
	sizes map[wrapKey][2]float32
}{lines: map[wrapKey][]textLine{}, sizes: map[wrapKey][2]float32{}}

// ForgetShapedText drops the wrapped lines kept for text: a font registered
// since can shape and so wrap the same text differently.
func ForgetShapedText() {
	wrapped.Lock()
	clear(wrapped.lines)
	clear(wrapped.sizes)
	wrapped.Unlock()
}

// cachedWrappedLines is wrappedLines, kept for the next paint. The result is
// shared and must not be modified.
func cachedWrappedLines(span ui.Span, width float32) []textLine {
	key := shapeKey(span, width)
	wrapped.Lock()
	lines, ok := wrapped.lines[key]
	wrapped.Unlock()
	if ok {
		return lines
	}
	lines = wrappedLines(span, width)
	wrapped.Lock()
	if len(wrapped.lines) >= maxWrappedTexts {
		clear(wrapped.lines)
	}
	wrapped.lines[key] = lines
	wrapped.Unlock()
	return lines
}

// MeasureSpan is the width and height span takes wrapped at wrap (none for
// 0), laid out as RichText lays it out.
func MeasureSpan(span ui.Span, wrap float32) (w, h float32) {
	key := shapeKey(span, wrap)
	wrapped.Lock()
	size, ok := wrapped.sizes[key]
	wrapped.Unlock()
	if ok {
		return size[0], size[1]
	}
	w, h = shapeSpan(span, wrap)
	wrapped.Lock()
	if len(wrapped.sizes) >= maxWrappedTexts {
		clear(wrapped.sizes)
	}
	wrapped.sizes[key] = [2]float32{w, h}
	wrapped.Unlock()
	return w, h
}

// shapeSpan is MeasureSpan without the cache, for text sized by the zoom,
// which would fill it with sizes never measured again.
func shapeSpan(span ui.Span, wrap float32) (w, h float32) {
	l := ui.ShapeRichText([]ui.Span{span}, span.Style, wrap)
	return l.Width, l.Height
}
