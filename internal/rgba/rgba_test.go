package rgba

import (
	"math"
	"testing"
)

func TestParseHex(t *testing.T) {
	cases := []struct {
		in   string
		want Color
		ok   bool
	}{
		{"#fa0", Color{0xff, 0xaa, 0x00, 255}, true},
		{"#fa08", Color{0xff, 0xaa, 0x00, 0x88}, true},
		{"#FFAA00", Color{0xff, 0xaa, 0x00, 255}, true},
		{"ffaa0080", Color{0xff, 0xaa, 0x00, 0x80}, true},
		{"#ffaa0", Color{}, false},
		{"#gg0000", Color{}, false},
		{"", Color{}, false},
	}
	for _, c := range cases {
		if got, ok := ParseHex(c.in); got != c.want || ok != c.ok {
			t.Errorf("ParseHex(%q) = %v %v", c.in, got, ok)
		}
	}
	if n := testing.AllocsPerRun(100, func() { ParseHex("#12345678") }); n != 0 {
		t.Errorf("ParseHex allocates %v times", n)
	}
}

func TestNormalizeHex(t *testing.T) {
	for in, want := range map[string]string{
		"#abc":      "#AABBCC",
		"#abcd":     "#AABBCCDD",
		"#11223380": "#11223380",
		"#112233ff": "#112233",
	} {
		if got, ok := NormalizeHex(in); !ok || got != want {
			t.Errorf("NormalizeHex(%q) = %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"abc", "", "#12", "$accent"} {
		if got, ok := NormalizeHex(in); ok {
			t.Errorf("NormalizeHex(%q) = %q", in, got)
		}
	}
}

func TestParseCSS(t *testing.T) {
	for in, want := range map[string]string{
		"#abc":                            "#AABBCC",
		"#11223380":                       "#11223380",
		"rgb(255, 0, 0)":                  "#FF0000",
		"rgb(0 128 255 / 50%)":            "#0080FF80",
		"hsl(0 100% 50%)":                 "#FF0000",
		"hsla(120, 100%, 25%, 1)":         "#008000",
		"222.2 84% 4.9%":                  "#020817",
		"oklch(62.8% 0.2577 29.23)":       "#FF0000",
		"oklch(1 0 0)":                    "#FFFFFF",
		"oklch(0 0 0 / 0.5)":              "#00000080",
		"oklab(0.7 -0.155885 0.09 / 0.2)": "#28BC5E33",
		"color(srgb 0.157304 0.737493 0.36709 / 0.2)": "#28BC5E33",
		"oklab(1 0 0)": "#FFFFFF",
		"white":        "#FFFFFF",
		// Angle units other than deg and the hwb(), lab() and lch() forms.
		"hsl(0.5turn 100% 50%)": "#00FFFF",
		"hwb(120 0% 50%)":       "#008000",
		"lab(50% 40 59.5)":      "#BF5700",
	} {
		if got, ok := ParseCSS(in); !ok || got.Hex() != want {
			t.Errorf("%q = %q (%v), want %q", in, got.Hex(), ok, want)
		}
	}
	for _, in := range []string{"", "red", "12px", "rgb(1,2)", "#12", "color-mix(in srgb, red, blue)", "color(display-p3 1 0 0)"} {
		if got, ok := ParseCSS(in); ok {
			t.Errorf("%q parsed as %q", in, got.Hex())
		}
	}
}

func TestOKLCH(t *testing.T) {
	l, c, h := Color{255, 0, 0, 255}.OKLCH()
	if math.Abs(l-0.628) > 0.001 || math.Abs(c-0.2577) > 0.001 || math.Abs(h-29.23) > 0.1 {
		t.Errorf("red = %v %v %v, want oklch(0.628 0.2577 29.23)", l, c, h)
	}
}

func TestContrast(t *testing.T) {
	if got := Contrast(Color{0, 0, 0, 255}, Color{255, 255, 255, 255}); math.Abs(got-21) > 1e-9 {
		t.Errorf("black on white = %v, want 21", got)
	}
	half := Color{0, 0, 0, 128}.Over(Color{255, 255, 255, 255})
	if half != (Color{127, 127, 127, 255}) {
		t.Errorf("half black over white = %v", half)
	}
}
