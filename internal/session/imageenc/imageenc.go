// Package imageenc encodes rendered pictures as PNG, JPEG, WebP and PDF,
// flattening on white where a format has no alpha.
//
// An export of a large design is a picture of hundreds of megapixels, and
// image/png filters and deflates it on one core, which takes several times
// longer than painting it. Here the rows are cut into strips that are
// filtered and deflated at once, then joined into one zlib stream: each
// strip but the last ends on a byte boundary with a sync flush, so the
// deflate data simply follows on, and the Adler-32 checksums of the strips
// combine into the stream's. The picture decodes to the same pixels; the
// file is a little larger, as no match reaches back across strips.
//
// An encoder takes its picture in bands, which may be encoded at once too, so
// that a band encodes while others are still being painted.
package imageenc

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/adler32"
	"hash/crc32"
	"hash/maphash"
	"image"
	"image/jpeg"
	"io"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/sync/errgroup"
)

// JPEGQuality is the quality JPEGs are encoded at.
const JPEGQuality = 92

// Encode writes img as format: jpg or jpeg (flattened on white), webp
// (lossless) or, for anything else, PNG.
func Encode(w io.Writer, img *image.RGBA, format string) error {
	switch format {
	case "jpg", "jpeg":
		return encodeJPEG(w, img, JPEGQuality)
	case "webp":
		if err := nativewebp.Encode(w, img, nil); err != nil {
			return fmt.Errorf("encode WebP: %w", err)
		}
		return nil
	}
	return PNG(w, img)
}

// stripBytes is about how many bytes of rows a strip deflates: enough that
// a strip compresses as well as a whole picture does, small enough that
// several strips keep every core busy.
const stripBytes = 1 << 20

// deflateLevel is one under the default, which takes half as long again on
// flat pictures to make them about a hundredth smaller.
const deflateLevel = 5

// BandEncoder encodes a picture handed over in bands, counted from the top,
// each but the last a multiple of unit rows high. add may be called for
// several bands at once, and finish once every band was added.
type BandEncoder interface {
	Unit() int
	Add(i int, band *image.RGBA) error
	Finish(w io.Writer) error
}

// EncodeWhole encodes img as the only band of enc.
func EncodeWhole(w io.Writer, img *image.RGBA, enc BandEncoder) error {
	if err := enc.Add(0, img); err != nil {
		return err
	}
	return enc.Finish(w)
}

// zlibBand is a stretch of a zlib stream: the deflate data of its strips, and
// the checksum and length of what they hold.
type zlibBand struct {
	parts [][]byte
	sum   uint32
	size  int
}

// zlibStrips deflates rows rows of rowBytes bytes each, in strips that
// strip(y0, y1, buf) fills on several cores: it appends the bytes of rows y0
// to y1-1 to buf and returns it.
func zlibStrips(rows, rowBytes int, strip func(y0, y1 int, buf []byte) []byte) zlibBand {
	per := max(1, stripBytes/max(rowBytes, 1))
	n := (rows + per - 1) / per
	parts := make([][]byte, n)
	sums := make([]uint32, n)
	lens := make([]int, n)
	parallelFor(n, func(i int) {
		st := stripPool.Get().(*stripState)
		defer stripPool.Put(st)
		raw := strip(i*per, min((i+1)*per, rows), st.raw[:0])
		st.raw = raw
		sums[i], lens[i] = adler32.Checksum(raw), len(raw)
		st.out.Reset()
		st.zw.Reset(&st.out)
		// Deflating into a bytes.Buffer cannot fail.
		_, _ = st.zw.Write(raw)
		_ = st.zw.Flush()
		parts[i] = bytes.Clone(st.out.Bytes())
	})
	band := zlibBand{parts: parts, sum: 1}
	for i := range n {
		band.sum = adler32Combine(band.sum, sums[i], lens[i])
		band.size += lens[i]
	}
	return band
}

// zlibJoin returns the zlib stream of bands in parts, in order: its header,
// the deflate data of each strip, and an empty last block with the checksum.
func zlibJoin(bands []zlibBand) [][]byte {
	// CMF 0x78: deflate with a 32K window; FLG 0x9c: the default level, and
	// the check bits that make the pair a multiple of 31.
	out := [][]byte{{0x78, 0x9c}}
	sum := uint32(1)
	for _, b := range bands {
		out = append(out, b.parts...)
		sum = adler32Combine(sum, b.sum, b.size)
	}
	return append(out, binary.BigEndian.AppendUint32([]byte{0x03, 0x00}, sum))
}

