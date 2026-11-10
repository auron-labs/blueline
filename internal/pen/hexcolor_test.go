package pen

import "testing"

func TestParseHexColor(t *testing.T) {
	cases := []struct {
		in         string
		r, g, b, a uint8
		ok         bool
	}{
		{"#fa0", 0xff, 0xaa, 0x00, 255, true},
		{"#fa08", 0xff, 0xaa, 0x00, 0x88, true},
		{"#FFAA00", 0xff, 0xaa, 0x00, 255, true},
		{"ffaa0080", 0xff, 0xaa, 0x00, 0x80, true},
		{"#ffaa0", 0, 0, 0, 0, false},
		{"#gg0000", 0, 0, 0, 0, false},
		{"", 0, 0, 0, 0, false},
	}
	for _, c := range cases {
		r, g, b, a, ok := ParseHexColor(c.in)
		if r != c.r || g != c.g || b != c.b || a != c.a || ok != c.ok {
			t.Errorf("ParseHexColor(%q) = %d %d %d %d %v", c.in, r, g, b, a, ok)
		}
	}
	if n := testing.AllocsPerRun(100, func() { ParseHexColor("#12345678") }); n != 0 {
		t.Errorf("ParseHexColor allocates %v times", n)
	}
}
