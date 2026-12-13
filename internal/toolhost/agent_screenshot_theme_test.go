package toolhost

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const modeScreens = `{"version":"1","themes":{"Mode":["Light","Dark"]},"variables":{
 "page":{"type":"color","value":[{"value":"#FFFFFF","theme":{"Mode":"Light"}},{"value":"#101010","theme":{"Mode":"Dark"}}]}},
"children":[
 {"type":"frame","id":"plain","width":100,"height":100,"layout":"none","fill":"$page","children":[
  {"type":"rectangle","id":"pinned","x":50,"y":50,"width":40,"height":40,"theme":{"Mode":"Dark"},"fill":"$page"}]},
 {"type":"frame","id":"own","x":200,"width":100,"height":100,"theme":{"Mode":"Dark"},"fill":"$page"}]}`

func screenshotBytes(t *testing.T, res *mcp.CallToolResult) []byte {
	t.Helper()
	decodePNG(t, res)
	return res.Content[0].(*mcp.ImageContent).Data
}

func TestScreenshotThemeShowsAnotherModeWithoutChangingTheDesign(t *testing.T) {
	f := newInspectFixtureFrom(t, modeScreens)
	f.s.Doc.ThemeOverride = map[string]string{"Mode": "Dark"}
	plain := screenshotBytes(t, f.screenshot(map[string]any{"scale": 1}))
	docBefore, revision, undo := f.docBytes(), f.s.Doc.Revision(), f.s.WS.UndoDepth()

	res := f.screenshot(map[string]any{"scale": 1, "theme": map[string]any{"Mode": "Light"}})
	_, _, px := decodePNG(t, res)
	// The frame's own Dark theme property loses to the argument; the
	// nested node that sets its own theme keeps it.
	if px(10, 10) != [3]uint8{255, 255, 255} || px(250, 10) != [3]uint8{255, 255, 255} {
		t.Errorf("frames in Light = %v %v, want white", px(10, 10), px(250, 10))
	}
	if px(60, 60) != [3]uint8{16, 16, 16} {
		t.Errorf("nested node with its own theme = %v, want Dark", px(60, 60))
	}
	if !strings.Contains(res.Content[1].(*mcp.TextContent).Text, `"theme":{"Mode":"Light"}`) {
		t.Errorf("details %v lack the theme", res.Content[1])
	}

	if again := screenshotBytes(t, f.screenshot(map[string]any{"scale": 1})); !bytes.Equal(plain, again) {
		t.Error("a plain screenshot after a themed one differs from the one before")
	}
	if !bytes.Equal(docBefore, f.docBytes()) || f.s.Doc.Revision() != revision || f.s.WS.UndoDepth() != undo ||
		len(f.s.Doc.FrameThemes) != 0 || f.s.Doc.ThemeOverride["Mode"] != "Dark" {
		t.Errorf("document changed: frame themes %v, override %v", f.s.Doc.FrameThemes, f.s.Doc.ThemeOverride)
	}
}

func TestScreenshotThemeOfOneNodeAppliesToItsFrame(t *testing.T) {
	f := newInspectFixtureFrom(t, modeScreens)
	f.s.Doc.SetFrameTheme("plain", map[string]string{"Mode": "Dark"})
	res := f.screenshot(map[string]any{"nodeId": "pinned", "scale": 1, "theme": map[string]any{"Mode": "Light"}})
	img, err := png.Decode(bytes.NewReader(screenshotBytes(t, res)))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != 40 {
		t.Fatalf("width %d, want the node's 40", img.Bounds().Dx())
	}
	if got := f.s.Doc.FrameThemes["plain"]["Mode"]; got != "Dark" || len(f.s.Doc.FrameThemes) != 1 {
		t.Errorf("frame themes %v, want the earlier override kept", f.s.Doc.FrameThemes)
	}
}

func TestScreenshotThemeRejectsWhatTheDesignLacks(t *testing.T) {
	f := newInspectFixtureFrom(t, modeScreens)
	for name, tc := range map[string]struct {
		theme map[string]any
		want  string
	}{
		"unknown mode": {map[string]any{"Mode": "Sepia"}, `theme axis "Mode" has no mode "Sepia" (has Light, Dark)`},
		"unknown axis": {map[string]any{"Tone": "Light"}, `theme axis "Tone" does not exist (has Mode)`},
		"not a string": {map[string]any{"Mode": 1}, "invalid payload"},
	} {
		res := f.screenshot(map[string]any{"theme": tc.theme})
		if !res.IsError || !strings.Contains(resultText(t, res), tc.want) {
			t.Errorf("%s: got %v, want %q", name, res.Content, tc.want)
		}
	}
}
