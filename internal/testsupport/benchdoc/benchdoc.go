// Package benchdoc generates large, deterministic .ble documents on disk for
// the model and editor benchmarks. It is test support: only test files import it.
package benchdoc

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
)

// Screen metrics for MultiScreen: Screens screens of SectionsPerScreen
// sections, each with RowsPerSection rows of CellsPerRow cells.
const (
	Screens           = 40
	SectionsPerScreen = 8
	RowsPerSection    = 2
	CellsPerRow       = 6

	screenW, screenH = 390, 1800
	screenGap        = 40
	screenColumns    = 10
)

// Image metrics for ImageHeavy: Boards boards of ImagesPerBoard image fills
// drawn from DistinctImages generated PNGs.
const (
	Boards         = 8
	ImagesPerBoard = 25 // 200 image fills in all
	DistinctImages = 50
	imagesPerRow   = 5
	imageCellW     = 200
	imageCellH     = 160
	minImageW      = 320
	maxImageW      = 1280
	imageAspectNum = 3
	imageAspectDen = 4
	boardGap       = 40
	boardColumns   = 4
)

// Paths names the files a generator writes.
type Paths struct {
	Design  string
	Library string
}

// MultiScreen writes a design-system library and a design of Screens
// auto-layout screens that import it, bind tokens and instantiate library
// components with descendant overrides.
func MultiScreen(dir string) (Paths, error) {
	p := Paths{Design: filepath.Join(dir, "screens.ble"), Library: filepath.Join(dir, "kit.lib.ble")}
	if err := writeJSON(p.Library, designSystem()); err != nil {
		return p, err
	}
	doc := map[string]any{
		"version":  "1",
		"imports":  map[string]any{"ds": "kit.lib.ble"},
		"themes":   map[string]any{"mode": []any{"Light", "Dark"}},
		"blueline": map[string]any{"schemaVersion": 1, "designSystemAlias": "ds"},
		"variables": map[string]any{
			"brand": map[string]any{"type": "color", "value": "#6D28D9"},
		},
	}
	screens := make([]any, Screens)
	for i := range screens {
		screens[i] = screen(i)
	}
	doc["children"] = screens
	return p, writeJSON(p.Design, doc)
}

func designSystem() map[string]any {
	themed := func(light, dark string) any {
		return []any{
			map[string]any{"value": light, "theme": map[string]any{"mode": "Light"}},
			map[string]any{"value": dark, "theme": map[string]any{"mode": "Dark"}},
		}
	}
	colour := func(light, dark string) map[string]any {
		return map[string]any{"type": "color", "value": themed(light, dark)}
	}
	number := func(v float64) map[string]any { return map[string]any{"type": "number", "value": v} }
	return map[string]any{
		"version":  "1",
		"themes":   map[string]any{"mode": []any{"Light", "Dark"}},
		"blueline": map[string]any{"schemaVersion": 1, "designSystem": map[string]any{"title": "Bench kit"}},
		"variables": map[string]any{
			"surface": colour("#FFFFFF", "#111827"),
			"raised":  colour("#F3F4F6", "#1F2937"),
			"ink":     colour("#111827", "#F9FAFB"),
			"muted":   colour("#6B7280", "#9CA3AF"),
			"accent":  colour("#2563EB", "#60A5FA"),
			"border":  colour("#E5E7EB", "#374151"),
			"space-1": number(4), "space-2": number(8), "space-3": number(12),
			"radius": number(8), "text-sm": number(12), "text-md": number(14),
		},
		"children": []any{
			map[string]any{
				"id": "tile", "type": "frame", "reusable": true, "name": "Tile",
				"layout": "vertical", "gap": "$space-1", "padding": "$space-1", "width": 52, "height": "fit_content",
				"fill": "$raised", "cornerRadius": "$radius", "children": []any{
					map[string]any{"id": "tile-icon", "type": "rectangle", "width": 20, "height": 20, "fill": "$accent", "cornerRadius": "$space-1"},
					map[string]any{"id": "tile-label", "type": "text", "content": "Label", "fontSize": "$text-sm", "fill": "$ink"},
				},
			},
			map[string]any{
				"id": "button", "type": "frame", "reusable": true, "name": "Button",
				"layout": "horizontal", "padding": []any{"$space-1", "$space-3"}, "width": "fit_content", "height": "fit_content",
				"fill": "$accent", "cornerRadius": "$radius", "children": []any{
					map[string]any{"id": "button-label", "type": "text", "content": "Button", "fontSize": "$text-md", "fill": "$surface"},
				},
			},
			map[string]any{
				"id": "card", "type": "frame", "reusable": true, "name": "Card",
				"layout": "vertical", "gap": "$space-2", "padding": "$space-1", "width": 52, "height": "fit_content",
				"fill": "$surface", "stroke": "$border", "strokeWidth": 1, "cornerRadius": "$radius",
				"children": []any{
					map[string]any{"id": "card-title", "type": "text", "content": "Title", "fontSize": "$text-md", "fill": "$ink"},
					map[string]any{"id": "card-cta", "type": "ref", "ref": "button"},
				},
			},
		},
	}
}

