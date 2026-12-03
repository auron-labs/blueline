package ble

// imagecrop.go: the crop of an image fill and the geometry for editing it.
//
// An image fill has `mode` (cover, contain or stretch) and an optional
// `transform` [a b c d tx ty] that maps normalised image coordinates into the
// crop's unit box, so [2 0 0 1 -1 0] shows the right half. The mode
// then fits that crop into the shape as it would a whole image, and cover keeps
// the crop inside the image. Only scale and translation are read; a rotated or
// skewed crop is drawn as its scale and translation.

import "math"

// Affine is an image crop's 2D transform [a b c d tx ty].
type Affine [6]float64

// IdentityCrop is the transform that crops nothing.
var IdentityCrop = Affine{1, 0, 0, 1, 0, 0}

// ReadCrop reads an image fill's `transform`, or the identity when it is
// absent or malformed.
func ReadCrop(v any) Affine {
	list, ok := v.([]any)
	if !ok || len(list) != 6 {
		return IdentityCrop
	}
	var t Affine
	for i, item := range list {
		f, ok := Number(item)
		if !ok {
			return IdentityCrop
		}
		t[i] = f
	}
	if t[0] <= 0 || t[3] <= 0 {
		return IdentityCrop
	}
	return t
}

// Value returns the transform as a JSON-ready list.
func (t Affine) Value() []any {
	out := make([]any, len(t))
	for i, f := range t {
		out[i] = math.Round(f*1e6) / 1e6
	}
	return out
}

// CropSource is the part of an iw×ih image, in image pixels, that the
// transform selects. Cover keeps it inside the image.
func CropSource(mode string, iw, ih float64, t Affine) Rect {
	src := Rect{X: -t[4] / t[0] * iw, Y: -t[5] / t[3] * ih, W: iw / t[0], H: ih / t[3]}
	if mode != "cover" && mode != "" {
		return src
	}
	if shrink := min(iw/src.W, ih/src.H, 1); shrink < 1 {
		src = Rect{X: src.X + src.W*(1-shrink)/2, Y: src.Y + src.H*(1-shrink)/2, W: src.W * shrink, H: src.H * shrink}
	}
	src.X = max(0, min(iw-src.W, src.X))
	src.Y = max(0, min(ih-src.H, src.Y))
	return src
}

// FitSource places a srcW×srcH picture in a w×h box the way the mode does,
// centred; cover overflows the box and contain leaves gaps.
func FitSource(mode string, srcW, srcH, w, h float64) Rect {
	sx, sy := w/srcW, h/srcH
	switch mode {
	case "stretch":
	case "contain":
		sx = min(sx, sy)
		sy = sx
	default:
		sx = max(sx, sy)
		sy = sx
	}
	dw, dh := srcW*sx, srcH*sy
	return Rect{X: (w - dw) / 2, Y: (h - dh) / 2, W: dw, H: dh}
}

// ImageRect is where the whole image lands in a w×h box, in box pixels. It can
// extend past the box.
func ImageRect(mode string, iw, ih, w, h float64, t Affine) Rect {
	src := CropSource(mode, iw, ih, t)
	dst := FitSource(mode, src.W, src.H, w, h)
	sx, sy := dst.W/src.W, dst.H/src.H
	return Rect{X: dst.X - src.X*sx, Y: dst.Y - src.Y*sy, W: iw * sx, H: ih * sy}
}

// CropForImageRect is the transform that puts the whole image at r in a w×h
// box. It reproduces r in every mode when r keeps the image's proportions.
func CropForImageRect(r Rect, w, h float64) Affine {
	return Affine{r.W / w, 0, 0, r.H / h, r.X / w, r.Y / h}
}

// ConstrainCover grows and shifts r just enough to cover the w×h box, as the
// cover mode requires.
func ConstrainCover(r Rect, w, h float64) Rect {
	if grow := max(w/r.W, h/r.H, 1); grow > 1 {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		r.W, r.H = r.W*grow, r.H*grow
		r.X, r.Y = cx-r.W/2, cy-r.H/2
	}
	r.X = max(w-r.W, min(0, r.X))
	r.Y = max(h-r.H, min(0, r.Y))
	return r
}

// ScaleImageRect resizes r by dragging one of its corners (0 top-left, 1
// top-right, 2 bottom-right, 3 bottom-left) to a point, keeping the opposite
// corner fixed and the proportions.
func ScaleImageRect(r Rect, corner int, to Pt) Rect {
	corners := [4]Pt{{r.X, r.Y}, {r.X + r.W, r.Y}, {r.X + r.W, r.Y + r.H}, {r.X, r.Y + r.H}}
	moving, fixed := corners[corner], corners[(corner+2)%4]
	diagonal := moving.sub(fixed)
	factor := to.sub(fixed).dot(diagonal) / diagonal.dot(diagonal)
	factor = math.Max(factor, 0.05)
	moved := fixed.add(diagonal.scale(factor))
	return Rect{X: math.Min(fixed.X, moved.X), Y: math.Min(fixed.Y, moved.Y), W: math.Abs(moved.X - fixed.X), H: math.Abs(moved.Y - fixed.Y)}
}
