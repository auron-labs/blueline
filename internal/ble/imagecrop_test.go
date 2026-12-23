package ble

import (
	"math"
	"testing"
)

func rectNear(a, b Rect) bool {
	return near(a.X, b.X) && near(a.Y, b.Y) && near(a.W, b.W) && near(a.H, b.H)
}

func TestSchemaRightHalfCrop(t *testing.T) {
	right := Affine{2, 0, 0, 1, -1, 0}
	if src := CropSource("stretch", 400, 200, right); !rectNear(src, Rect{200, 0, 200, 200}) {
		t.Errorf("source = %+v, want the right half", src)
	}
	// The right half (200x200) covers a 100x100 box exactly.
	if got := ImageRect("cover", 400, 200, 100, 100, right); !rectNear(got, Rect{-100, 0, 200, 100}) {
		t.Errorf("image rect = %+v", got)
	}
}

func TestImageRectForEachMode(t *testing.T) {
	const iw, ih, w, h = 400.0, 200.0, 100.0, 100.0
	cases := map[string]Rect{
		"cover":   {-50, 0, 200, 100},
		"contain": {0, 25, 100, 50},
		"stretch": {0, 0, 100, 100},
	}
	for mode, want := range cases {
		if got := ImageRect(mode, iw, ih, w, h, IdentityAffine); !rectNear(got, want) {
			t.Errorf("%s: %+v, want %+v", mode, got, want)
		}
	}
}

func TestCoverCropStaysInsideTheImage(t *testing.T) {
	off := Affine{1, 0, 0, 1, 0.5, 0} // shifted right: crop would start at -0.5
	if src := CropSource("cover", 400, 200, off); src.X != 0 {
		t.Errorf("cover crop = %+v, want clamped to the image", src)
	}
	if src := CropSource("contain", 400, 200, off); src.X != -200 {
		t.Errorf("contain crop = %+v, want left as set", src)
	}
	zoomedOut := Affine{0.5, 0, 0, 0.5, 0, 0} // crop larger than the image
	if src := CropSource("cover", 400, 200, zoomedOut); src.W > 400 || src.H > 200 {
		t.Errorf("zoomed-out cover crop = %+v", src)
	}
}

func TestCropForImageRectRoundTrips(t *testing.T) {
	const iw, ih, w, h = 300.0, 200.0, 120.0, 80.0
	for _, mode := range []string{"cover", "contain", "stretch"} {
		want := Rect{-30, -10, 240, 160} // 1.5 aspect, like the image
		if mode == "contain" {
			want = Rect{10, 10, 60, 40}
		}
		tr := CropForImageRect(want, w, h)
		if got := ImageRect(mode, iw, ih, w, h, tr); !rectNear(got, want) {
			t.Errorf("%s: %+v, want %+v", mode, got, want)
		}
		again := ReadCrop(tr.Value())
		if got := ImageRect(mode, iw, ih, w, h, again); !rectNear(got, want) {
			t.Errorf("%s after JSON: %+v", mode, got)
		}
	}
}

func TestConstrainCoverAndScaleCorner(t *testing.T) {
	r := ConstrainCover(Rect{20, 10, 60, 40}, 100, 80)
	if r.X > 0 || r.Y > 0 || r.X+r.W < 100 || r.Y+r.H < 80 {
		t.Errorf("not covering: %+v", r)
	}
	moved := ConstrainCover(Rect{-300, 0, 400, 300}, 100, 80)
	if moved.X != -300 || moved.X+moved.W != 100 {
		t.Errorf("clamp = %+v", moved)
	}
	scaled := ScaleImageRect(Rect{0, 0, 100, 50}, 2, Point{200, 100})
	if !rectNear(scaled, Rect{0, 0, 200, 100}) {
		t.Errorf("scaled = %+v", scaled)
	}
	if got := ScaleImageRect(Rect{10, 10, 100, 50}, 0, Point{500, 500}); math.Abs(got.W/got.H-2) > 1e-9 || got.W < 1 {
		t.Errorf("flipping through the opposite corner = %+v", got)
	}
}

func TestReadCropRejectsBadTransforms(t *testing.T) {
	for _, v := range []any{nil, []any{1.0}, []any{"a", 0.0, 0.0, 1.0, 0.0, 0.0}, []any{0.0, 0.0, 0.0, 1.0, 0.0, 0.0}} {
		if ReadCrop(v) != IdentityAffine {
			t.Errorf("ReadCrop(%v) is not the identity", v)
		}
	}
}
