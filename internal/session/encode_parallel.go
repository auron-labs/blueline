package session

// encode_parallel.go: PNG and PDF image streams compressed on every core.
// An export of a large design is a picture of hundreds of megapixels, and
// image/png filters and deflates it on one core, which takes several times
// longer than painting it. Here the rows are cut into strips that are
// filtered and deflated at once, then joined into one zlib stream: each
// strip but the last ends on a byte boundary with a sync flush, so the
// deflate data simply follows on, and the Adler-32 checksums of the strips
// combine into the stream's. The picture decodes to the same pixels; the
// file is a little larger, as no match reaches back across strips.

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/adler32"
	"hash/crc32"
	"image"
	"image/jpeg"
	"io"
	"runtime"
	"sync"
	"sync/atomic"
)

// stripBytes is about how many bytes of rows a strip deflates: enough that
// a strip compresses as well as a whole picture does, small enough that
// several strips keep every core busy.
const stripBytes = 1 << 20

// zlibStrips deflates rows rows of rowBytes bytes each into one zlib
// stream, in strips that strip(y0, y1, buf) fills on several cores: it
// appends the bytes of rows y0 to y1-1 to buf and returns it. It returns the
// stream in parts, in order: its header, the deflate data of each strip and
// its checksum.
func zlibStrips(rows, rowBytes int, strip func(y0, y1 int, buf []byte) []byte) [][]byte {
	per := max(1, stripBytes/max(rowBytes, 1))
	n := max(1, (rows+per-1)/per)
	parts := make([][]byte, n)
	sums := make([]uint32, n)
	lens := make([]int, n)
	parallelFor(n, func(i int) {
		y0, y1 := min(i*per, rows), min((i+1)*per, rows)
		st := stripPool.Get().(*stripState)
		defer stripPool.Put(st)
		raw := st.raw[:0]
		if y1 > y0 {
			raw = strip(y0, y1, raw)
		}
		st.raw = raw
		sums[i], lens[i] = adler32.Checksum(raw), len(raw)
		st.out.Reset()
		st.zw.Reset(&st.out)
		// Deflating into a bytes.Buffer cannot fail.
		_, _ = st.zw.Write(raw)
		if i == n-1 {
			_ = st.zw.Close()
		} else {
			_ = st.zw.Flush()
		}
		parts[i] = bytes.Clone(st.out.Bytes())
	})
	sum := sums[0]
	for i := 1; i < n; i++ {
		sum = adler32Combine(sum, sums[i], lens[i])
	}
	// CMF 0x78: deflate with a 32K window; FLG 0x9c: the default level, and
	// the check bits that make the pair a multiple of 31.
	out := make([][]byte, 0, n+2)
	out = append(out, []byte{0x78, 0x9c})
	out = append(out, parts...)
	return append(out, binary.BigEndian.AppendUint32(nil, sum))
}

// stripState is what deflating a strip needs, kept for the next strip: a
// deflate writer holds over a megabyte of tables.
type stripState struct {
	raw []byte
	out bytes.Buffer
	zw  *flate.Writer
}

var stripPool = sync.Pool{New: func() any {
	zw, _ := flate.NewWriter(nil, flate.DefaultCompression) // the level is valid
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
	workers := min(n, runtime.GOMAXPROCS(0))
	if workers <= 1 {
		for i := range n {
			fn(i)
		}
		return
	}
	var next sync.Mutex
	i := 0
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for {
				next.Lock()
				j := i
				i++
				next.Unlock()
				if j >= n {
					return
				}
				fn(j)
			}
		})
	}
	wg.Wait()
}

// opaque reports whether every pixel of img is opaque, looking on every core.
func opaque(img *image.RGBA) bool {
	b := img.Bounds()
	const band = 256
	n := (b.Dy() + band - 1) / band
	seeThrough := make([]bool, n)
	parallelFor(n, func(i int) {
		for y := b.Min.Y + i*band; y < min(b.Min.Y+(i+1)*band, b.Max.Y); y++ {
			row := img.Pix[img.PixOffset(b.Min.X, y):img.PixOffset(b.Max.X, y)]
			for x := 3; x < len(row); x += 4 {
				if row[x] != 0xff {
					seeThrough[i] = true
					return
				}
			}
		}
	})
	for _, c := range seeThrough {
		if c {
			return false
		}
	}
	return true
}

