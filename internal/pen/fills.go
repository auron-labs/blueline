package pen

// fills.go: edits to a node's `fill` property as a list of paints. A fill is
// one paint or a list of them painted in order, so the last entry is on top.
// Every function takes the raw property value and returns a new one, leaving
// its input untouched. A single paint stays a single paint until a second one
// is added.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Paint types an editor can create and convert between.
const (
	PaintColorType    = "color"
	PaintGradientType = "gradient"
	PaintImageType    = "image"
)

// BlendModes are the schema's blend modes in the order a menu lists them; the
// first is the default.
var BlendModes = []string{
	"normal", "darken", "multiply", "linearBurn", "colorBurn",
	"light", "screen", "linearDodge", "colorDodge",
	"overlay", "softLight", "hardLight",
	"difference", "exclusion",
	"hue", "saturation", "color", "luminosity",
}

// PaintBlendMode is how the paint composites with what is beneath it. A paint
// without a mode, or with one the schema does not define, is normal.
func PaintBlendMode(paint any) string {
	m, _ := paint.(map[string]any)
	mode, _ := m["blendMode"].(string)
	if !slices.Contains(BlendModes, mode) {
		return BlendModes[0]
	}
	return mode
}

// SetPaintBlendMode writes the blend mode of paint i; normal drops the key,
// since it is the default.
func SetPaintBlendMode(value any, i int, mode string) any {
	return UpdateFill(value, i, func(paint map[string]any) {
		if mode == BlendModes[0] {
			delete(paint, "blendMode")
		} else {
			paint["blendMode"] = mode
		}
	})
}

// FillList returns the paints of a fill value in painting order.
func FillList(value any) []any {
	switch value := value.(type) {
	case nil:
		return nil
	case []any:
		return value
	}
	return []any{value}
}

// PaintType names a paint's type: a bare colour string or an object without a
// type is a colour.
func PaintType(paint any) string {
	m, ok := paint.(map[string]any)
	if !ok {
		return PaintColorType
	}
	if t, _ := m["type"].(string); t != "" {
		return t
	}
	return PaintColorType
}

// PaintEnabled reports whether the paint is painted.
func PaintEnabled(paint any) bool {
	m, ok := paint.(map[string]any)
	if !ok {
		return true
	}
	enabled, ok := m["enabled"].(bool)
	return !ok || enabled
}

// PaintObject returns the paint as an editable object, converting a bare
// colour string to {"type":"color"}.
func PaintObject(paint any) map[string]any {
	if m, ok := CloneValue(paint).(map[string]any); ok {
		return m
	}
	return map[string]any{"type": PaintColorType, "color": paint}
}

// AddFill puts a paint on top of a fill value.
func AddFill(value, paint any) any {
	switch value := CloneValue(value).(type) {
	case nil:
		return paint
	case []any:
		return append(value, paint)
	default:
		return []any{value, paint}
	}
}

// RemoveFill drops paint i. Removing the last paint clears the fill (nil).
func RemoveFill(value any, i int) any {
	list := FillList(CloneValue(value))
	if i < 0 || i >= len(list) {
		return value
	}
	list = append(list[:i], list[i+1:]...)
	if len(list) == 0 {
		return nil
	}
	if _, wasList := value.([]any); !wasList {
		return list[0]
	}
	return list
}

// MoveFill moves paint i to index to.
func MoveFill(value any, i, to int) any {
	list := FillList(CloneValue(value))
	if i < 0 || i >= len(list) || to < 0 || to >= len(list) || i == to {
		return value
	}
	paint := list[i]
	list = append(list[:i], list[i+1:]...)
	list = append(list[:to], append([]any{paint}, list[to:]...)...)
	return list
}

// ReplaceFill swaps paint i for another.
func ReplaceFill(value any, i int, paint any) any {
	list := FillList(CloneValue(value))
	if i < 0 || i >= len(list) {
		return value
	}
	list[i] = paint
	if _, wasList := value.([]any); !wasList {
		return list[0]
	}
	return list
}

// UpdateFill applies fn to paint i as an object.
func UpdateFill(value any, i int, fn func(paint map[string]any)) any {
	list := FillList(value)
	if i < 0 || i >= len(list) {
		return value
	}
	paint := PaintObject(list[i])
	fn(paint)
	return ReplaceFill(value, i, paint)
}

// SetPaintEnabled shows or hides paint i. Showing drops the flag, since a
// paint is enabled unless it says otherwise.
func SetPaintEnabled(value any, i int, enabled bool) any {
	return UpdateFill(value, i, func(paint map[string]any) {
		if enabled {
			delete(paint, "enabled")
		} else {
			paint["enabled"] = false
		}
	})
}

