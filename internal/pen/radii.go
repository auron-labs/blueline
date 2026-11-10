package pen

// CornerRadii resolves cornerRadius (uniform or [4]) as the largest radius
// and the per-corner values.
func (d *Document) CornerRadii(n *Node, t Theme) (float64, [4]float64, bool) {
	raw, ok := n.Props["cornerRadius"]
	if !ok {
		return 0, [4]float64{}, false
	}
	v, err := d.Eval(raw, t)
	if err != nil {
		return 0, [4]float64{}, false
	}
	if f, ok := Number(v); ok {
		return f, [4]float64{f, f, f, f}, true
	}
	if list, ok := v.([]any); ok && len(list) == 4 {
		var r [4]float64
		for i, x := range list {
			value, err := d.Eval(x, t)
			if err != nil {
				return 0, [4]float64{}, false
			}
			f, _ := Number(value)
			r[i] = f
		}
		m := r[0]
		for _, x := range r[1:] {
			if x > m {
				m = x
			}
		}
		return m, r, true
	}
	return 0, [4]float64{}, false
}
