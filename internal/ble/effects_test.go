package ble

import "testing"

func TestEffectKindsAndConversion(t *testing.T) {
	cases := []struct {
		effect string
		kind   string
	}{
		{`{"type":"shadow"}`, EffectDropShadow},
		{`{"type":"shadow","shadowType":"outer"}`, EffectDropShadow},
		{`{"type":"shadow","shadowType":"inner"}`, EffectInnerShadow},
		{`{"type":"blur","radius":4}`, EffectLayerBlur},
		{`{"type":"background_blur"}`, EffectBackgroundBlur},
		{`{"type":"shader","url":"x"}`, EffectShader},
	}
	for _, c := range cases {
		if got := EffectKind(parseJSON(t, c.effect)); got != c.kind {
			t.Errorf("EffectKind(%s) = %s, want %s", c.effect, got, c.kind)
		}
	}
	for _, kind := range []string{EffectDropShadow, EffectInnerShadow, EffectLayerBlur, EffectBackgroundBlur, EffectNoise} {
		if got := EffectKind(NewEffect(kind)); got != kind {
			t.Errorf("NewEffect(%s) is a %s", kind, got)
		}
	}

	shadow := parseJSON(t, `{"type":"shadow","shadowType":"outer","enabled":false,"offset":{"x":3,"y":5},"blur":12,"color":"$ink"}`)
	if got := fillJSON(t, ConvertEffect(shadow, EffectInnerShadow)); got != `{"blur":12,"color":"$ink","enabled":false,"offset":{"x":3,"y":5},"shadowType":"inner","type":"shadow"}` {
		t.Errorf("shadow to inner shadow = %s", got)
	}
	if got := fillJSON(t, ConvertEffect(shadow, EffectLayerBlur)); got != `{"enabled":false,"radius":12,"type":"blur"}` {
		t.Errorf("shadow to layer blur = %s", got)
	}
	noise := ConvertEffect(shadow, EffectNoise)
	if got := fillJSON(t, noise); got != `{"color":"$ink","density":0.5,"enabled":false,"size":1,"type":"noise"}` {
		t.Errorf("shadow to noise = %s", got)
	}
	if got := ConvertEffect(noise, EffectDropShadow)["color"]; got != "$ink" {
		t.Errorf("noise to shadow colour = %v", got)
	}
	blur := parseJSON(t, `{"type":"blur","radius":20}`)
	if got := fillJSON(t, ConvertEffect(blur, EffectBackgroundBlur)); got != `{"radius":20,"type":"background_blur"}` {
		t.Errorf("layer blur to background blur = %s", got)
	}
	if got := fillJSON(t, ConvertEffect(blur, EffectDropShadow)); got != `{"blur":20,"color":"#00000040","offset":{"x":0,"y":4},"shadowType":"outer","type":"shadow"}` {
		t.Errorf("layer blur to drop shadow = %s", got)
	}
}

func TestEffectListOperations(t *testing.T) {
	single := parseJSON(t, `{"type":"blur","radius":4}`)
	two := AddEffect(single, NewEffect(EffectBackgroundBlur))
	if got := fillJSON(t, two); got != `[{"radius":4,"type":"blur"},{"radius":8,"type":"background_blur"}]` {
		t.Errorf("add = %s", got)
	}
	if got := fillJSON(t, SetEffectEnabled(two, 0, false)); got != `[{"enabled":false,"radius":4,"type":"blur"},{"radius":8,"type":"background_blur"}]` {
		t.Errorf("hide = %s", got)
	}
	if got := fillJSON(t, UpdateEffect(two, 1, func(e map[string]any) { e["radius"] = 30.0 })); got != `[{"radius":4,"type":"blur"},{"radius":30,"type":"background_blur"}]` {
		t.Errorf("update = %s", got)
	}
	if got := fillJSON(t, RemoveEffect(two, 0)); got != `[{"radius":8,"type":"background_blur"}]` {
		t.Errorf("remove = %s", got)
	}
	if got := RemoveEffect(single, 0); got != nil {
		t.Errorf("removing the last effect = %v", got)
	}
	if got := fillJSON(t, two); got != `[{"radius":4,"type":"blur"},{"radius":8,"type":"background_blur"}]` {
		t.Errorf("operations changed their input: %s", got)
	}
}
