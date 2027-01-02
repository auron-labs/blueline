package editor

// art.go: art files in the editor. Designs place their artboards from the
// Assets tab, and an artboard is previewed at the small sizes a mark has to
// read at.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"blueline/internal/render"
	"blueline/internal/textfmt"
	"context"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo/onevra/components"
	"github.com/auron-labs/mygo/onevra/icons/lucide"
	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// isArt is whether the file holds artwork.
func (a *editorApp) isArt() bool { return a.cv.Doc.Art() != nil }

// artboardWatch follows the artboards of an open art file, to say when one a
// design places goes.
type artboardWatch struct {
	seen    []string // every artboard the file has had while open
	missing []string // those of seen it has no longer
	warning string
}

// warnOfRemovedArtboards names the designs that stop opening because an
// artboard they place is gone. The project is searched only when the set of
// missing artboards changes.
func (s *canvas) warnOfRemovedArtboards() {
	if s.Doc.Art() == nil || s.path == nil {
		return
	}
	var here, missing []string
	for _, board := range s.Doc.Artboards() {
		here = append(here, board.ID)
		if !slices.Contains(s.artboards.seen, board.ID) {
			s.artboards.seen = append(s.artboards.seen, board.ID)
		}
	}
	for _, id := range s.artboards.seen {
		if !slices.Contains(here, id) {
			missing = append(missing, id)
		}
	}
	if slices.Equal(missing, s.artboards.missing) {
		return
	}
	s.artboards.missing = missing
	if s.Status == s.artboards.warning {
		s.Status = ""
	}
	s.artboards.warning = ""
	if missing == nil {
		return
	}
	placements, err := s.sh.tools.ArtPlacements(s.path())
	if err != nil {
		slog.Warn("find designs placing a removed artboard", "path", s.path(), "error", err)
		return
	}
	var users []string
	for _, p := range placements {
		if slices.ContainsFunc(p.Artboards, func(id string) bool { return slices.Contains(missing, id) }) {
			users = append(users, projects.ShortPath(p.FilePath))
		}
	}
	if users != nil {
		s.artboards.warning = textfmt.List(users) + " will not open once this file is saved, until you put the artboard back or stop placing it there"
		s.Status = s.artboards.warning
	}
}

// screenCount says how many screens d has, which in an art file are its
// artboards.
func screenCount(d *ble.Document, n int) string {
	if d.Art() != nil {
		return textfmt.Count(n, "artboard", "artboards")
	}
	return textfmt.Count(n, "screen", "screens")
}

// Dragged rows carry what they place after these.
const (
	componentDrag = "component:"
	artDrag       = "art:"
)

// dropAsset places what was dragged from the Assets tab at a point of the
// parent new layers go into.
func (a *editorApp) dropAsset(value string, at ble.Point) {
	if id, ok := strings.CutPrefix(value, componentDrag); ok && a.cv.Doc.Reusable(id) != nil {
		a.cv.insertInstanceID(id, at)
		return
	}
	if target, ok := strings.CutPrefix(value, artDrag); ok {
		if path, artboard, ok := strings.Cut(target, "\x00"); ok {
			a.placeArt(path, artboard, at)
		}
	}
}

// placeArt adds an instance of an artboard of the art file at path and selects
// it.
func (a *editorApp) placeArt(path, artboard string, at ble.Point) {
	inst, _, err := a.cv.WS.PlaceArt(a.doc.Path(), path, artboard, a.cv.DrawParent(), at.X, at.Y, 0, 0)
	if err != nil {
		a.cv.showError(err)
		return
	}
	a.cv.showError(a.cv.SelectByID([]string{inst.ID}))
}

// artFiles are the project's art files with artwork to place in this one,
// cut to the artboards the search finds.
func (a *editorApp) artFiles() []projects.Design {
	if a.activeProject() == nil {
		return nil
	}
	query := strings.TrimSpace(a.assetsTab.componentQuery)
	own := docpath.Canonical(a.doc.Path())
	var out []projects.Design
	for _, d := range a.nav.designs {
		if !d.Art || d.Err != nil || docpath.Canonical(d.Path) == own {
			continue
		}
		if !matchesQuery(d.Name, query) {
			d.Artboards = slices.DeleteFunc(slices.Clone(d.Artboards), func(b projects.Artboard) bool { return !matchesQuery(b.Name, query) })
		}
		if len(d.Artboards) > 0 {
			out = append(out, d)
		}
	}
	return out
}

