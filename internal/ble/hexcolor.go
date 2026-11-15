package ble

// ParseHexColor reads #RGB, #RGBA, #RRGGBB or #RRGGBBAA into channel bytes;
// the leading # is optional and a missing alpha is opaque. It does not
// allocate, because every colour of every node passes through it on each paint.
func ParseHexColor(s string) (r, g, b, a uint8, ok bool) {
	if len(s) > 0 && s[0] == '#' {
		s = s[1:]
	}
	var v [4]uint8
	v[3] = 255
	switch len(s) {
	case 3, 4:
		for i := range len(s) {
			d, ok := hexDigit(s[i])
			if !ok {
				return 0, 0, 0, 0, false
			}
			v[i] = d * 17
		}
	case 6, 8:
		for i := 0; i < len(s); i += 2 {
			hi, ok1 := hexDigit(s[i])
			lo, ok2 := hexDigit(s[i+1])
			if !ok1 || !ok2 {
				return 0, 0, 0, 0, false
			}
			v[i/2] = hi<<4 | lo
		}
	default:
		return 0, 0, 0, 0, false
	}
	return v[0], v[1], v[2], v[3], true
}

func hexDigit(c byte) (uint8, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
