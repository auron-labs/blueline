package toolhost

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestScreenshotRegionCropsAndUpscales(t *testing.T) {
	f := newInspectFixture(t)
	ids := f.mustExecute(twoFrames).([]any)

	// Document coordinates: the green frame starts at x=300.
	res := f.screenshot(map[string]any{"region": map[string]any{"x": 290, "y": 60, "width": 20, "height": 20}})
	w, h, px := decodePNG(t, res)
	if w != 80 || h != 80 {
		t.Fatalf("region at default scale = %dx%d, want 80x80 (4x)", w, h)
	}
	if px(10, 40) != [3]uint8{255, 255, 255} || px(70, 40) != [3]uint8{0, 255, 0} {
		t.Errorf("region pixels = %v %v", px(10, 40), px(70, 40))
	}
	var info struct {
		Region map[string]float64 `json:"region"`
	}
	if err := json.Unmarshal([]byte(res.Content[1].(*mcp.TextContent).Text), &info); err != nil || info.Region["x"] != 290 || info.Region["width"] != 20 {
		t.Errorf("details = %v (%v)", res.Content[1], err)
	}

	// With nodeId, x and y are relative to the node: its top-left is 300,50.
	_, _, px = decodePNG(t, f.screenshot(map[string]any{"nodeId": ids[1], "scale": 1, "region": map[string]any{"x": 0, "y": 0, "width": 10, "height": 10}}))
	if px(5, 5) != [3]uint8{0, 255, 0} {
		t.Errorf("node-relative pixel = %v, want green", px(5, 5))
	}

	for name, region := range map[string]map[string]any{
		"zero width":      {"x": 0, "y": 0, "width": 0, "height": 5},
		"negative height": {"x": 0, "y": 0, "width": 5, "height": -1},
	} {
		if res := f.screenshot(map[string]any{"region": region}); !res.IsError || !strings.Contains(resultText(t, res), "greater than 0") {
			t.Errorf("%s: want a size error, got %v", name, res.Content)
		}
	}
}

func TestScreenshotDefaultFitsLongerSideWithoutUpscaling(t *testing.T) {
	f := newInspectFixture(t)
	ids := f.mustExecute(`
	const wide = doc.create("frame", {x: 0, y: 0, width: 1440, height: 900, fill: "#FF0000"});
	const phone = doc.create("frame", {x: 2000, y: 0, width: 390, height: 844, fill: "#00FF00"});
	[wide, phone]`).([]any)

	for _, tc := range []struct {
		name         string
		args         map[string]any
		wantW, wantH int
	}{
		{"wide frame is fitted", map[string]any{"nodeId": ids[0]}, 1024, 640},
		{"small frame is not enlarged", map[string]any{"nodeId": ids[1]}, 390, 844},
		{"explicit scale 1 is full size", map[string]any{"nodeId": ids[0], "scale": 1}, 1440, 900},
	} {
		if w, h, _ := decodePNG(t, f.screenshot(tc.args)); w != tc.wantW || h != tc.wantH {
			t.Errorf("%s: %dx%d, want %dx%d", tc.name, w, h, tc.wantW, tc.wantH)
		}
	}
}
