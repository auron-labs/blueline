package editor

// render_mesh.go paints mesh gradient fills. The bezier grid is rasterised once
// into a small bitmap, which is kept while the grid and its resolved colours
// are unchanged, and a shader stretches that bitmap over the layer, so any
// shape, size or zoom reuses the same pixels.

import (
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"

	"penpoc/internal/pen"
)

// meshResolution is the side, in pixels, of the bitmap a mesh is rasterised to.
const meshResolution = 256

// maxMeshBitmaps bounds the mesh bitmaps kept; the rest are rebuilt on demand.
const maxMeshBitmaps = 32

var meshPass = shader.MustCompile(`package main

var Alpha float

func Fragment(dst vec4, pos vec2) vec4 {
	size := image0Size()
	p := clamp(pos/rectSize()*size, vec2(0.5), size-vec2(0.5))
	return image0Sample(p) * Alpha
}
`)

// meshFill paints a mesh gradient into the rect, or into path when non-nil.
func (st *drawState) meshFill(p *ui.Painter, r ui.Rect, path *ui.Path, radius float32, m map[string]any, t pen.Theme, opacity float32) {
	spec := pen.ReadMesh(m)
	if !spec.Valid() {
		return
	}
	raw := pen.MeshColors(m, spec)
	colors := make([]ui.Color, len(raw))
	for i, c := range raw {
		colors[i], _ = evalColor(st.d, c, t)
	}
	if v, err := st.d.Eval(m["opacity"], t); err == nil {
		if f, ok := pen.Number(v); ok {
			opacity *= float32(max(0, min(1, f)))
		}
	}
	bmp := st.images.meshBitmap(spec, colors)
	opts := shader.Options{Images: [4]*ui.Bitmap{bmp}, Uniforms: map[string]any{"Alpha": opacity}, Radius: radius}
	if path != nil {
		meshPass.Fill(p, r, opts, func() { p.FillPath(path, ui.RGB(255, 255, 255)) })
		return
	}
	meshPass.Draw(p, r, opts)
}

// meshBitmap returns the rasterised mesh, from the cache when it holds it.
// A nil cache rasterises every time.
func (c *ImageCache) meshBitmap(spec pen.MeshSpec, colors []ui.Color) *ui.Bitmap {
	if c == nil {
		return ui.NewBitmap(rasterizeMesh(spec, colors))
	}
	key := meshKey(spec, colors)
	c.mu.Lock()
	defer c.mu.Unlock()
	if b := c.meshes[key]; b != nil {
		return b
	}
	if len(c.meshes) >= maxMeshBitmaps || c.meshes == nil {
		c.meshes = map[string]*ui.Bitmap{}
	}
	b := ui.NewBitmap(rasterizeMesh(spec, colors))
	c.meshes[key] = b
	return b
}

// meshKey identifies the pixels a mesh rasterises to.
func meshKey(spec pen.MeshSpec, colors []ui.Color) string {
	var b strings.Builder
	num := func(v float64) { b.WriteString(strconv.FormatFloat(v, 'g', -1, 64)); b.WriteByte(',') }
	b.WriteString(strconv.Itoa(spec.Columns) + "x" + strconv.Itoa(spec.Rows) + ":")
	for _, p := range spec.Points {
		num(p.Pos.X)
		num(p.Pos.Y)
		for _, h := range []*pen.Pt{p.Left, p.Right, p.Top, p.Bottom} {
			if h == nil {
				b.WriteString("-,")
				continue
			}
			num(h.X)
			num(h.Y)
		}
	}
	for _, c := range colors {
		b.WriteString(strconv.FormatUint(uint64(c.R)<<24|uint64(c.G)<<16|uint64(c.B)<<8|uint64(c.A), 16) + ",")
	}
	return b.String()
}

// meshVertex is a point of the rasterised mesh with its premultiplied colour.
type meshVertex struct {
	x, y       float64
	r, g, b, a float64
}

// rasterizeMesh draws every patch of the mesh as small triangles whose
// corners carry the bilinearly blended vertex colours.
func rasterizeMesh(spec pen.MeshSpec, colors []ui.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, meshResolution, meshResolution))
	premul := make([][4]float64, len(colors))
	for i, c := range colors {
		a := float64(c.A) / 255
		premul[i] = [4]float64{float64(c.R) / 255 * a, float64(c.G) / 255 * a, float64(c.B) / 255 * a, a}
	}
	steps := max(2, min(24, meshResolution/max(spec.Columns-1, spec.Rows-1)))
	row := make([]meshVertex, steps+1)
	prev := make([]meshVertex, steps+1)
	for cy := 0; cy < spec.Rows-1; cy++ {
		for cx := 0; cx < spec.Columns-1; cx++ {
			cell := spec.Cell(cx, cy)
			corner := cell.Vertices()
			for j := 0; j <= steps; j++ {
				v := float64(j) / float64(steps)
				for i := 0; i <= steps; i++ {
					u := float64(i) / float64(steps)
					pt := cell.At(u, v)
					var c [4]float64
					for k := range c {
						top := premul[corner[0]][k]*(1-u) + premul[corner[1]][k]*u
						bottom := premul[corner[3]][k]*(1-u) + premul[corner[2]][k]*u
						c[k] = top*(1-v) + bottom*v
					}
					row[i] = meshVertex{pt.X * meshResolution, pt.Y * meshResolution, c[0], c[1], c[2], c[3]}
				}
				if j > 0 {
					for i := 0; i < steps; i++ {
						fillTriangle(img, prev[i], prev[i+1], row[i])
						fillTriangle(img, prev[i+1], row[i+1], row[i])
					}
				}
				row, prev = prev, row
			}
		}
	}
	return img
}

// fillTriangle paints the triangle, blending the corner colours, over the
// pixels whose centres it covers. Edges count as covered so that touching
// triangles leave no seam.
func fillTriangle(img *image.RGBA, a, b, c meshVertex) {
	area := (b.x-a.x)*(c.y-a.y) - (c.x-a.x)*(b.y-a.y)
	if math.Abs(area) < 1e-12 {
		return
	}
	x0 := max(0, int(math.Floor(min(a.x, b.x, c.x)-0.5)))
	x1 := min(meshResolution-1, int(math.Ceil(max(a.x, b.x, c.x)-0.5)))
	y0 := max(0, int(math.Floor(min(a.y, b.y, c.y)-0.5)))
	y1 := min(meshResolution-1, int(math.Ceil(max(a.y, b.y, c.y)-0.5)))
	const slack = -1e-6
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			wb := ((px-a.x)*(c.y-a.y) - (c.x-a.x)*(py-a.y)) / area
			wc := ((b.x-a.x)*(py-a.y) - (px-a.x)*(b.y-a.y)) / area
			wa := 1 - wb - wc
			if wa < slack || wb < slack || wc < slack {
				continue
			}
			img.SetRGBA(x, y, color.RGBA{
				R: toByte(wa*a.r + wb*b.r + wc*c.r), G: toByte(wa*a.g + wb*b.g + wc*c.g),
				B: toByte(wa*a.b + wb*b.b + wc*c.b), A: toByte(wa*a.a + wb*b.a + wc*c.a),
			})
		}
	}
}

func toByte(v float64) uint8 { return uint8(math.Round(max(0, min(1, v)) * 255)) }
