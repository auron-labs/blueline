package ble

// values.go: property values as JSON trees of maps, slices and scalars, and
// the one rule for when two of them are equal.

import (
	"blueline/internal/rgba"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// CloneValue deep-copies a property value's maps and slices; scalars are
// returned unchanged.
func CloneValue(v any) any {
	return rewriteValue("", v, func(_ string, v any) any { return v })
}

// rewriteValue copies v bottom-up: fn receives every scalar, and every map and
// slice once their contents are rewritten, with the key it sits under ("" at
// the top and the slice's key for its items), and returns what to keep.
func rewriteValue(key string, v any, fn func(key string, v any) any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = rewriteValue(k, item, fn)
		}
		return fn(key, out)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = rewriteValue(key, item, fn)
		}
		return fn(key, out)
	}
	return fn(key, v)
}

// anyValue reports whether fn holds for v or anything inside it, visiting
// maps and slices before their contents.
func anyValue(v any, fn func(v any) bool) bool {
	if fn(v) {
		return true
	}
	switch v := v.(type) {
	case map[string]any:
		for _, item := range v {
			if anyValue(item, fn) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if anyValue(item, fn) {
				return true
			}
		}
	}
	return false
}

// sameValue reports whether two property values are equal as JSON: objects
// by their keys whatever their order, and numbers by value, so a decoded
// json.Number("8") equals the float64(8) an edit wrote. Comparing values with
// reflect.DeepEqual or by their encoding gets that wrong.
func sameValue(a, b any) bool { return bytes.Equal(canonicalJSON(a), canonicalJSON(b)) }

// canonicalJSON is v in the JSON form hashing compares: object keys sorted
// and every numeric representation reduced to float64, so 1, 1.0 and
// json.Number("1.00") hash alike while absence, null, strings and booleans
// remain distinct.
func canonicalJSON(v any) []byte {
	return appendCanonicalJSON(nil, v)
}

func appendCanonicalJSON(dst []byte, v any) []byte {
	if n, ok := v.(json.Number); ok && canonicalDecimal(string(n)) {
		return append(dst, n...)
	}
	if f, ok := Number(v); ok {
		return strconv.AppendFloat(dst, f, 'g', -1, 64)
	}
	switch value := v.(type) {
	case nil:
		return append(dst, "null"...)
	case bool:
		return strconv.AppendBool(dst, value)
	case string:
		return appendJSONString(dst, value)
	case json.Number:
		// One that is not a number keeps its text.
		return appendJSONString(dst, value.String())
	case map[string]any:
		dst = append(dst, '{')
		for i, key := range slices.Sorted(maps.Keys(value)) {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendJSONString(dst, key)
			dst = append(dst, ':')
			dst = appendCanonicalJSON(dst, value[key])
		}
		return append(dst, '}')
	case []any:
		dst = append(dst, '[')
		for i, item := range value {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = appendCanonicalJSON(dst, item)
		}
		return append(dst, ']')
	default:
		// Documents parsed from JSON contain only the cases above. Typed values
		// from programmatic edits become generic JSON values here.
		raw, err := json.Marshal(v)
		if err != nil {
			return appendJSONString(dst, fmt.Sprintf("unserializable:%T:%v", v, v))
		}
		var decoded any
		if err := decodeJSON(raw, &decoded); err != nil {
			return appendJSONString(dst, fmt.Sprint(v))
		}
		return appendCanonicalJSON(dst, decoded)
	}
}

// decodeJSON decodes data, which must hold one JSON value, keeping numbers as
// json.Number so they round-trip as written.
func decodeJSON(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("decode JSON: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("unexpected data after the JSON value")
	}
	return nil
}

func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// tokenValue is raw as a token of type typ stores it, or false when raw is not
// one: colours become normalised hex and numbers must be finite.
func tokenValue(typ string, raw any) (any, bool) {
	switch typ {
	case "number":
		number, ok := Number(raw)
		return raw, ok && finite(number)
	case "boolean":
		_, ok := raw.(bool)
		return raw, ok
	case "string":
		_, ok := raw.(string)
		return raw, ok
	case "color":
		if text, ok := raw.(string); ok {
			if color, ok := rgba.NormalizeHex(text); ok {
				return color, true
			}
		}
	}
	return nil, false
}

// canonicalDecimal reports whether s is already what formatting its float64
// value gives: a short plain decimal without redundant zeros.
func canonicalDecimal(s string) bool {
	s = strings.TrimPrefix(s, "-")
	whole, fraction, hasFraction := strings.Cut(s, ".")
	if whole == "" || len(whole) > 6 || len(whole) > 1 && whole[0] == '0' {
		return false
	}
	if hasFraction && (fraction == "" || len(fraction) > 9 || fraction[len(fraction)-1] == '0' || whole == "0" && fraction[0] == '0') {
		return false
	}
	for i := range len(whole) {
		if whole[i] < '0' || whole[i] > '9' {
			return false
		}
	}
	for i := range len(fraction) {
		if fraction[i] < '0' || fraction[i] > '9' {
			return false
		}
	}
	return true
}
