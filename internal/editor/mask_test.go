package editor

import (
	"blueline/internal/ble"
	"strings"
	"testing"
)

func maskCanvas(t *testing.T) *canvas {
	t.Helper()
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
	 {"id":"art","type":"frame","layout":"none","x":0,"y":0,"width":200,"height":100,"children":[
	  {"id":"body","type":"ellipse","x":0,"y":0,"width":80,"height":80,"fill":"#333333"},
	  {"id":"patch","type":"rectangle","x":40,"y":0,"width":120,"height":80,"fill":"#FF8800","effect":{"type":"noise"}}]},
	 {"id":"alone","type":"rectangle","x":300,"y":0,"width":40,"height":40}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return newCanvas(doc)
}

func TestInspectorSetsAMaskThatHitTestingFollows(t *testing.T) {
	a, tt := newChromeTesterFor(t, maskCanvas(t), 1440, 900)
	s := a.cv
	outside := ble.Point{X: 120, Y: 40}
	if e := s.hitRaw(outside); e == nil || e.Node.ID != "patch" {
		t.Fatalf("before masking the patch is not hit: %v", e)
	}
	s.Sel = []string{"art/body"}
	settle(tt)
	if err := tt.Click("Mask layers above"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !s.Doc.Find("body").BoolOr("mask", false) || s.WS.UndoDepth() != 1 {
		t.Fatalf("mask = %v after %d undo steps", s.Doc.Find("body").Value("mask"), s.WS.UndoDepth())
	}
	if e := s.hitRaw(outside); e == nil || e.Node.ID != "art" {
		t.Errorf("a hidden part of the patch is hit: %v", e)
	}
	if e := s.hitRaw(ble.Point{X: 60, Y: 40}); e == nil || e.Node.ID != "patch" {
		t.Errorf("the patch inside its mask is not hit: %v", e)
	}
	for _, id := range []string{"art", "alone"} {
		s.Sel = []string{id}
		settle(tt)
		if !tt.HasText("Clip content") || tt.HasText("Mask layers above") {
			t.Errorf("%s is offered a mask it cannot be", id)
		}
	}
}

func TestInspectorChoosesTheNoisePattern(t *testing.T) {
	s := maskCanvas(t)
	tt := inspectEffects(s, "art/patch")
	for _, step := range []struct{ choose, want string }{
		{"Fibers", `{"pattern":"fibers","type":"noise"}`},
		{"Grain", `{"type":"noise"}`},
	} {
		if err := tt.Click("Noise pattern"); err != nil {
			t.Fatal(err)
		}
		if err := tt.Click(step.choose); err != nil {
			t.Fatal(err)
		}
		settle(tt)
		if got := effectJSON(t, s, "patch"); got != step.want {
			t.Errorf("%s: %s, want %s", step.choose, got, step.want)
		}
	}
}