// stripState is what deflating a strip needs, kept for the next strip: a
// deflate writer holds over a megabyte of tables.
type stripState struct {
	raw []byte
	out bytes.Buffer
	zw  *flate.Writer
}

var stripPool = sync.Pool{New: func() any {
	zw, _ := flate.NewWriter(nil, deflateLevel) // the level is valid
	return &stripState{zw: zw}
}}

// adler32Combine is the Adler-32 checksum of the bytes of a followed by the
// n bytes of b, from the checksums of each (zlib's adler32_combine).
func adler32Combine(a, b uint32, n int) uint32 {
	const base = 65521
	rem := uint32(n % base) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
	s1 := a & 0xffff
	s2 := rem * s1 % base
	s1 += (b & 0xffff) + base - 1
	s2 += (a >> 16) + (b >> 16) + base - rem
	if s1 >= base {
		s1 -= base
	}
	if s1 >= base {
		s1 -= base
	}
	if s2 >= 2*base {
		s2 -= 2 * base
	}
	if s2 >= base {
		s2 -= base
	}
	return s2<<16 | s1
}

// parallelFor calls fn for 0 to n-1, on as many cores as there are.
func parallelFor(n int, fn func(i int)) {
	var g errgroup.Group
	g.SetLimit(runtime.GOMAXPROCS(0))
	for i := range n {
		g.Go(func() error {
			fn(i)
			return nil
		})
	}
	_ = g.Wait() // fn returns no error
}

// opaque reports whether every pixel of img is opaque, looking on every core.
func opaque(img *image.RGBA) bool {
	b := img.Bounds()
	const band = 256
	n := (b.Dy() + band - 1) / band
	var seeThrough atomic.Bool
	parallelFor(n, func(i int) {
		if !seeThrough.Load() && !opaqueRows(img, b.Min.Y+i*band, min(b.Min.Y+(i+1)*band, b.Max.Y)) {
			seeThrough.Store(true)
		}
	})
	return !seeThrough.Load()
}

// opaqueRows reports whether every pixel of rows y0 to y1-1 of img is opaque.
func opaqueRows(img *image.RGBA, y0, y1 int) bool {
	for y := y0; y < y1; y++ {
		if !opaqueRow(img.Pix[img.PixOffset(img.Rect.Min.X, y):img.PixOffset(img.Rect.Max.X, y)]) {
			return false
		}
	}
	return true
}

func opaqueRow(row []byte) bool {
	const alphas = 0xff000000_ff000000
	all := uint64(alphas)
	for ; len(row) >= 8; row = row[8:] {
		all &= binary.LittleEndian.Uint64(row)
	}
	return all == alphas && (len(row) < 4 || row[3] == 0xff)
}

// PNG writes img as an 8-bit truecolour PNG, with alpha unless every
// pixel is opaque, as png.Encode does, decoding to the same pixels.
func PNG(w io.Writer, img *image.RGBA) error {
	return EncodeWhole(w, img, NewPNGEncoder(img.Bounds().Dx(), img.Bounds().Dy(), 1))
}

type pngEncoder struct {
	width, height int
	bands         []zlibBand
	// alpha says a band had a pixel that is not opaque. A band is encoded
	// without alpha while none did, and kept in opaque to be encoded again
	// with it should a later one.
	alpha  atomic.Bool
	opaque []*image.RGBA
}

// NewPNGEncoder is the encoder of a PNG width by height pixels, handed over in
// bands.
func NewPNGEncoder(width, height, bands int) BandEncoder {
	return &pngEncoder{width: width, height: height, bands: make([]zlibBand, bands), opaque: make([]*image.RGBA, bands)}
}

func (e *pngEncoder) Unit() int { return 1 }

func (e *pngEncoder) Add(i int, band *image.RGBA) error {
	if !e.alpha.Load() && !opaque(band) {
		e.alpha.Store(true)
	}
	if e.alpha.Load() {
		e.bands[i] = pngBand(band, 4)
		return nil
	}
	e.opaque[i] = band
	e.bands[i] = pngBand(band, 3)
	return nil
}

