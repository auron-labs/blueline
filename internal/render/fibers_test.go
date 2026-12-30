package render

import (
	"testing"
	"time"
)

func TestFiberTilesGrowWithDensity(t *testing.T) {
	last := -1.0
	for _, density := range []float64{0, 0.25, 0.5, 1} {
		start := time.Now()
		tile := fiberTile(density)
		t.Logf("density %v covers %.3f in %v", density, tile.average, time.Since(start))
		if tile.average <= last {
			t.Errorf("density %v covers %v, no more than %v before it", density, tile.average, last)
		}
		last = tile.average
	}
	if last > 0.9 {
		t.Errorf("full density covers %v and leaves no fibres to see", last)
	}
}
