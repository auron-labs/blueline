package render

import mygostyle "github.com/auron-labs/mygo/style"

// What the canvas draws where a layer leaves something unset. The exporters
// draw the same.
var (
	// Ink is the colour of text and icons with no fill.
	Ink = mygostyle.RGB(32, 36, 48)
	// NotePaper is a note with no colour, and NoteInk its text.
	NotePaper = mygostyle.RGB(254, 228, 132)
	NoteInk   = mygostyle.RGB(60, 50, 10)
	// MissingImage stands in for an image that cannot be read.
	MissingImage = mygostyle.RGBA(160, 160, 170, 0.2353)
	// BrowserCard is the backdrop of a browser layer.
	BrowserCard = mygostyle.RGB(240, 242, 248)
)

// Notes set their text at a fixed size in a card with this padding and
// corner radius.
const (
	NotePadding   = 8
	NoteFontSize  = 13
	NoteRadius    = 4
	BrowserRadius = 8
)