func (e *pngEncoder) Finish(w io.Writer) error {
	if e.width <= 0 || e.height <= 0 {
		return errors.New("nothing to export")
	}
	colorType := byte(2)
	if e.alpha.Load() {
		colorType = 6
		for i, band := range e.opaque {
			if band != nil {
				e.bands[i] = pngBand(band, 4)
			}
		}
	}
	return writePNGChunks(w, e.width, e.height, colorType, zlibJoin(e.bands))
}

// pngBand filters and deflates the rows of img, with bpp bytes a pixel: 3 for
// an opaque picture, and 4 with alpha. Its first row does not refer to the one
// above, which is another band's.
func pngBand(img *image.RGBA, bpp int) zlibBand {
	b := img.Bounds()
	width := b.Dx()
	rowBytes := 1 + width*bpp
	pixels := func(y int) []byte {
		return img.Pix[img.PixOffset(b.Min.X, b.Min.Y+y):img.PixOffset(b.Max.X, b.Min.Y+y)]
	}
	return zlibStrips(b.Dy(), rowBytes, func(y0, y1 int, buf []byte) []byte {
		prev, cur := make([]byte, width*bpp), make([]byte, width*bpp)
		var filtered [5][]byte
		for i := range filtered {
			filtered[i] = make([]byte, width*bpp)
		}
		if y0 > 0 {
			unpackPNGRow(pixels(y0-1), prev, bpp)
		}
		repeat := make([]byte, rowBytes) // a filtered row equal to the one above
		repeated := false
		for y := y0; y < y1; y++ {
			if y > y0 && bytes.Equal(pixels(y), pixels(y-1)) {
				if !repeated {
					repeat[0] = byte(filterRow(prev, prev, bpp, &filtered)) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
					repeated = true
				}
				buf = append(buf, repeat...)
				continue
			}
			repeated = false
			unpackPNGRow(pixels(y), cur, bpp)
			f := 0
			if y > 0 {
				f = filterRow(cur, prev, bpp, &filtered)
			}
			buf = append(buf, byte(f))
			if f == 0 {
				buf = append(buf, cur...)
			} else {
				buf = append(buf, filtered[f]...)
			}
			prev, cur = cur, prev
		}
		return buf
	})
}

// unpackPNGRow writes the premultiplied pixels of src as a PNG holds them, in
// bpp bytes each.
func unpackPNGRow(src, dst []byte, bpp int) {
	if bpp == 3 {
		// Four bytes at a time, each write covering the spare byte of the
		// one before, but for the last pixel.
		for ; len(src) > 4 && len(dst) > 4; src, dst = src[4:], dst[3:] {
			binary.LittleEndian.PutUint32(dst, binary.LittleEndian.Uint32(src))
		}
		copy(dst, src[:3])
		return
	}
	for i := 0; i < len(src); i += 4 {
		s, d := src[i:i+4:i+4], dst[i:i+4:i+4]
		switch s[3] {
		case 0:
			d[0], d[1], d[2], d[3] = 0, 0, 0, 0
		case 0xff:
			copy(d, s)
		default:
			// Unpremultiplied as color.NRGBAModel does.
			const m = 0x101 * 0xffff
			a := uint32(s[3]) * 0x101
			d[0] = uint8((uint32(s[0]) * m / a) >> 8) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
			d[1] = uint8((uint32(s[1]) * m / a) >> 8) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
			d[2] = uint8((uint32(s[2]) * m / a) >> 8) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
			d[3] = s[3]
		}
	}
}

// filterRow applies to cur, whose row above is prev, the PNG filter whose
// output has the least sum of absolute values (libpng's heuristic), and
// returns its type. Of filters with equal sums the first of none, up, Paeth,
// sub and average wins. Filters 1 to 4 write into out; filter 0 is cur
// itself. Only the winner's output is sure to be whole.
func filterRow(cur, prev []byte, bpp int, out *[5][]byte) int {
	best, bestSum := 0, sumAbs(cur)
	if bestSum == 0 {
		return 0
	}
	// Up: a row like the one above, as most of a flat design is, costs
	// nothing and nothing beats it.
	if sum := filterUp(out[2], cur, prev, bestSum); sum < bestSum {
		best, bestSum = 2, sum
		if sum == 0 {
			return 2
		}
	}
	// Paeth is by far the slowest, so the others set its limit first; it
	// wins a tie with them.
	limit := bestSum
	if sum := filterSub(out[1], cur, bpp, bestSum); sum < bestSum {
		best, bestSum = 1, sum
		limit = sum + 1
	}
	if sum := filterAverage(out[3], cur, prev, bpp, bestSum); sum < bestSum {
		best = 3
		limit = sum + 1
	}
	if filterPaeth(out[4], cur, prev, bpp, limit) < limit {
		best = 4
	}
	return best
}

