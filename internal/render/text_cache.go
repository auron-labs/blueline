package render

// text_cache.go: wrapped lines of text, shaped once. A zoomed paint (every
// canvas frame, and every export) lays wrapped text out line by line at
// document size, and shaping a paragraph costs far more than drawing it.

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
	weight               s.Weight
	italic               bool
	width                float32
}

var wrapped = struct {
	sync.Mutex
	lines map[wrapKey][]textLine
}{lines: map[wrapKey][]textLine{}}

// ForgetShapedText drops the wrapped lines kept for text: a font registered
// since can shape and so wrap the same text differently.
func ForgetShapedText() {
	wrapped.Lock()
	clear(wrapped.lines)
	wrapped.Unlock()
}

// cachedWrappedLines is wrappedLines, kept for the next paint. The result is
// shared and must not be modified.
func cachedWrappedLines(span ui.Span, width float32) []textLine {
	// Colours and decorations do not move a line break.
	look := s.Resolve(span.Style)
	key := wrapKey{
		text: span.Text, font: look.Font(), features: look.FontFeatures(),
		size: look.FontSize(), letterSpacing: look.LetterSpacing(), weight: look.FontWeight(), italic: look.Italic(),
		width: width,
	}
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