// NewGradient is a top-to-bottom linear gradient from color to transparent.
func NewGradient(color any) map[string]any {
	end := any("#FFFFFF00")
	if s, ok := color.(string); ok {
		if rgb, ok := hexRGB(s); ok {
			end = "#" + rgb + "00"
		}
	}
	if color == nil {
		color = "#D9D9D9"
	}
	return map[string]any{
		"type": PaintGradientType, "gradientType": "linear", "rotation": 180.0,
		"colors": []any{
			map[string]any{"color": color, "position": 0.0},
			map[string]any{"color": end, "position": 1.0},
		},
	}
}

// ConvertPaint turns a paint into another type, carrying over its colour
// where there is one and the settings every paint shares.
func ConvertPaint(paint any, to string) any {
	if PaintType(paint) == to {
		return paint
	}
	var out map[string]any
	switch to {
	case PaintGradientType:
		out = NewGradient(paintColorOf(paint))
	case PaintImageType:
		out = map[string]any{"type": PaintImageType, "mode": "cover"}
	case PaintMeshGradientType:
		out = NewMeshGradient(paintColorOf(paint))
	default:
		color := paintColorOf(paint)
		if color == nil {
			color = "#D9D9D9"
		}
		out = map[string]any{"type": PaintColorType, "color": color}
	}
	if src, ok := paint.(map[string]any); ok {
		for _, key := range []string{"enabled", "blendMode"} {
			if v, ok := src[key]; ok {
				out[key] = v
			}
		}
		if v, ok := src["opacity"]; ok && to != PaintColorType {
			out["opacity"] = v
		}
	}
	return out
}

// paintColorOf is a paint's colour: a gradient's first stop, an image's none.
func paintColorOf(paint any) any {
	m, ok := paint.(map[string]any)
	if !ok || PaintType(m) == PaintColorType {
		return PaintColor(paint)
	}
	stops, _ := m["colors"].([]any)
	if len(stops) == 0 {
		return nil
	}
	if PaintType(m) == PaintMeshGradientType {
		return stops[0]
	}
	stop, _ := stops[0].(map[string]any)
	return stop["color"]
}

// PaintOpacity reads a paint's opacity: the alpha of a literal colour, the
// opacity of a gradient or image. ok is false when it cannot be edited, as for
// a colour bound to a token.
func PaintOpacity(paint any) (opacity float64, ok bool) {
	if PaintType(paint) == PaintColorType {
		color, isString := PaintColor(paint).(string)
		if !isString {
			return 1, false
		}
		return ColorAlpha(color)
	}
	raw := paint.(map[string]any)["opacity"]
	if raw == nil {
		return 1, true
	}
	opacity, ok = Number(raw)
	return opacity, ok
}

// SetPaintColor replaces the colour of solid paint i, keeping a bare colour
// string bare.
func SetPaintColor(value any, i int, color any) any {
	list := FillList(value)
	if i < 0 || i >= len(list) {
		return value
	}
	if _, bare := list[i].(string); bare {
		return ReplaceFill(value, i, color)
	}
	return UpdateFill(value, i, func(paint map[string]any) { paint["color"] = color })
}

// SetPaintOpacity writes the opacity of paint i, as alpha for a literal colour.
func SetPaintOpacity(value any, i int, opacity float64) any {
	opacity = max(0, min(1, opacity))
	if list := FillList(value); i >= 0 && i < len(list) {
		if color, bare := list[i].(string); bare {
			if c, ok := WithColorAlpha(color, opacity); ok {
				return ReplaceFill(value, i, c)
			}
			return value
		}
	}
	return UpdateFill(value, i, func(paint map[string]any) {
		if PaintType(paint) != PaintColorType {
			paint["opacity"] = round4(opacity)
			return
		}
		if color, ok := paint["color"].(string); ok {
			if c, ok := WithColorAlpha(color, opacity); ok {
				paint["color"] = c
			}
		}
	})
}

// hexRGB returns the six hex digits of #RGB, #RRGGBB or #RRGGBBAA.
func hexRGB(s string) (string, bool) {
	s = strings.TrimPrefix(s, "#")
	switch len(s) {
	case 3:
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	case 6, 8:
		s = s[:6]
	default:
		return "", false
	}
	_, err := strconv.ParseUint(s, 16, 32)
	return strings.ToUpper(s), err == nil
}

// ColorAlpha reads the alpha of a literal hex colour.
func ColorAlpha(color string) (float64, bool) {
	rgb, ok := hexRGB(color)
	if !ok {
		return 0, false
	}
	hex := strings.TrimPrefix(color, "#")
	if len(hex) != 8 {
		return 1, rgb != ""
	}
	a, err := strconv.ParseUint(hex[6:], 16, 8)
	return round4(float64(a) / 255), err == nil
}

// WithColorAlpha sets the alpha of a literal hex colour; ok is false for
// anything else, such as a token reference.
func WithColorAlpha(color string, alpha float64) (string, bool) {
	rgb, ok := hexRGB(color)
	if !ok {
		return color, false
	}
	alpha = max(0, min(1, alpha))
	if alpha == 1 {
		return "#" + rgb, true
	}
	return fmt.Sprintf("#%s%02X", rgb, int(alpha*255+0.5)), true
}