// The filters below work on eight bytes in one uint64, a lane each.
const (
	laneLow  = 0x0101010101010101 // the lowest bit of every lane
	laneHigh = 0x8080808080808080 // the highest
	lanePair = 0x00ff00ff00ff00ff // every other lane
)

// subLanes is x-y in every lane.
func subLanes(x, y uint64) uint64 {
	return ((x | laneHigh) - (y &^ laneHigh)) ^ ((x ^ ^y) & laneHigh)
}

// absSum is the sum over the lanes of d of their size as signed bytes.
func absSum(d uint64) int {
	negative := d >> 7 & laneLow
	abs := (d ^ negative*0xff) + negative
	pairs := abs&lanePair + abs>>8&lanePair
	return int(pairs * 0x0001000100010001 >> 48)
}

// abs8 is the size of the filtered byte d read as a signed difference.
func abs8(d uint8) int {
	x := int(int8(d)) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
	return max(x, -x)
}

func sumAbs(row []byte) int {
	sum := 0
	for ; len(row) >= 8; row = row[8:] {
		sum += absSum(binary.LittleEndian.Uint64(row))
	}
	for _, v := range row {
		sum += abs8(v)
	}
	return sum
}

// The filters write the filtered cur into out and return its sum, or stop once
// the sum reaches limit.

func filterUp(out, cur, prev []byte, limit int) int {
	sum := 0
	for ; sum < limit && len(cur) >= 8 && len(prev) >= 8 && len(out) >= 8; out, cur, prev = out[8:], cur[8:], prev[8:] {
		d := subLanes(binary.LittleEndian.Uint64(cur), binary.LittleEndian.Uint64(prev))
		binary.LittleEndian.PutUint64(out, d)
		sum += absSum(d)
	}
	if sum >= limit {
		return sum
	}
	for i, v := range cur {
		out[i] = v - prev[i]
		sum += abs8(out[i])
	}
	return sum
}

func filterSub(out, cur []byte, bpp, limit int) int {
	copy(out, cur[:bpp])
	sum := sumAbs(cur[:bpp])
	return sum + filterUp(out[bpp:], cur[bpp:], cur, limit-sum)
}

func filterAverage(out, cur, prev []byte, bpp, limit int) int {
	sum := 0
	for i := range bpp {
		out[i] = cur[i] - prev[i]/2
		sum += abs8(out[i])
	}
	left, cur, up, out := cur, cur[bpp:], prev[bpp:], out[bpp:]
	for ; sum < limit && len(cur) >= 8 && len(left) >= 8 && len(up) >= 8 && len(out) >= 8; left, cur, up, out = left[8:], cur[8:], up[8:], out[8:] {
		a, b := binary.LittleEndian.Uint64(left), binary.LittleEndian.Uint64(up)
		d := subLanes(binary.LittleEndian.Uint64(cur), a&b+(a^b)>>1&^laneHigh)
		binary.LittleEndian.PutUint64(out, d)
		sum += absSum(d)
	}
	if sum >= limit {
		return sum
	}
	for i, v := range cur {
		out[i] = v - uint8((int(left[i])+int(up[i]))/2) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
		sum += abs8(out[i])
	}
	return sum
}

func filterPaeth(out, cur, prev []byte, bpp, limit int) int {
	sum := 0
	for i := range bpp {
		out[i] = cur[i] - prev[i]
		sum += abs8(out[i])
	}
	n := len(cur)
	prev, out = prev[:n], out[:n]
	i := bpp
	for ; i+8 <= n && sum < limit; i += 8 {
		a := binary.LittleEndian.Uint64(cur[i-bpp:])
		b := binary.LittleEndian.Uint64(prev[i:])
		c := binary.LittleEndian.Uint64(prev[i-bpp:])
		// Where the row above does not change the predictor is the left
		// pixel, and where the left column does not, the one above.
		if b == c || a == c {
			d := subLanes(binary.LittleEndian.Uint64(cur[i:]), a^b^c)
			binary.LittleEndian.PutUint64(out[i:], d)
			sum += absSum(d)
			continue
		}
		predicted := paethLanes(a&lanePair, b&lanePair, c&lanePair) |
			paethLanes(a>>8&lanePair, b>>8&lanePair, c>>8&lanePair)<<8
		d := subLanes(binary.LittleEndian.Uint64(cur[i:]), predicted)
		binary.LittleEndian.PutUint64(out[i:], d)
		sum += absSum(d)
	}
	for ; i < n && sum < limit; i++ {
		out[i] = cur[i] - paeth(cur[i-bpp], prev[i], prev[i-bpp])
		sum += abs8(out[i])
	}
	return sum
}

