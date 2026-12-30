package markup

import "bytes"

// longText is how long a string is before svgText refers to it rather than
// copying it.
const longText = 4 << 10

// svgText gathers markup. Embedded images make up nearly all of an export
// that has them, each a string of megabytes that may be placed many times, so
// they are copied only once, into the finished document.
type svgText struct {
	// whole is what comes before tail, in order.
	whole []string
	size  int
	tail  bytes.Buffer
}

func (t *svgText) Write(p []byte) (int, error) {
	n, _ := t.tail.Write(p) // never fails
	return n, nil
}

func (t *svgText) WriteString(s string) {
	if len(s) < longText {
		t.tail.WriteString(s)
		return
	}
	if t.tail.Len() > 0 {
		t.keep(t.tail.String())
		t.tail.Reset()
	}
	t.keep(s)
}

func (t *svgText) keep(s string) {
	t.whole = append(t.whole, s)
	t.size += len(s)
}

func (t *svgText) Len() int { return t.size + t.tail.Len() }

func (t *svgText) appendTo(out []byte) []byte {
	for _, s := range t.whole {
		out = append(out, s...)
	}
	return append(out, t.tail.Bytes()...)
}
