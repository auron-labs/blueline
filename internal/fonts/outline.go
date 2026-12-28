package fonts

// outline.go turns text into the outlines of its glyphs, from the same font
// files the text engine draws with, so that artwork exported with them does
// not depend on the fonts of the machine that opens it.

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"

	"github.com/auron-labs/mygo/framework/logging"
	sysfont "github.com/tdewolff/font"

	textfont "github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/harfbuzz"
)

// Pen receives glyph outlines, y running down.
type Pen interface {
	MoveTo(x, y float64)
	LineTo(x, y float64)
	QuadTo(cx, cy, x, y float64)
	CubeTo(c1x, c1y, c2x, c2y, x, y float64)
	Close()
}

// Text is one line to outline.
type Text struct {
	Content string
	// Family is a CSS font-family list, as Stack returns it.
	Family        string
	Weight        int
	Italic        bool
	Size          float64
	LetterSpacing float64
}

// Line is where a line's decorations go: its width, and the top and
// thickness of the underline and strikethrough, relative to the baseline.
type Line struct {
	Width                   float64
	UnderlineY, UnderlineH  float64
	StrikethroughY, StrikeH float64
}

// syntheticSlant is how far a glyph leans per unit of height when a family
// has no italic face.
const syntheticSlant = 0.21

// Outline draws the glyphs of t to pen, starting at x on the baseline at y.
// It reports false, having drawn nothing, when no font file has every glyph:
// an empty family (the system's own font), one that is not installed as a
// font file, or text that needs fallback or colour fonts.
func Outline(pen Pen, t Text, x, y float64) (Line, bool) {
	face := typeface(t.Family, t.Weight, t.Italic)
	if face == nil || t.Family == "" {
		return Line{}, false
	}
	runes := []rune(t.Content)
	buf := harfbuzz.NewBuffer()
	buf.AddRunes(runes, 0, -1)
	buf.GuessSegmentProperties()
	var features []harfbuzz.Feature
	if t.LetterSpacing != 0 {
		// Tracked-out letters do not join into ligatures.
		for _, tag := range []string{"liga=0", "clig=0"} {
			if f, err := harfbuzz.ParseFeature(tag); err == nil {
				features = append(features, f)
			}
		}
	}
	buf.Shape(harfbuzz.NewFont(face), features)

	outlines := make([]textfont.GlyphOutline, len(buf.Info))
	for i, info := range buf.Info {
		outline, ok := face.GlyphDataOutline(info.Glyph)
		if !ok || info.Glyph == 0 {
			return Line{}, false
		}
		outlines[i] = outline
	}

	scale := t.Size / float64(face.Upem())
	slant := 0.0
	if t.Italic && face.Describe().Aspect.Style != textfont.StyleItalic {
		slant = syntheticSlant
	}
	at := x
	for i, pos := range buf.Pos {
		gx, gy := at+float64(pos.XOffset)*scale, y-float64(pos.YOffset)*scale
		point := func(p ot.SegmentPoint) (float64, float64) {
			up := float64(p.Y) * scale
			return gx + float64(p.X)*scale + up*slant, gy - up
		}
		drawSegments(pen, outlines[i].Segments, point)
		at += float64(pos.XAdvance) * scale
		if i == len(buf.Info)-1 || buf.Info[i+1].Cluster != buf.Info[i].Cluster {
			at += t.LetterSpacing
		}
	}

	metric := func(m textfont.LineMetric) float64 { return float64(face.LineMetric(m)) * scale }
	return Line{
		Width:      at - x,
		UnderlineY: -metric(textfont.UnderlinePosition), UnderlineH: metric(textfont.UnderlineThickness),
		StrikethroughY: -metric(textfont.StrikethroughPosition), StrikeH: metric(textfont.StrikethroughThickness),
	}, true
}

func drawSegments(pen Pen, segments []ot.Segment, point func(ot.SegmentPoint) (float64, float64)) {
	open := false
	for _, s := range segments {
		switch s.Op {
		case ot.SegmentOpMoveTo:
			if open {
				pen.Close()
			}
			pen.MoveTo(point(s.Args[0]))
			open = true
		case ot.SegmentOpLineTo:
			pen.LineTo(point(s.Args[0]))
		case ot.SegmentOpQuadTo:
			cx, cy := point(s.Args[0])
			x, y := point(s.Args[1])
			pen.QuadTo(cx, cy, x, y)
		case ot.SegmentOpCubeTo:
			ax, ay := point(s.Args[0])
			bx, by := point(s.Args[1])
			x, y := point(s.Args[2])
			pen.CubeTo(ax, ay, bx, by, x, y)
		}
	}
	if open {
		pen.Close()
	}
}

// source is one font file, parsed when first asked about.
type source struct {
	data  func() ([]byte, error)
	once  sync.Once
	fonts []*textfont.Font
}

func (s *source) parsed() []*textfont.Font {
	s.once.Do(func() {
		data, err := s.data()
		if err == nil {
			var faces []*textfont.Face
			if faces, err = textfont.ParseTTC(bytes.NewReader(data)); err == nil {
				for _, f := range faces {
					s.fonts = append(s.fonts, f.Font)
				}
			}
		}
		if err != nil {
			logging.ReportUnexpected(context.Background(), slog.Default(), "fonts.Outline", "fonts", fmt.Errorf("read font for outlines: %w", err))
		}
	})
	return s.fonts
}

// registered are the files behind the families given to the text engine, by
// lowercased name.
var registered struct {
	sync.Mutex
	sources map[string][]*source
}

func keepSource(data []byte, family string) {
	registered.Lock()
	defer registered.Unlock()
	if registered.sources == nil {
		registered.sources = map[string][]*source{}
	}
	key := strings.ToLower(family)
	registered.sources[key] = append(registered.sources[key], &source{data: func() ([]byte, error) { return data, nil }})
}

// systemSources are the installed font files by lowercased family name,
// listed on first use.
var systemSources = sync.OnceValue(func() map[string][]*source {
	out := map[string][]*source{}
	found, err := sysfont.FindSystemFonts(sysfont.DefaultFontDirs())
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "fonts.systemSources", "fonts", fmt.Errorf("list system fonts: %w", err))
		return out
	}
	for family, styles := range found.Fonts {
		key := strings.ToLower(family)
		for _, meta := range styles {
			file := meta.Filename
			out[key] = append(out[key], &source{data: func() ([]byte, error) { return os.ReadFile(file) }}) //nolint:gosec // G304: an installed font file
		}
	}
	return out
})

// typeface is the face the text engine would draw a family list with: the
// first family of the list that has a font file, fonts given to the engine
// before installed ones, at the nearest style and weight.
func typeface(stack string, weight int, italic bool) *textfont.Face {
	for _, family := range Families(stack) {
		if IsGeneric(family) {
			continue
		}
		key := strings.ToLower(family)
		registered.Lock()
		sources := registered.sources[key]
		registered.Unlock()
		if len(sources) == 0 {
			sources = systemSources()[key]
		}
		var best *textfont.Font
		bestScore := 0.0
		for _, s := range sources {
			for _, f := range s.parsed() {
				aspect := f.Describe().Aspect
				score := float64(aspect.Weight) - float64(weight)
				score = max(score, -score)
				if (aspect.Style == textfont.StyleItalic) != italic {
					score += 10000
				}
				if best == nil || score < bestScore {
					best, bestScore = f, score
				}
			}
		}
		if best != nil {
			face := textfont.NewFace(best)
			face.SetVariations([]textfont.Variation{{Tag: ot.MustNewTag("wght"), Value: float32(weight)}})
			return face
		}
	}
	return nil
}