// paethLanes is paeth of four values, each in the low byte of a 16-bit lane.
func paethLanes(a, b, c uint64) uint64 {
	const one, sign = 0x0001000100010001, 0x8000800080008000
	// The size of x-y in every lane, both under 0x8000.
	distance := func(x, y uint64) uint64 {
		d := (x | sign) - y
		negative := ^d >> 15 & one
		return (d ^ sign ^ negative*0xffff) + negative
	}
	// All ones in the lanes where x <= y.
	atMost := func(x, y uint64) uint64 { return ((y | sign) - x) >> 15 & one * 0xffff }
	pa, pb, pc := distance(b, c), distance(a, c), distance(a+b, 2*c)
	left := atMost(pa, pb) & atMost(pa, pc)
	up := atMost(pb, pc) &^ left
	return a&left | b&up | c&^(left|up)
}

// paeth is the PNG Paeth predictor of a pixel from the one to its left (a),
// above (b) and above left (c), in its cheaper equivalent form.
func paeth(a, b, c uint8) uint8 {
	pa := int(b) - int(c)
	pb := int(a) - int(c)
	pc := absInt(pa + pb)
	pa, pb = absInt(pa), absInt(pb)
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}

func absInt(x int) int {
	m := x >> 63
	return (x ^ m) - m
}

// writePNGChunks writes a PNG of the zlib stream parts, an IDAT chunk each.
func writePNGChunks(w io.Writer, width, height int, colorType byte, parts [][]byte) error {
	var out bytes.Buffer
	size := 8 + 25 + 12
	for _, p := range parts {
		size += 12 + len(p)
	}
	out.Grow(size)
	out.WriteString("\x89PNG\r\n\x1a\n")
	chunk := func(kind string, data []byte) {
		var head [8]byte
		binary.BigEndian.PutUint32(head[:4], uint32(len(data))) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
		copy(head[4:], kind)
		out.Write(head[:])
		out.Write(data)
		crc := crc32.Update(crc32.ChecksumIEEE(head[4:]), crc32.IEEETable, data)
		out.Write(binary.BigEndian.AppendUint32(nil, crc))
	}
	var ihdr [13]byte
	binary.BigEndian.PutUint32(ihdr[0:], uint32(width))  //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
	binary.BigEndian.PutUint32(ihdr[4:], uint32(height)) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
	ihdr[8], ihdr[9] = 8, colorType                      // 8 bits a sample; compression, filter and interlace 0
	chunk("IHDR", ihdr[:])
	for _, p := range parts {
		if len(p) > 0 {
			chunk("IDAT", p)
		}
	}
	chunk("IEND", nil)
	if _, err := w.Write(out.Bytes()); err != nil {
		return fmt.Errorf("write png: %w", err)
	}
	return nil
}

// whiteRGB appends row y of img flattened over opaque white as RGB, as
// onWhite and dropping alpha do.
func whiteRGB(img *image.RGBA, y int, dst []byte) []byte {
	b := img.Bounds()
	src := img.Pix[img.PixOffset(b.Min.X, y):img.PixOffset(b.Max.X, y)]
	for i := 0; i < len(src); i += 4 {
		s := src[i : i+4 : i+4]
		if s[3] == 0xff {
			dst = append(dst, s[0], s[1], s[2])
			continue
		}
		dst = append(dst, overWhite(s[0], s[3]), overWhite(s[1], s[3]), overWhite(s[2], s[3]))
	}
	return dst
}

// overWhite is a premultiplied channel c of alpha a drawn over white, as
// draw.Over draws it.
func overWhite(c, a byte) byte {
	const m = 1<<16 - 1
	k := (m - uint32(a)*0x101) * 0x101
	return uint8((0xff*k/m + uint32(c)*0x101) >> 8) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
}