// assetArtwork is the Components view's art files and their artboards.
func (a *editorApp) assetArtwork() {
	paths := live(func() []string {
		files := a.artFiles()
		out := make([]string, len(files))
		for i, d := range files {
			out[i] = d.Path
		}
		return out
	})
	ui.Show(live(func() bool { return len(a.artFiles()) > 0 }), func() {
		assetCaption("Artwork").Style(style.Padding(12, 8, 4))
		ui.For(paths, func(path string) string { return path }, a.artFileSection)
	})
}

// artFileSection is one art file's artboards, each with a preview.
func (a *editorApp) artFileSection(path string) {
	file := func() projects.Design {
		files := a.artFiles()
		if i := slices.IndexFunc(files, func(d projects.Design) bool { return d.Path == path }); i >= 0 {
			return files[i]
		}
		return projects.Design{}
	}
	// The file is read again when it changes on disk.
	read := ui.NewAsync(live(func() time.Time { return file().Modified }), func(context.Context, time.Time) (*ble.Document, error) {
		return ble.ReadArt(path)
	})
	preview := &artPreview{images: render.NewImageCache(), extents: render.NewExtents()}
	searching := func() bool { return strings.TrimSpace(a.assetsTab.componentQuery) != "" }
	a.assetSection("art:"+path, lucide.PenTool(), file().Name, func() int { return len(file().Artboards) }, true, searching, nil, func() {
		ui.For(live(func() []projects.Artboard { return file().Artboards }), func(b projects.Artboard) string { return b.ID }, func(b projects.Artboard) {
			a.artboardRow(path, b, read, preview)
		})
	})
}

