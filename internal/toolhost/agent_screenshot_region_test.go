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