// OnWhite is onWhite on every core.
func OnWhite(img *image.RGBA) *image.RGBA {
	b := img.Bounds()
	dst := image.NewRGBA(b)
	const band = 64
	n := (b.Dy() + band - 1) / band
	parallelFor(n, func(i int) {
		for y := b.Min.Y + i*band; y < min(b.Min.Y+(i+1)*band, b.Max.Y); y++ {
			whiteRGBA(img.Pix[img.PixOffset(b.Min.X, y):img.PixOffset(b.Max.X, y)], dst.Pix[dst.PixOffset(b.Min.X, y):dst.PixOffset(b.Max.X, y)])
		}
	})
	return dst
}

// jpegTile is how many MCUs, blocks of 16 by 16 pixels, are encoded at a time.
// Shorter tiles repeat more often, but each costs a marker: these make a file
// up to 3% larger.
const jpegTile = 4

// encodeJPEG writes img flattened on white as a baseline JPEG that decodes to
// the same pixels as jpeg.Encode of onWhite(img). Every jpegTile MCUs are a
// restart interval, encoded as a picture of their own and joined into one
// scan: the encoder's quantisation and Huffman tables are fixed, so every
// tile's match, and a restart resets the DC prediction as encoding a tile
// alone starts it. That lets tiles be encoded on every core, and tiles that
// look the same, which is most of a design, be encoded once.
func encodeJPEG(w io.Writer, img *image.RGBA, quality int) error {
	return EncodeWhole(w, img, NewJPEGEncoder(img.Bounds().Dx(), img.Bounds().Dy(), quality, 1))
}

type jpegEncoder struct {
	width, height int
	opts          *jpeg.Options
	mcusPerRow    int
	rows          int // the fewest pixel rows that whole tiles fill
	seeds         [2]maphash.Seed
	scans         sync.Map // hash of a tile's pixels by both seeds to its scan
	bands         [][][]byte
}

// NewJPEGEncoder is the encoder of a JPEG width by height pixels at quality,
// handed over in bands, flattened on white.
func NewJPEGEncoder(width, height, quality, bands int) BandEncoder {
	mcusPerRow := max(1, (width+15)/16)
	mcuRows := 1
	for mcuRows*mcusPerRow%jpegTile != 0 {
		mcuRows++
	}
	return &jpegEncoder{
		width: width, height: height, opts: &jpeg.Options{Quality: quality},
		mcusPerRow: mcusPerRow, rows: 16 * mcuRows, bands: make([][][]byte, bands),
		seeds: [2]maphash.Seed{maphash.MakeSeed(), maphash.MakeSeed()},
	}
}

func (e *jpegEncoder) Unit() int { return e.rows }

func (e *jpegEncoder) Add(i int, img *image.RGBA) error {
	b := img.Bounds()
	// Every band but the last is as high as the first.
	top := i * b.Dy()
	if i == len(e.bands)-1 {
		top = e.height - b.Dy()
	}
	first := top / 16 * e.mcusPerRow / jpegTile
	mcus := (b.Dy() + 15) / 16 * e.mcusPerRow
	tiles := (mcus + jpegTile - 1) / jpegTile
	const perPart = 256
	parts := make([][]byte, (tiles+perPart-1)/perPart)
	errs := make([]error, len(parts))
	parallelFor(len(parts), func(p int) {
		t := jpegTiler{jpegEncoder: e, img: img, pixels: image.NewRGBA(image.Rect(0, 0, 16*jpegTile, 16))}
		var out []byte
		for tile := p * perPart; tile < min((p+1)*perPart, tiles); tile++ {
			if n := first + tile; n > 0 {
				out = append(out, 0xff, 0xd0+byte((n-1)%8)) // RSTn
			}
			scan, err := t.scan(tile*jpegTile, min(jpegTile, mcus-tile*jpegTile))
			if err != nil {
				errs[p] = err
				return
			}
			out = append(out, scan...)
		}
		parts[p] = out
	})
	e.bands[i] = parts
	return errors.Join(errs...)
}

// jpegTiler encodes tiles of img one after another.
type jpegTiler struct {
	*jpegEncoder
	img    *image.RGBA
	pixels *image.RGBA
	buf    bytes.Buffer
	w      bufio.Writer
}