// encodePNG writes img as an 8-bit truecolour PNG, with alpha unless every
// pixel is opaque, as png.Encode does, decoding to the same pixels.
func encodePNG(w io.Writer, img *image.RGBA) error {
	b := img.Bounds()
	width, height := b.Dx(), b.Dy()
	if width <= 0 || height <= 0 {
		return errors.New("nothing to export")
	}
	bpp, colorType := 4, byte(6)
	if opaque(img) {
		bpp, colorType = 3, 2
	}
	rowBytes := 1 + width*bpp
	// unpacked writes the pixels of row y as the PNG holds them.
	unpacked := func(y int, dst []byte) {
		src := img.Pix[img.PixOffset(b.Min.X, y):img.PixOffset(b.Max.X, y)]
		if bpp == 3 {
			for i, j := 0, 0; i < len(src); i, j = i+4, j+3 {
				dst[j], dst[j+1], dst[j+2] = src[i], src[i+1], src[i+2]
			}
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
	parts := zlibStrips(height, rowBytes, func(y0, y1 int, buf []byte) []byte {
		prev, cur := make([]byte, width*bpp), make([]byte, width*bpp)
		var filtered [5][]byte
		for i := range filtered {
			filtered[i] = make([]byte, width*bpp)
		}
		if y0 > 0 {
			unpacked(b.Min.Y+y0-1, prev)
		}
		for y := y0; y < y1; y++ {
			unpacked(b.Min.Y+y, cur)
			f := filterRow(cur, prev, bpp, &filtered)
			buf = append(buf, byte(f)) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
			if f == 0 {
				buf = append(buf, cur...)
			} else {
				buf = append(buf, filtered[f]...)
			}
			prev, cur = cur, prev
		}
		return buf
	})
	return writePNGChunks(w, width, height, colorType, parts)
}

// filterRow applies to cur, whose row above is prev, the PNG filter whose
// output has the least sum of absolute values (libpng's heuristic), and
// returns its type. Filters 1 to 4 write into out; filter 0 is cur itself.
// A filter stops as soon as it cannot win, so only the winner's output is
// whole.
func filterRow(cur, prev []byte, bpp int, out *[5][]byte) int {
	n := len(cur)
	prev = prev[:n]
	best, bestSum := 0, 0
	for _, v := range cur {
		bestSum += abs8(v)
	}
	if bestSum == 0 {
		return 0
	}
	// Up: a row like the one above, as most of a flat design is, costs
	// nothing and nothing beats it.
	up, sum := out[2][:n], 0
	for i := range n {
		d := cur[i] - prev[i]
		up[i] = d
		if sum += abs8(d); sum >= bestSum {
			break
		}
	}
	if sum < bestSum {
		best, bestSum = 2, sum
		if sum == 0 {
			return 2
		}
	}
	// Paeth.
	pa, sum := out[4][:n], 0
	for i := range bpp {
		pa[i] = cur[i] - prev[i]
		sum += abs8(pa[i])
	}
	for i := bpp; i < n && sum < bestSum; i++ {
		pa[i] = cur[i] - paeth(cur[i-bpp], prev[i], prev[i-bpp])
		sum += abs8(pa[i])
	}
	if sum < bestSum {
		best, bestSum = 4, sum
	}
	// Sub.
	sub, sum := out[1][:n], 0
	for i := range bpp {
		sub[i] = cur[i]
		sum += abs8(cur[i])
	}
	for i := bpp; i < n && sum < bestSum; i++ {
		sub[i] = cur[i] - cur[i-bpp]
		sum += abs8(sub[i])
	}
	if sum < bestSum {
		best, bestSum = 1, sum
	}
	// Average.
	avg, sum := out[3][:n], 0
	for i := range bpp {
		avg[i] = cur[i] - prev[i]/2
		sum += abs8(avg[i])
	}
	for i := bpp; i < n && sum < bestSum; i++ {
		avg[i] = cur[i] - uint8((int(cur[i-bpp])+int(prev[i]))/2) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
		sum += abs8(avg[i])
	}
	if sum < bestSum {
		best = 3
	}
	return best
}

// abs8 is the size of the filtered byte d read as a signed difference.
func abs8(d uint8) int {
	x := int(int8(d)) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
	m := x >> 63
	return (x ^ m) - m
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

// onWhiteParallel is onWhite on every core.
func onWhiteParallel(img *image.RGBA) *image.RGBA {
	b := img.Bounds()
	dst := image.NewRGBA(b)
	const band = 64
	n := (b.Dy() + band - 1) / band
	parallelFor(n, func(i int) {
		for y := b.Min.Y + i*band; y < min(b.Min.Y+(i+1)*band, b.Max.Y); y++ {
			whiteRGBA(img, y, dst.Pix[dst.PixOffset(b.Min.X, y):dst.PixOffset(b.Max.X, y)])
		}
	})
	return dst
}

// encodeJPEG writes img flattened on white as a baseline JPEG, as
// jpeg.Encode of onWhite(img) does, decoding to the same pixels. Strips of
// whole 16-row MCU rows are flattened and encoded on every core, then joined
// as the restart intervals of one scan: the encoder's quantisation and
// Huffman tables are fixed, so every strip's match, and a restart resets the
// DC prediction as encoding a strip alone starts it.
func encodeJPEG(w io.Writer, img *image.RGBA, quality int) error {
	opts := &jpeg.Options{Quality: quality}
	b := img.Bounds()
	width, height := b.Dx(), b.Dy()
	mcusPerRow := (width + 15) / 16
	// About a megapixel a strip; a restart interval counts 65535 MCUs at most.
	mcuRows := min(max(1, (1<<20)/max(16*width, 1)), 65535/max(mcusPerRow, 1))
	rows := 16 * mcuRows
	n := (height + rows - 1) / rows
	if n < 2 || mcuRows < 1 {
		if err := jpeg.Encode(w, onWhiteParallel(img), opts); err != nil {
			return fmt.Errorf("encode JPEG: %w", err)
		}
		return nil
	}
	parts := make([][]byte, n)
	errs := make([]error, n)
	parallelFor(n, func(i int) {
		y0 := b.Min.Y + i*rows
		y1 := min(y0+rows, b.Max.Y)
		strip := image.NewRGBA(image.Rect(0, 0, width, y1-y0))
		for y := y0; y < y1; y++ {
			whiteRGBA(img, y, strip.Pix[(y-y0)*strip.Stride:][:4*width])
		}
		var buf bytes.Buffer
		errs[i] = jpeg.Encode(&buf, strip, opts)
		parts[i] = buf.Bytes()
	})
	if err := errors.Join(errs...); err != nil {
		return err
	}
	var out bytes.Buffer
	for i, part := range parts {
		head, sos, scan, err := jpegScan(part)
		if err != nil {
			return err
		}
		if i == 0 {
			head = bytes.Clone(head)
			if err := setJPEGHeight(head, height); err != nil {
				return err
			}
			interval := mcuRows * mcusPerRow
			out.Write(head)
			out.Write([]byte{0xff, 0xdd, 0, 4, byte(interval >> 8), byte(interval)}) //nolint:gosec // G115: DRI restart interval is a 16-bit value split across two bytes
			out.Write(sos)
		} else {
			out.Write([]byte{0xff, 0xd0 + byte((i-1)%8)}) // RSTn
		}
		out.Write(scan)
	}
	out.Write([]byte{0xff, 0xd9}) // EOI
	if _, err := w.Write(out.Bytes()); err != nil {
		return fmt.Errorf("write jpeg: %w", err)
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

// setJPEGHeight sets the image height in the SOF0 segment of head.
func setJPEGHeight(head []byte, height int) error {
	for p := 2; p+7 <= len(head) && head[p] == 0xff; {
		if head[p+1] == 0xc0 {
			head[p+5], head[p+6] = byte(height>>8), byte(height) //nolint:gosec // G115: encoder byte/pixel conversions are bounded by image format limits
			return nil
		}
		p += 2 + (int(head[p+2])<<8 | int(head[p+3]))
	}
	return errors.New("JPEG has no SOF0 segment")
}

// whiteRGBA writes row y of img flattened over opaque white into dst.
func whiteRGBA(img *image.RGBA, y int, dst []byte) {
	b := img.Bounds()
	src := img.Pix[img.PixOffset(b.Min.X, y):img.PixOffset(b.Max.X, y)]
	for x := 0; x < len(src); x += 4 {
		s, d := src[x:x+4:x+4], dst[x:x+4:x+4]
		if s[3] == 0xff {
			copy(d, s)
			continue
		}
		d[0], d[1], d[2], d[3] = overWhite(s[0], s[3]), overWhite(s[1], s[3]), overWhite(s[2], s[3]), 0xff
	}
}

// pipeline calls render(i) for i from 0 to n-1 in turn, and encode(i, v)
// for each result in the same order on another goroutine, so that one page
// encodes while the next renders: rendering runs one at a time
// (RenderOffscreen) and leaves cores idle for much of it. At most one
// rendered result waits to be encoded. It stops at the first error.
func pipeline[T any](n int, render func(i int) (T, error), encode func(i int, v T) error) error {
	type job struct {
		i int
		v T
	}
	jobs := make(chan job)
	done := make(chan error, 1)
	var failed atomic.Bool
	go func() {
		var err error
		for j := range jobs {
			if err == nil {
				if err = encode(j.i, j.v); err != nil {
					failed.Store(true)
				}
			}
		}
		done <- err
	}()
	var err error
	for i := 0; i < n && !failed.Load(); i++ {
		var v T
		if v, err = render(i); err != nil {
			break
		}
		jobs <- job{i, v}
	}
	close(jobs)
	if encodeErr := <-done; err == nil {
		err = encodeErr
	}
	return err
}