func screen(i int) map[string]any {
	id := fmt.Sprintf("s%d", i)
	theme := "Light"
	if i%3 == 2 {
		theme = "Dark"
	}
	kids := make([]any, 0, 1+SectionsPerScreen+1)
	kids = append(kids, header(id))
	for s := range SectionsPerScreen {
		kids = append(kids, section(fmt.Sprintf("%s-sec%d", id, s), s))
	}
	kids = append(kids, tabBar(id))
	return map[string]any{
		"id": id, "type": "frame", "name": fmt.Sprintf("Screen %d", i),
		"x": float64(i%screenColumns) * (screenW + screenGap), "y": float64(i/screenColumns) * (screenH + screenGap),
		"width": screenW, "height": "fit_content", "layout": "vertical", "gap": "$ds:space-2", "padding": "$ds:space-3",
		"fill": "$ds:surface", "theme": map[string]any{"mode": theme}, "children": kids,
	}
}

func header(id string) map[string]any {
	return map[string]any{
		"id": id + "-hd", "type": "frame", "layout": "horizontal", "gap": "$ds:space-2",
		"width": "fill_container", "height": 40, "alignItems": "center", "children": []any{
			map[string]any{"id": id + "-hd-icon", "type": "rectangle", "width": 24, "height": 24, "fill": "$brand", "cornerRadius": 6},
			map[string]any{"id": id + "-hd-title", "type": "text", "content": "Overview", "fontSize": 18, "fontWeight": "700", "fill": "$ds:ink"},
			map[string]any{"id": id + "-hd-sub", "type": "text", "content": "Updated just now", "fontSize": "$ds:text-sm", "fill": "$ds:muted"},
		},
	}
}

func tabBar(id string) map[string]any {
	tabs := make([]any, 4)
	for i := range tabs {
		tabs[i] = map[string]any{
			"id": fmt.Sprintf("%s-tab%d", id, i), "type": "text", "content": fmt.Sprintf("Tab %d", i),
			"fontSize": "$ds:text-sm", "fill": "$ds:muted",
		}
	}
	return map[string]any{
		"id": id + "-tabs", "type": "frame", "layout": "horizontal", "gap": "$ds:space-3",
		"width": "fill_container", "height": 32, "children": tabs,
	}
}

func section(id string, n int) map[string]any {
	kids := make([]any, 0, 1+RowsPerSection)
	kids = append(kids, map[string]any{
		"id": id + "-title", "type": "text", "content": fmt.Sprintf("Section %d", n),
		"fontSize": "$ds:text-md", "fontWeight": "600", "fill": "$ds:ink",
	})
	for r := range RowsPerSection {
		cells := make([]any, CellsPerRow)
		for c := range cells {
			cid := fmt.Sprintf("%s-r%dc%d", id, r, c)
			cells[c] = cell(cid, (n+r+c)%4)
		}
		kids = append(kids, map[string]any{
			"id": fmt.Sprintf("%s-r%d", id, r), "type": "frame", "layout": "horizontal",
			"gap": "$ds:space-1", "width": "fill_container", "height": "fit_content", "children": cells,
		})
	}
	return map[string]any{
		"id": id, "type": "frame", "layout": "vertical", "gap": "$ds:space-2", "padding": "$ds:space-2",
		"width": "fill_container", "height": "fit_content", "fill": "$ds:raised", "cornerRadius": "$ds:radius", "children": kids,
	}
}

// cell is a plain tile for kinds 0-1 and a component instance with
// descendant overrides (one of them through a nested instance) otherwise.
func cell(id string, kind int) map[string]any {
	switch kind {
	case 2:
		return map[string]any{"id": id, "type": "ref", "ref": "ds:tile", "descendants": map[string]any{
			"tile-label": map[string]any{"content": "Item " + id},
			"tile-icon":  map[string]any{"fill": "$brand"},
		}}
	case 3:
		return map[string]any{"id": id, "type": "ref", "ref": "ds:card", "descendants": map[string]any{
			"card-title":            map[string]any{"content": "Card " + id},
			"card-cta/button-label": map[string]any{"content": "Open"},
		}}
	}
	return map[string]any{
		"id": id, "type": "frame", "layout": "vertical", "gap": "$ds:space-1", "padding": "$ds:space-1",
		"width": 52, "height": "fit_content", "fill": "$ds:surface", "cornerRadius": "$ds:radius", "children": []any{
			map[string]any{"id": id + "-i", "type": "rectangle", "width": 20, "height": 20, "fill": "$ds:accent"},
			map[string]any{
				"id": id + "-t", "type": "text", "content": "Wrapping label", "textGrowth": "fixed-width",
				"width": 44, "fontSize": "$ds:text-sm", "fill": "$ds:ink",
			},
		},
	}
}

