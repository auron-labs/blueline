package ble

// effects.go: edits to a node's `effect` property. Effects are one effect or
// a list of them, held and edited like fills, so the list operations here
// are those of fills.go under effect names.

import "slices"

// Effect kinds an editor can create. Shadows share the format's `shadow`
// type and differ by `shadowType`.
const (
	EffectDropShadow     = "drop_shadow"
	EffectInnerShadow    = "inner_shadow"
	EffectLayerBlur      = "layer_blur"
	EffectBackgroundBlur = "background_blur"
	EffectShader         = "shader"
	EffectNoise          = "noise"
)

// Noise patterns: square grains, the default, or short curled fibres.
const (
	NoiseGrain  = "grain"
	NoiseFibers = "fibers"
)

// EffectList is FillList for an effect value.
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
	case EffectNoise:
		return map[string]any{"type": "noise", "size": 1.0, "density": 0.5, "color": DefaultShadowColor}
	}
	return map[string]any{
		"type": "shadow", "shadowType": "outer",
		"offset": map[string]any{"x": 0.0, "y": 4.0}, "blur": 8.0, "color": DefaultShadowColor,
	}
}

// ConvertEffect turns an effect into another kind, keeping what the two
// share: visibility, a shadow's offset, the colour of a shadow or noise, and
// the blur amount.
func ConvertEffect(effect any, kind string) map[string]any {
	out := NewEffect(kind)
	src, _ := effect.(map[string]any)
	from := EffectKind(effect)
	keep := func(key string) {
		if v, ok := src[key]; ok {
			out[key] = CloneValue(v)
		}
	}
	keep("enabled")
	colored := func(k string) bool { return IsShadowKind(k) || k == EffectNoise }
	if colored(from) && colored(kind) {
		keep("color")
	}
	if IsShadowKind(from) && IsShadowKind(kind) {
		keep("offset")
	}
	var amount any
	switch from {
	case EffectDropShadow, EffectInnerShadow:
		amount = src["blur"]
	case EffectLayerBlur, EffectBackgroundBlur:
		amount = src["radius"]
	}
	switch {
	case amount == nil:
	case IsShadowKind(kind):
		out["blur"] = amount
	case kind == EffectLayerBlur || kind == EffectBackgroundBlur:
		out["radius"] = amount
	}
	return out
}

// AddEffect is AddFill for an effect value.
func AddEffect(value, effect any) any { return AddFill(value, effect) }

// RemoveEffect drops effect i. Removing the last effect clears the value (nil).
func RemoveEffect(value any, i int) any { return RemoveFill(value, i) }

// ReplaceEffect is ReplaceFill for an effect value.
func ReplaceEffect(value any, i int, effect any) any { return ReplaceFill(value, i, effect) }

// UpdateEffect is UpdateFill for an effect value.
func UpdateEffect(value any, i int, fn func(effect map[string]any)) any {
	return UpdateFill(value, i, fn)
}

// SetEffectEnabled is SetPaintEnabled for an effect value.
func SetEffectEnabled(value any, i int, enabled bool) any {
	return SetPaintEnabled(value, i, enabled)
}

// ShadowFollowsShape reports whether n's shadows are cast by what it paints
// (its fills, stroke and glyphs, and for a group or bare frame its children)
// rather than by its box. A rectangle casts from its box, as does a frame with
// a fill or a stroke that paints. `spread` applies only to box shadows.
func (d *Document) ShadowFollowsShape(n *Node, t Theme) bool {
	switch n.Type {
	case "ellipse", "polygon", "path", "text", "icon", "group":
		return true
	case "frame":
		if len(ResolvePaints(nil, d, n.Value("fill"), t)) > 0 {
			return false
		}
		if n.Has("stroke") && d.StrokeWidth(n, t) > 0 {
			return !slices.ContainsFunc(ResolvePaints(nil, d, n.Value("stroke"), t), func(p Paint) bool { return p.HasColor })
		}
		return true
	}
	return false
}

// BlurSigma is the standard deviation of the Gaussian for a blur radius.
func BlurSigma(radius float64) float64 { return radius / 2 }
