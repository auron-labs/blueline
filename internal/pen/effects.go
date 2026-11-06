package pen

// effects.go: edits to a node's `effect` property. Effects are one effect or
// a list of them, held and edited like fills, so the list operations here
// are those of fills.go under effect names.

// Effect kinds an editor can create. Shadows share the schema's `shadow`
// type and differ by `shadowType`.
const (
	EffectDropShadow     = "drop_shadow"
	EffectInnerShadow    = "inner_shadow"
	EffectLayerBlur      = "layer_blur"
	EffectBackgroundBlur = "background_blur"
	EffectShader         = "shader"
)

// EffectList returns the effects of an effect value in order.
func EffectList(value any) []any { return FillList(value) }

// EffectEnabled reports whether the effect applies.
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

// IsShadowKind reports whether kind is a drop or inner shadow.
func IsShadowKind(kind string) bool {
	return kind == EffectDropShadow || kind == EffectInnerShadow
}

// NewEffect is a new effect of kind with the defaults the editor starts from.
func NewEffect(kind string) map[string]any {
	switch kind {
	case EffectInnerShadow:
		return map[string]any{
			"type": "shadow", "shadowType": "inner",
			"offset": map[string]any{"x": 0.0, "y": 2.0}, "blur": 4.0, "color": "#00000040",
		}
	case EffectLayerBlur:
		return map[string]any{"type": "blur", "radius": 8.0}
	case EffectBackgroundBlur:
		return map[string]any{"type": "background_blur", "radius": 8.0}
	}
	return map[string]any{
		"type": "shadow", "shadowType": "outer",
		"offset": map[string]any{"x": 0.0, "y": 4.0}, "blur": 8.0, "color": "#00000040",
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

// AddEffect appends an effect, which paints last.
func AddEffect(value, effect any) any { return AddFill(value, effect) }

// RemoveEffect drops effect i. Removing the last effect clears the value (nil).
func RemoveEffect(value any, i int) any { return RemoveFill(value, i) }

// ReplaceEffect swaps effect i for another.
func ReplaceEffect(value any, i int, effect any) any { return ReplaceFill(value, i, effect) }

// UpdateEffect applies fn to effect i as an object.
func UpdateEffect(value any, i int, fn func(effect map[string]any)) any {
	return UpdateFill(value, i, fn)
}

// SetEffectEnabled shows or hides effect i.
func SetEffectEnabled(value any, i int, enabled bool) any {
	return SetPaintEnabled(value, i, enabled)
}
