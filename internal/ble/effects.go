package ble

// effects.go: edits to a node's `effect` property. Effects are one effect or
// a list of them, held and edited like fills, so the list operations here
// are those of fills.go under effect names.

// Effect kinds an editor can create. Shadows share the format's `shadow`
// type and differ by `shadowType`.
const (
	EffectDropShadow     = "drop_shadow"
	EffectInnerShadow    = "inner_shadow"
	EffectLayerBlur      = "layer_blur"
	EffectBackgroundBlur = "background_blur"
	EffectShader         = "shader"
)

// EffectList returns value as a list of effects.
func EffectList(value any) []any { return FillList(value) }

// EffectEnabled reports whether an effect entry is enabled.
func EffectEnabled(effect any) bool { return PaintEnabled(effect) }

// EffectKind names an effect's kind. A shadow without `shadowType` is a drop
// shadow; unknown types name themselves.
func EffectKind(effect any) string {
	m, _ := effect.(map[string]any)
	switch t, _ := m["type"].(string); t {
	case "shadow":
		if m["shadowType"] == "inner" {
			return EffectInnerShadow
		}
		return EffectDropShadow
	case "blur":
		return EffectLayerBlur
	case "background_blur":
		return EffectBackgroundBlur
	default:
		return t
	}
}

// IsShadowKind reports whether kind is a shadow effect kind.
func IsShadowKind(kind string) bool {
	return kind == EffectDropShadow || kind == EffectInnerShadow
}

// NewEffect returns a new effect of kind with default values.
func NewEffect(kind string) map[string]any {
	switch kind {
	case EffectInnerShadow:
		return map[string]any{
			"type": "shadow", "shadowType": "inner",
			"offset": map[string]any{"x": 0.0, "y": 2.0}, "blur": 4.0, "color": DefaultShadowColor,
		}
	case EffectLayerBlur:
		return map[string]any{"type": "blur", "radius": 8.0}
	case EffectBackgroundBlur:
		return map[string]any{"type": "background_blur", "radius": 8.0}
	}
	return map[string]any{
		"type": "shadow", "shadowType": "outer",
		"offset": map[string]any{"x": 0.0, "y": 4.0}, "blur": 8.0, "color": DefaultShadowColor,
	}
}

// ConvertEffect turns an effect into another kind, keeping what the two
// share: visibility, a shadow's offset and colour, and the blur amount.
func ConvertEffect(effect any, kind string) map[string]any {
	out := NewEffect(kind)
	src, _ := effect.(map[string]any)
	if v, ok := src["enabled"]; ok {
		out["enabled"] = v
	}
	var amount any
	switch EffectKind(effect) {
	case EffectDropShadow, EffectInnerShadow:
		amount = src["blur"]
		if IsShadowKind(kind) {
			for _, key := range []string{"offset", "color"} {
				if v, ok := src[key]; ok {
					out[key] = CloneValue(v)
				}
			}
		}
	case EffectLayerBlur, EffectBackgroundBlur:
		amount = src["radius"]
	}
	if amount == nil {
		return out
	}
	if IsShadowKind(kind) {
		out["blur"] = amount
	} else {
		out["radius"] = amount
	}
	return out
}

// AddEffect appends an effect to an effect value.
func AddEffect(value, effect any) any { return AddFill(value, effect) }

// RemoveEffect drops effect i. Removing the last effect clears the value (nil).
func RemoveEffect(value any, i int) any { return RemoveFill(value, i) }

// ReplaceEffect replaces effect i with effect.
func ReplaceEffect(value any, i int, effect any) any { return ReplaceFill(value, i, effect) }

// UpdateEffect applies fn to a copy of effect i and returns the new value.
func UpdateEffect(value any, i int, fn func(effect map[string]any)) any {
	return UpdateFill(value, i, fn)
}

// SetEffectEnabled shows or hides effect i.
func SetEffectEnabled(value any, i int, enabled bool) any {
	return SetPaintEnabled(value, i, enabled)
}

// BlurSigma is the standard deviation of the Gaussian for a blur radius.
func BlurSigma(radius float64) float64 { return radius / 2 }
