package render

// text_cache.go: wrapped lines of text, shaped once. A zoomed paint (every
// canvas frame, and every export) lays wrapped text out line by line at
// document size, and shaping a paragraph costs far more than drawing it.

import (
	"sync"

	"github.com/auron-labs/mygo/ui"
)

// maxWrappedTexts bounds the cache; past it the cache starts over, which
// costs one reshaping of what is still shown.
const maxWrappedTexts = 1 << 14

type wrapKey struct {
	span  ui.Span
	width float32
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
	key := wrapKey{span: ui.Span{
		Text: span.Text, Font: span.Font, Size: span.Size, Weight: span.Weight, Italic: span.Italic,
		LetterSpacing: span.LetterSpacing, NoLetterSpacing: span.NoLetterSpacing, Features: span.Features, Lang: span.Lang,
		PaddingX: span.PaddingX, PaddingStart: span.PaddingStart,
		ObjectWidth: span.ObjectWidth, ObjectHeight: span.ObjectHeight, ObjectDescent: span.ObjectDescent,
	}, width: width}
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
