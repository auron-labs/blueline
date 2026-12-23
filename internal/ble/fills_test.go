package ble

import (
	"encoding/json"
	"math"
	"testing"
)

func fillJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func parseJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFillListOperations(t *testing.T) {
	single := parseJSON(t, `"#FF0000"`)
	blue := map[string]any{"type": "color", "color": "#0000FF"}

	two := AddFill(single, blue)
	if got := fillJSON(t, two); got != `["#FF0000",{"color":"#0000FF","type":"color"}]` {
		t.Errorf("add to single = %s", got)
	}
	if got := fillJSON(t, AddFill(nil, "#111111")); got != `"#111111"` {
		t.Errorf("add to none = %s, want a single paint", got)
	}
	if got := fillJSON(t, single); got != `"#FF0000"` {
		t.Errorf("input changed: %s", got)
	}

	three := AddFill(two, "#00FF00")
	if got := fillJSON(t, MoveFill(three, 2, 0)); got != `["#00FF00","#FF0000",{"color":"#0000FF","type":"color"}]` {
		t.Errorf("move = %s", got)
	}
	if got := fillJSON(t, RemoveFill(three, 1)); got != `["#FF0000","#00FF00"]` {
		t.Errorf("remove from list = %s", got)
	}
	if got := RemoveFill(single, 0); got != nil {
		t.Errorf("removing the only fill = %v, want nil", got)
	}
	if got := fillJSON(t, RemoveFill(RemoveFill(two, 1), 0)); got != "null" {
		t.Errorf("emptied list = %s", got)
	}
	if got := fillJSON(t, SetPaintEnabled(three, 0, false)); got != `[{"color":"#FF0000","enabled":false,"type":"color"},{"color":"#0000FF","type":"color"},"#00FF00"]` {
		t.Errorf("hide = %s", got)
	}
	hidden := SetPaintEnabled(single, 0, false)
	if got := fillJSON(t, SetPaintEnabled(hidden, 0, true)); got != `{"color":"#FF0000","type":"color"}` {
		t.Errorf("show = %s", got)
	}
	if PaintEnabled(hidden.(map[string]any)) {
		t.Error("hidden paint reports enabled")
	}
}

func TestConvertPaintKeepsColourAndSharedSettings(t *testing.T) {
	solid := map[string]any{"type": "color", "color": "$brand", "enabled": false, "blendMode": "multiply"}
	gradient := ConvertPaint(solid, "gradient").(map[string]any)
	if gradient["enabled"] != false || gradient["blendMode"] != "multiply" {
		t.Errorf("settings lost: %v", gradient)
	}
	if first := gradient["colors"].([]any)[0].(map[string]any)["color"]; first != "$brand" {
		t.Errorf("first stop = %v, want the bound colour", first)
	}
	back := ConvertPaint(gradient, "color").(map[string]any)
	if back["color"] != "$brand" || back["type"] != "color" {
		t.Errorf("back to solid = %v", back)
	}
	image := ConvertPaint("#336699", "image").(map[string]any)
	if image["type"] != "image" || image["mode"] != "cover" {
		t.Errorf("image = %v", image)
	}
	if got := ConvertPaint("#336699", "gradient").(map[string]any)["colors"].([]any)[1].(map[string]any)["color"]; got != "#33669900" {
		t.Errorf("end stop = %v, want the colour fading out", got)
	}
}

func TestPaintOpacity(t *testing.T) {
	if o, ok := PaintOpacity("#11223380"); !ok || math.Abs(o-0.502) > 0.001 {
		t.Errorf("literal alpha = %v, %v", o, ok)
	}
	if _, ok := PaintOpacity("$brand"); ok {
		t.Error("a bound colour has no editable opacity")
	}
	if got := fillJSON(t, SetPaintOpacity("#112233", 0, 0.5)); got != `"#11223380"` {
		t.Errorf("set solid opacity = %s", got)
	}
	grad := newGradient("#112233")
	if got := SetPaintOpacity(grad, 0, 0.25).(map[string]any)["opacity"]; got != 0.25 {
		t.Errorf("gradient opacity = %v", got)
	}
	if o, ok := PaintOpacity(grad); !ok || o != 1 {
		t.Errorf("default gradient opacity = %v, %v", o, ok)
	}
	if got, ok := withColorAlpha("#abc", 1); !ok || got != "#AABBCC" {
		t.Errorf("full alpha = %q", got)
	}
	if got := fillJSON(t, SetPaintOpacity("#abcd", 0, 0.5)); got != `"#AABBCC80"` {
		t.Errorf("#RGBA opacity = %s", got)
	}
}
