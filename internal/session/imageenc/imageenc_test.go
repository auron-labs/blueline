package imageenc

import (
	"bytes"
	"compress/zlib"
	"hash/adler32"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"math/rand/v2"
	"slices"
	"testing"
)

// testPicture is a w by h premultiplied picture with every kind of alpha:
// opaque, clear and partly covered pixels, smooth runs and noise.
func testPicture(w, h int, withAlpha bool) *image.RGBA {
	rng := rand.New(rand.NewPCG(uint64(w*h)+1, 0)) //nolint:gosec // G404: deterministic test randomness
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			a := byte(0xff)
			if withAlpha {
				switch (x / 7) % 3 {
				case 0:
					a = 0
				case 1:
					a = byte(rng.IntN(256)) //nolint:gosec // G115: bounded by IntN(256)
				}
			}
			c := func(v int) byte { return byte(uint32(byte(v)) * uint32(a) / 0xff) } //nolint:gosec // G115: test blend math stays in byte range
			i := img.PixOffset(x, y)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c(x*3+rng.IntN(8)), c(y*5), c(x+y), a
		}
	}
	return img
}

func TestEncodePNGDecodesAsImagePNG(t *testing.T) {
	for _, tc := range []struct {
		name      string
		w, h      int
		withAlpha bool
	}{
		{"opaque", 301, 17, false},
		{"alpha", 301, 17, true},
		{"one pixel", 1, 1, true},
		{"narrow", 3, 40, false},
		{"narrow alpha", 5, 40, true},
		// Many strips, the last one short.
		{"tall", 640, 2000, true},
		{"tall opaque", 640, 1500, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := testPicture(tc.w, tc.h, tc.withAlpha)
			var got, want bytes.Buffer
			if err := PNG(&got, img); err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(&want, img); err != nil {
				t.Fatal(err)
			}
			g, err := png.Decode(bytes.NewReader(got.Bytes()))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			w, _ := png.Decode(bytes.NewReader(want.Bytes()))
			if g.ColorModel() != w.ColorModel() {
				t.Fatalf("colour model %v, want %v", g.ColorModel(), w.ColorModel())
			}
			for y := range tc.h {
				for x := range tc.w {
					if g.At(x, y) != w.At(x, y) {
						t.Fatalf("pixel (%d,%d) is %v, want %v", x, y, g.At(x, y), w.At(x, y))
					}
				}
			}
		})
	}
}

func TestPDFImageStreamIsFlattenedOnWhite(t *testing.T) {
	img := testPicture(500, 2500, true) // several strips
	page := NewPage(img, 250, 1250)
	if page.pw != 500 || page.ph != 2500 {
		t.Fatalf("picture is %dx%d, want 500x2500", page.pw, page.ph)
	}
	zr, err := zlib.NewReader(bytes.NewReader(page.data))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(zr) // checks the combined Adler-32 too
	if err != nil {
		t.Fatal(err)
	}
	flat := drawOnWhite(img)
	want := make([]byte, 0, len(got))
	for i := 0; i < len(flat.Pix); i += 4 {
		want = append(want, flat.Pix[i], flat.Pix[i+1], flat.Pix[i+2])
	}
	if !bytes.Equal(got, want) {
		t.Fatal("PDF image stream differs from the picture flattened on white")
	}
	if par := OnWhite(img); !bytes.Equal(par.Pix, flat.Pix) {
		t.Fatal("OnWhite differs from draw.Over on white")
	}
}

func TestAdler32Combine(t *testing.T) {
	src := rand.NewChaCha8([32]byte{7})
	rng := rand.New(src) //nolint:gosec // G404: deterministic test randomness
	for _, n := range []int{0, 1, 5552, 65521, 65522, 200000} {
		a, b := make([]byte, rng.IntN(70000)), make([]byte, n)
		_, _ = src.Read(a)
		_, _ = src.Read(b)
		if got, want := adler32Combine(adler32.Checksum(a), adler32.Checksum(b), len(b)), adler32.Checksum(slices.Concat(a, b)); got != want {
			t.Fatalf("n=%d: %08x, want %08x", n, got, want)
		}
	}
}

func TestEncodeJPEGDecodesAsOneScan(t *testing.T) {
	for _, tc := range []struct {
		w, h      int
		withAlpha bool
	}{
		{5, 3, true},
		{301, 17, true}, // an odd number of blocks across, so tiles run over row ends
		{1000, 2100, true},
		{1000, 2100, false},
	} {
		img := testPicture(tc.w, tc.h, tc.withAlpha)
		// Areas of one colour, opaque and translucent, on and off the block grid.
		draw.Draw(img, image.Rect(0, tc.h/4, tc.w, tc.h/2), image.NewUniform(color.RGBA{200, 30, 90, 255}), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(tc.w/3, tc.h/2, tc.w, tc.h), image.NewUniform(color.RGBA{20, 60, 10, 100}), image.Point{}, draw.Src)
		var got, want bytes.Buffer
		if err := encodeJPEG(&got, img, 92); err != nil {
			t.Fatal(err)
		}
		if err := jpeg.Encode(&want, drawOnWhite(img), &jpeg.Options{Quality: 92}); err != nil {
			t.Fatal(err)
		}
		g, err := jpeg.Decode(bytes.NewReader(got.Bytes()))
		if err != nil {
			t.Fatalf("%dx%d: decode: %v", tc.w, tc.h, err)
		}
		w, _ := jpeg.Decode(bytes.NewReader(want.Bytes()))
		if g.Bounds() != w.Bounds() {
			t.Fatalf("%dx%d: bounds %v, want %v", tc.w, tc.h, g.Bounds(), w.Bounds())
		}
		for y := range tc.h {
			for x := range tc.w {
				if g.At(x, y) != w.At(x, y) {
					t.Fatalf("%dx%d: pixel (%d,%d) is %v, want %v", tc.w, tc.h, x, y, g.At(x, y), w.At(x, y))
				}
			}
		}
	}
}

// drawOnWhite is img drawn over white with image/draw, the reference OnWhite
// matches.
func drawOnWhite(img image.Image) *image.RGBA {
	b := img.Bounds()
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(dst, b, img, b.Min, draw.Over)
	return dst
}

func TestPaethLanesMatchesPaeth(t *testing.T) {
	const one = 0x0001000100010001
	for a := range 256 {
		for b := range 256 {
			for c := 0; c < 256; c += 4 {
				got := paethLanes(uint64(a)*one, uint64(b)*one, uint64(c)*one+0x0003000200010000)
				for lane := range 4 {
					if g, want := got>>(16*lane)&0xffff, paeth(uint8(a), uint8(b), uint8(c+lane)); g != uint64(want) { //nolint:gosec // G115: c+lane stays under 256
						t.Fatalf("paeth(%d, %d, %d) = %d, want %d", a, b, c+lane, g, want)
					}
				}
			}
		}
	}
}
