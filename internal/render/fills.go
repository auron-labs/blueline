package render

// fills.go: the parts of gradient and image fills the painter has no
// direct call for: gradient lines that are shorter or longer than the box,
// elliptical radial gradients, and cropped images.

import (
	"blueline/internal/ble"
	"math"

	"github.com/auron-labs/mygo/style"
	"github.com/auron-labs/mygo/ui"
)

// stretchStops places stops given on the gradient's own 0..1 line onto the
// box's CSS line, where the gradient starts at from and ends at to, and cuts
// away what falls outside the box.
func stretchStops(stops []ui.GradientStop, from, to float64) []ui.GradientStop {
	if to-from < 1e-6 {
		return stops
	}
	placed := make([]ui.GradientStop, len(stops))
	for i, s := range stops {
		placed[i] = ui.GradientStop{Color: s.Color, At: float32(from + float64(s.At)*(to-from))}
	}
	colorAt := func(at float32) style.Color {
		if at <= placed[0].At {
			return placed[0].Color
		}
		for i := 1; i < len(placed); i++ {
			if at <= placed[i].At {
				a, b := placed[i-1], placed[i]
				if b.At == a.At {
					return b.Color
				}
				return a.Color.Mix(b.Color, (at-a.At)/(b.At-a.At))
			}
		}
		return placed[len(placed)-1].Color
	}
	out := []ui.GradientStop{{Color: colorAt(0), At: 0}}
	for _, s := range placed {
		if s.At > 0 && s.At < 1 {
			out = append(out, s)
		}
	}
	return append(out, ui.GradientStop{Color: colorAt(1), At: 1})
}

// fillEllipseGradient fills the box with a radial gradient whose ellipse is
// the spec's size, turned by its rotation. The painter's radial gradient is
// circular, so it is drawn in a space stretched and turned about the centre.
func fillEllipseGradient(p *ui.Painter, r, clip ui.Rect, radius float32, spec ble.GradientSpec, stops []ui.GradientStop) {
	rx, ry := spec.Radii(float64(r.W), float64(r.H))
	if rx < 0.01 || ry < 0.01 {
		p.Fill(clip, stops[len(stops)-1].Color, radius)
		return
	}
	cx, cy := float64(r.X)+spec.CenterX*float64(r.W), float64(r.Y)+spec.CenterY*float64(r.H)
	// Large enough to cover the box once the stretch is undone.
	half := float32(3 * math.Hypot(float64(r.W), float64(r.H)) * math.Max(1, ry/rx))
	canvas := ui.Rect{X: float32(cx) - half, Y: float32(cy) - half, W: 2 * half, H: 2 * half}
	g := ui.RadialGradient{Stops: stops, Center: ui.Point{X: 0.5, Y: 0.5}, Radius: float32(ry)}
	p.Clip(clip, radius, func() {
		turn := ui.Scaling(float32(rx/ry), 1).Then(ui.Rotation(float32(-spec.Rotation)))
		p.Transform(turn.Around(float32(cx), float32(cy)), func() { p.FillRadialGradient(canvas, g, 0) })
	})
}

// drawCroppedImage draws the part of the bitmap the crop selects, fitted into
// r by the mode. Parts of the crop outside the image stay empty.
func drawCroppedImage(p *ui.Painter, img *ui.Bitmap, r ui.Rect, radius float32, mode string, crop ble.Affine, alpha float32) {
	iw, ih := img.Size()
	src := ble.CropSource(mode, float64(iw), float64(ih), crop)
	dst := ble.FitSource(mode, src.W, src.H, float64(r.W), float64(r.H))
	sx, sy := dst.W/src.W, dst.H/src.H
	seen := ble.Rect{X: math.Max(src.X, 0), Y: math.Max(src.Y, 0)}
	seen.W = math.Min(src.X+src.W, float64(iw)) - seen.X
	seen.H = math.Min(src.Y+src.H, float64(ih)) - seen.Y
	if seen.W <= 0 || seen.H <= 0 {
		return
	}
	shown := ui.Rect{
		X: r.X + float32(dst.X+(seen.X-src.X)*sx), Y: r.Y + float32(dst.Y+(seen.Y-src.Y)*sy),
		W: float32(seen.W * sx), H: float32(seen.H * sy),
	}
	opts := ui.ImageOptions{}
	if alpha < 1 {
		opts.Tint = style.RGBA(255, 255, 255, alpha)
	}
	p.Clip(r, radius, func() {
		p.ImageRegion(img, ui.Rect{X: float32(seen.X), Y: float32(seen.Y), W: float32(seen.W), H: float32(seen.H)}, shown, opts)
	})
}