// ImageHeavy writes DistinctImages PNGs and a design whose Boards boards hold
// ImagesPerBoard image-filled rectangles each, reusing the PNGs by index.
func ImageHeavy(dir string) (Paths, error) {
	p := Paths{Design: filepath.Join(dir, "gallery.ble")}
	for i := range DistinctImages {
		w := minImageW + (maxImageW-minImageW)*i/(DistinctImages-1)
		if err := writePNG(filepath.Join(dir, fmt.Sprintf("photo-%02d.png", i)), w, w*imageAspectNum/imageAspectDen, uint64(i)); err != nil {
			return p, err
		}
	}
	modes := []string{"cover", "fit", "stretch"}
	boardW := imagesPerRow*imageCellW + (imagesPerRow+1)*8
	boards := make([]any, Boards)
	img := 0
	for b := range boards {
		rows := make([]any, 0, ImagesPerBoard/imagesPerRow)
		for r := range ImagesPerBoard / imagesPerRow {
			cards := make([]any, imagesPerRow)
			for c := range cards {
				id := fmt.Sprintf("b%d-r%d-c%d", b, r, c)
				cards[c] = map[string]any{
					"id": id, "type": "frame", "layout": "vertical", "gap": 4,
					"width": imageCellW, "height": "fit_content", "children": []any{
						map[string]any{
							"id": id + "-img", "type": "rectangle", "width": imageCellW, "height": imageCellH, "cornerRadius": 8,
							"fill": map[string]any{"type": "image", "url": fmt.Sprintf("./photo-%02d.png", img%DistinctImages), "mode": modes[img%len(modes)]},
						},
						map[string]any{"id": id + "-cap", "type": "text", "content": fmt.Sprintf("Photo %d", img), "fontSize": 12, "fill": "#374151"},
					},
				}
				img++
			}
			rows = append(rows, map[string]any{
				"id": fmt.Sprintf("b%d-r%d", b, r), "type": "frame", "layout": "horizontal", "gap": 8,
				"width": "fill_container", "height": "fit_content", "children": cards,
			})
		}
		boards[b] = map[string]any{
			"id": fmt.Sprintf("b%d", b), "type": "frame", "name": fmt.Sprintf("Board %d", b),
			"x": float64(b%boardColumns) * float64(boardW+boardGap), "y": float64(b/boardColumns) * 1100,
			"width": boardW, "height": "fit_content", "layout": "vertical", "gap": 8, "padding": 8, "fill": "#FFFFFF", "children": rows,
		}
	}
	return p, writeJSON(p.Design, map[string]any{"version": "1", "children": boards})
}

// writePNG writes a photo-like picture: smooth colour gradients plus
// per-pixel noise so the encoded file is not trivially small.
func writePNG(path string, w, h int, seed uint64) error {
	rng := rand.New(rand.NewPCG(seed, 0)) //nolint:gosec // deterministic fixtures need a seeded PRNG, not a CSPRNG
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	r0, g0, b0 := rng.IntN(256), rng.IntN(256), rng.IntN(256)
	for y := range h {
		for x := range w {
			n := rng.IntN(24)
			im.SetNRGBA(x, y, color.NRGBA{
				R: uint8((r0 + x*255/w + n) % 256), G: uint8((g0 + y*255/h + n) % 256), //nolint:gosec // the modulo keeps each channel in byte range
				B: uint8((b0 + (x+y)*255/(w+h) + n) % 256), A: 255, //nolint:gosec // the modulo keeps each channel in byte range
			})
		}
	}
	f, err := os.Create(path) //nolint:gosec // the caller chooses the output path
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(f, im); err != nil {
		_ = f.Close()
		return fmt.Errorf("encode %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	return nil
}

func writeJSON(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // fixture output is meant to be readable
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// RetainedHeapMB reports how much live heap the value returned by build keeps
// reachable, in MiB, after a full collection.
func RetainedHeapMB(build func() any) float64 {
	var before, after runtime.MemStats
	collect := func() {
		// A second pass frees objects whose finalizers ran after the first.
		runtime.GC()
		runtime.GC()
	}
	collect()
	runtime.ReadMemStats(&before)
	v := build()
	collect()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(v)
	return (float64(after.HeapAlloc) - float64(before.HeapAlloc)) / (1 << 20)
}
