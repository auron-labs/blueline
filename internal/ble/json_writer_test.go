package ble

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// Saved files must not change because the fast encoder wrote them: it has to
// agree with encoding/json byte for byte.
func TestAppendJSONMatchesEncodingJSON(t *testing.T) {
	values := []any{
		nil, true, false, 0, -7, 42,
		0.0, math.Copysign(0, -1), 1.0, -2.5, 123.456, 1e-6, 9.99e-7, 1e-7, 1.5e-9, 1e20, 1e21, 1.2e25, -3e-10, 5e-324, math.MaxFloat64, 0.1 + 0.2,
		"", "plain", `quote " backslash \ slash /`, "tab\tnew\nline\rcr\bbs\fff", "\x00\x01\x1f\x7f", "<a href=\"x\">&amp;</a>",
		"café ☕ 𝄞", "line\u2028para\u2029end", "bad \xff\xfe utf8 \xe2\x82", "$token.name",
		json.Number("12"), json.Number("-0.5e10"), json.Number(""),
		[]any{},
		[]any(nil),
		map[string]any{},
		map[string]any(nil),
		[]any{1.0, "two", nil, []any{true}, map[string]any{"z": 1.0, "a": []any{}}},
		map[string]any{"b": map[string]any{"y": "\n", "x": nil}, "a": []any{-0.5}, "é": 1e100},
	}
	// Long strings are read eight bytes at a time: every byte that is not
	// written as it is, at every place in those eight.
	const plain = "M12.5 40q3-4 6 1t-7 8.25z"
	for at := range len(plain) + 1 {
		for _, special := range []string{`"`, `\`, "\n", "\x00", "\x1f", "\x7f", "\x80", "\xff", "é", "\u2028", " ", "!", "#", "[", "]"} {
			values = append(values, plain[:at]+special+plain[at:])
		}
	}
	for _, dir := range []string{"../../fixtures"} {
		paths, _ := filepath.Glob(filepath.Join(dir, "*.ble"))
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			d, err := Parse(bytes.NewReader(data), dir)
			if err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			d.EachNode(func(n *Node) bool {
				for _, v := range n.Props() {
					values = append(values, v)
				}
				return true
			})
		}
	}
	for _, v := range values {
		var want bytes.Buffer
		enc := json.NewEncoder(&want)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			t.Fatal(err)
		}
		got, ok := appendJSON(nil, v)
		if !ok {
			t.Errorf("%#v: not encoded", v)
			continue
		}
		if string(got) != string(bytes.TrimSuffix(want.Bytes(), []byte("\n"))) {
			t.Errorf("%#v:\n got  %s\n want %s", v, got, want.Bytes())
		}
	}
}