// scan is the entropy-coded data of the n MCUs from first on.
func (t *jpegTiler) scan(first, n int) ([]byte, error) {
	t.load(first, n)
	tile := t.pixels.SubImage(image.Rect(0, 0, 16*n, 16))
	key := [2]uint64{maphash.Bytes(t.seeds[0], t.pixels.Pix), maphash.Bytes(t.seeds[1], t.pixels.Pix)}
	if n == jpegTile {
		if scan, ok := t.scans.Load(key); ok {
			return scan.([]byte), nil
		}
	}
	t.buf.Reset()
	t.w.Reset(&t.buf)
	if err := jpeg.Encode(&t.w, tile, t.opts); err != nil {
		return nil, fmt.Errorf("encode JPEG: %w", err)
	}
	_, _, scan, err := jpegScan(t.buf.Bytes())
	if err != nil {
		return nil, err
	}
	scan = bytes.Clone(scan)
	if n == jpegTile {
		t.scans.Store(key, scan)
	}
	return scan, nil
}

// load puts the n MCUs from first on side by side in t.pixels, flattened on
// white. Past the picture's edges its last column and row repeat, as
// image/jpeg fills them.
func (t *jpegTiler) load(first, n int) {
	height := t.img.Rect.Dy()
	for m := range n {
		x0, y0 := (first+m)%t.mcusPerRow*16, (first+m)/t.mcusPerRow*16
		w := min(16, t.width-x0)
		for y := range 16 {
			src := t.img.Pix[min(y0+y, height-1)*t.img.Stride+4*x0:][:4*w]
			dst := t.pixels.Pix[y*t.pixels.Stride+64*m:][:64]
			if opaqueRow(src) {
				copy(dst, src)
			} else {
				whiteRGBA(src, dst)
			}
			for x := 4 * w; x < 64; x++ {
				dst[x] = dst[x-4]
			}
		}
	}
}

func (e *jpegEncoder) Finish(w io.Writer) error {
	var one bytes.Buffer
	if err := jpeg.Encode(&one, image.NewRGBA(image.Rect(0, 0, 1, 1)), e.opts); err != nil {
		return fmt.Errorf("encode JPEG: %w", err)
	}
	head, sos, _, err := jpegScan(one.Bytes())
	if err != nil {
		return err
	}
	if err := setJPEGSize(head, e.width, e.height); err != nil {
		return err
	}
	parts := [][]byte{head, {0xff, 0xdd, 0, 4, 0, jpegTile}, sos} // DRI
	for _, band := range e.bands {
		parts = append(parts, band...)
	}
	parts = append(parts, []byte{0xff, 0xd9}) // EOI
	for _, part := range parts {
		if _, err := w.Write(part); err != nil {
			return fmt.Errorf("write jpeg: %w", err)
		}
	}
	return nil
}

// jpegScan splits a JPEG that image/jpeg wrote into what comes before its
// scan, the scan's SOS segment and the scan's entropy-coded data.
func jpegScan(data []byte) (head, sos, scan []byte, err error) {
	for p := 2; p+4 <= len(data) && data[p] == 0xff; {
		size := 2 + (int(data[p+2])<<8 | int(data[p+3]))
		if data[p+1] == 0xda {
			end := p + size
			if end+2 > len(data) || data[len(data)-2] != 0xff || data[len(data)-1] != 0xd9 {
				break
			}
			return data[:p], data[p:end], data[end : len(data)-2], nil
		}
		p += size
	}
	return nil, nil, nil, errors.New("unexpected JPEG layout")
}

// setJPEGSize sets the picture's size in the SOF0 segment of head.
func setJPEGSize(head []byte, width, height int) error {
	if width > math.MaxUint16 || height > math.MaxUint16 {
		return errors.New("picture is too large for JPEG")
	}
	for p := 2; p+9 <= len(head) && head[p] == 0xff; {
		if head[p+1] == 0xc0 {
			head[p+5], head[p+6], head[p+7], head[p+8] = byte(height>>8), byte(height), byte(width>>8), byte(width) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
			return nil
		}
		p += 2 + (int(head[p+2])<<8 | int(head[p+3]))
	}
	return errors.New("JPEG has no SOF0 segment")
}

// whiteRGBA writes the pixels src flattened over opaque white into dst.
func whiteRGBA(src, dst []byte) {
	for x := 0; x < len(src); x += 4 {
		s, d := src[x:x+4:x+4], dst[x:x+4:x+4]
		if s[3] == 0xff {
			copy(d, s)
			continue
		}
		d[0], d[1], d[2], d[3] = overWhite(s[0], s[3]), overWhite(s[1], s[3]), overWhite(s[2], s[3]), 0xff
	}
}