// artboardRow places the artboard on a click, or where it is dragged to.
func (a *editorApp) artboardRow(path string, b projects.Artboard, read *ui.Async[*ble.Document], preview *artPreview) {
	p := palette
	row := assetButton("artboard-"+b.ID, "Place "+b.Name, assetIndent).Style(style.Height(48))
	row.Children(func() {
		thumb := ui.Box().Style(style.Width(40), style.Height(40), style.NoShrink(true), style.Radius(4), style.Background(p.raised))
		thumb.Draw(func(painter *ui.Painter, r ui.Rect) { preview.draw(painter, r, read.Peek(), b.ID) })
		ui.Effect(func() {
			read.Get()
			thumb.Repaint()
		})
		components.Text(b.Name).Style(style.FontSize(13), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		components.Icon(lucide.Plus()).Style(style.Width(14), style.Height(14), style.TextColor(p.muted))
	})
	row.Drag(artDrag + path + "\x00" + b.ID)
	row.OnClick(func() { a.placeArt(path, b.ID, ble.Point{X: 100, Y: 100}) })
}

// artPreview draws artboards of an art file read for the Assets tab, laying the
// file out once for each reading of it.
type artPreview struct {
	doc     *ble.Document
	laid    *ble.LaidOut
	images  *render.ImageCache
	extents *render.Extents
}

func (v *artPreview) draw(p *ui.Painter, r ui.Rect, d *ble.Document, artboard string) {
	if d == nil {
		return
	}
	if d != v.doc {
		v.doc, v.laid = d, d.Layout(render.Measurer{Painter: p})
	}
	drawArtboard(p, r, d, v.laid, artboard, v.images, v.extents)
}

// drawArtboard draws an artboard of d, laid out as laid, to fit r. extents
// keeps what it reads of the artboard for the next drawing of it.
func drawArtboard(p *ui.Painter, r ui.Rect, d *ble.Document, laid *ble.LaidOut, artboard string, images *render.ImageCache, extents *render.Extents) (found render.Painted) {
	root := laid.Find(artboard)
	if root == nil {
		return found
	}
	bounds := laid.Boxes.At(root)
	if bounds.W <= 0 || bounds.H <= 0 {
		return found
	}
	frame := ble.Rect{X: float64(r.X), Y: float64(r.Y), W: float64(r.W), H: float64(r.H)}
	scale := frame.ScaleToFit(bounds)
	origin := frame.CentredOrigin(bounds, scale)
	p.Clip(r, 0, func() {
		// The size is baked into the geometry: under a transform that shrinks
		// it, the painter would draw every shape at the size the document
		// gives it, a drawing of a thousand units for a picture of sixteen.
		p.Transform(ui.Translation(float32(origin.X), float32(origin.Y)).Around(0, 0), func() {
			found = render.DrawCached(d, p, laid.Boxes, []*ble.Expanded{root}, render.Measurer{Painter: p}, images, scale, nil, true, extents)
		})
	})
	return found
}

// artboardPreviewSizes are the sides a mark is judged at, in units, each half
// the next.
var artboardPreviewSizes = []float32{16, 32, 64}

// paintedDesign is a design as it was painted: the canvas holding it and the
// layout generation.
type paintedDesign struct {
	cv  *canvas
	gen uint64
}

// artboardPicture is the selected artboard painted small, once for all its
// previews: in full at the largest of their sizes, and in half from that, at
// half the size. A preview shows the one it fits or is half of, which the
// painter halves by averaging its pixels: the drawing is painted once, not
// for every size on every background.
type artboardPicture struct {
	full, half *ui.Canvas
	extents    *render.Extents
	// shown is the design painted, and work how much there was to paint of
	// it (render.Painted.Work).
	shown paintedDesign
	drawn bool
	work  int
	// asked is the design last asked for, and askedAt when it first was.
	asked   paintedDesign
	askedAt time.Time
}

// show draws the artboard id of cv's design in r, a square preview.
func (pic *artboardPicture) show(p *ui.Painter, r ui.Rect, cv *canvas, id string) {
	scale := p.Scale()
	side := max(1, int(math.Ceil(float64(artboardPreviewSizes[len(artboardPreviewSizes)-1]*scale))))
	if pic.full != nil {
		if w, _ := pic.full.Size(); w != side {
			pic.full = nil
		}
	}
	if pic.full == nil {
		pic.full, pic.half, pic.drawn = ui.NewCanvas(side, side), ui.NewCanvas((side+1)/2, (side+1)/2), false
	}
	if now := (paintedDesign{cv, cv.LayoutGen()}); !pic.drawn || pic.shown != now {
		if pic.asked != now {
			pic.asked, pic.askedAt = now, p.Now()
		}
		// A drawing that is heavy to paint is painted once its edits rest:
		// while a part of it is dragged, every step is an edit.
		if wait := settleAfter - p.Now().Sub(pic.askedAt); pic.drawn && pic.shown.cv == cv && pic.work >= heavyWork && wait > 0 {
			p.RepaintAfter(wait)
		} else {
			whole := ui.Rect{W: float32(side), H: float32(side)}
			var found render.Painted
			pic.full.Draw(p, func(cp *ui.Painter) {
				found = drawArtboard(cp, whole, cv.Doc, cv.Layout(), id, cv.Images(), pic.extents)
			})
			hw, hh := pic.half.Size()
			pic.half.Draw(p, func(cp *ui.Painter) {
				cp.Image(pic.full.Bitmap(), ui.Rect{W: float32(hw), H: float32(hh)}, ui.FillBox)
			})
			pic.shown, pic.drawn, pic.work = now, true, found.Work
		}
	}
	from := pic.full
	if float64(r.W*scale)*2 < float64(side) {
		from = pic.half
	}
	p.Image(from.Bitmap(), r, ui.FillBox)
}

// artboardPreview shows the selected artboard small, on a light and a dark
// background.
func (a *editorApp) artboardPreview(id string) {
	pic := &artboardPicture{extents: render.NewExtents()}
	a.propertySection("Preview", func() {
		for _, surface := range []struct {
			name  string
			color style.Color
		}{{"light", style.Hex("#F8F8FA")}, {"dark", style.Hex("#202124")}} {
			ui.Row().Style(style.Width(style.Fill), style.Height(80), style.Gap(24), style.Radius(8), style.Justify(style.Center), style.Align(style.Center), style.Background(surface.color)).Children(func() {
				for _, size := range artboardPreviewSizes {
					box := ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).
						Label(textfmt.Count(int(size), "pixel", "pixels") + " on " + surface.name)
					box.Draw(func(p *ui.Painter, r ui.Rect) { pic.show(p, r, a.cv, id) })
					// The drawing changes with the layout alone, not with each
					// pan, selection or keystroke.
					ui.Watch(live(func() paintedDesign { return paintedDesign{a.cv, a.cv.LayoutGen()} }), func(_, _ paintedDesign) { box.Repaint() })
				}
			})
		}
	})
}
