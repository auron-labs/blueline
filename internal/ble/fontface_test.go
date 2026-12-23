package ble

import "testing"

func TestFontFaceReadsCSSWeights(t *testing.T) {
	d := NewDocument()
	for raw, want := range map[any]int{"Bold": 700, "normal": 400, "600.0": 600, "650": 650, 300: 300, "heavy": 400} {
		n := &Node{ID: "t", Type: "text"}
		n.Set("fontWeight", raw)
		if got, _ := d.FontFace(n, nil); got != want {
			t.Errorf("fontWeight %v = %d, want %d", raw, got, want)
		}
	}
}
