package render

// fibers.go draws the tiles the fibers pattern of noise repeats: short strokes
// that lie side by side in patches of arcs, as the fibres of felt and fur do.

import (
	"image"
	"math"
	"math/rand/v2"
	"sync"

	"github.com/auron-labs/mygo/ui"
)

const (
	// fiberTileSide is the side of a tile in cells, after which the fibres
	// repeat.
	fiberTileSide = 384
	// fiberCells is how many cells a fibre is thick.
	fiberCells = 2
	// fiberSteps is how many densities have a tile of their own.
	fiberSteps = 16
	// maxFibers is how many fibres a tile of full density holds.
	maxFibers = 9000
)

type fiberPicture struct {
	image *ui.Bitmap
	// average is the share of the tile the fibres cover.
	average float64
}

var fiberTiles [fiberSteps + 1]struct {
	once sync.Once
	tile fiberPicture
}

// fiberTile is the tile whose density is nearest density, 0 to 1. A denser
// tile holds the fibres of a sparser one and more.
func fiberTile(density float64) fiberPicture {
	step := int(math.Round(min(max(density, 0), 1) * fiberSteps))
	t := &fiberTiles[step]
	t.once.Do(func() { t.tile = drawFibers(maxFibers * step / fiberSteps) })
	return t.tile
}

// patchSide is the spacing of the patches fibres lie in, in cells. A whole
// number of them spans the tile.
const patchSide = 48

// fiberPatch is a patch of fibres: those nearer to its middle than to another's
// turn about centre, which lies beyond the patch, so that they show as arcs
// side by side and not as whorls.
type fiberPatch struct{ middle, centre [2]float64 }

// fiberPatches has one patch in each square of patchSide.
type fiberPatches [fiberTileSide / patchSide][fiberTileSide / patchSide]fiberPatch

func newFiberPatches(rng *rand.Rand) *fiberPatches {
	var out fiberPatches
	for row := range out {
		for col := range out[row] {
			x, y := (float64(col)+rng.Float64())*patchSide, (float64(row)+rng.Float64())*patchSide
			away, side := (0.5+0.5*rng.Float64())*patchSide, rng.Float64()*2*math.Pi
			out[row][col] = fiberPatch{[2]float64{x, y}, [2]float64{x + away*math.Cos(side), y + away*math.Sin(side)}}
		}
	}
	return &out
}

// around is the distance v on a tile that wraps, for v within two tiles.
func around(v float64) float64 {
	for v > fiberTileSide/2 {
		v -= fiberTileSide
	}
	for v < -fiberTileSide/2 {
		v += fiberTileSide
	}
	return v
}

// direction is the way a fibre at x, y runs, in radians: around the centre of
// the patch it is in, one of those in the squares about it. A fibre never strays a tile from where it
// started.
func (c *fiberPatches) direction(x, y float64) float64 {
	nearest, dx, dy := math.Inf(1), 1.0, 0.0
	square := func(v float64) int { return int(math.Floor(v/patchSide)) + len(c) }
	row, col := square(y), square(x)
	for r := row - 1; r <= row+1; r++ {
		for q := col - 1; q <= col+1; q++ {
			patch := &c[r%len(c)][q%len(c)]
			ex, ey := around(x-patch.middle[0]), around(y-patch.middle[1])
			if d := ex*ex + ey*ey; d < nearest {
				nearest = d
				dx, dy = around(x-patch.centre[0]), around(y-patch.centre[1])
			}
		}
	}
	return math.Atan2(dx, -dy)
}

// drawFibers draws up to count fibres, leaving out those that would start on
// another: they lie side by side and never clump.
func drawFibers(count int) fiberPicture {
	cover := make([]float64, fiberTileSide*fiberTileSide)
	rng := rand.New(rand.NewChaCha8([32]byte{1})) //nolint:gosec // G404: a fixed pattern, the same in every paint
	patches := newFiberPatches(rng)
	for range count {
		x, y := rng.Float64()*fiberTileSide, rng.Float64()*fiberTileSide
		length := 8 + rng.Float64()*14
		lean := rng.NormFloat64() * 0.16
		ink := 0.35 + 0.65*rng.Float64()
		if cover[wrapCell(x, y)] > 0.1 {
			continue
		}
		a := patches.direction(x, y) + lean
		for at := 0.0; at < length; at++ {
			// Fibres thin out towards their ends.
			taper := math.Sin(math.Pi * (at + 0.5) / (length + 1))
			dab(cover, x, y, fiberCells/2.0*(0.5+0.5*taper), ink*math.Sqrt(taper))
			// The turn is held where a fibre crosses to another patch.
			a += min(max(math.Remainder(patches.direction(x, y)+lean-a, 2*math.Pi), -0.12), 0.12)
			x, y = x+math.Cos(a), y+math.Sin(a)
		}
	}
	// A border of the cells across lets the shader blend over the tile's edges.
	const side = fiberTileSide + 2
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			img.Pix[img.PixOffset(x, y)+3] = uint8(math.Round(cover[wrapCell(float64(x-1), float64(y-1))] * 255))
		}
	}
	var total float64
	for _, v := range cover {
		total += v
	}
	return fiberPicture{ui.NewBitmap(img), total / float64(len(cover))}
}

// wrapCell is the index of the cell at x, y on a tile that wraps.
func wrapCell(x, y float64) int {
	wrap := func(v float64) int {
		return ((int(math.Floor(v)) % fiberTileSide) + fiberTileSide) % fiberTileSide
	}
	return wrap(y)*fiberTileSide + wrap(x)
}

// dab covers the cells within radius of x, y with ink, fading over the last
// cell.
func dab(cover []float64, x, y, radius, ink float64) {
	reach := math.Ceil(radius + 0.5)
	for dy := -reach; dy <= reach; dy++ {
		for dx := -reach; dx <= reach; dx++ {
			cx, cy := math.Floor(x+dx)+0.5, math.Floor(y+dy)+0.5
			v := ink * min(max(radius+0.5-math.Hypot(cx-x, cy-y), 0), 1)
			cell := &cover[wrapCell(cx, cy)]
			*cell = max(*cell, v)
		}
	}
}
