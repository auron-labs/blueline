package pen

// mesh.go: the geometry of a mesh gradient fill. The fill is a row-major grid
// of `columns` x `rows` vertices, each with a colour and a position in the box
// (normalised to 0..1). Neighbouring vertices are joined by cubic bezier edges
// whose control points are the vertices' handles, relative offsets that are
// worked out from the neighbours when a point does not give them. The edge
// vertices keep their default positions so the mesh always covers the box.

// PaintMeshGradientType is the paint type of a mesh gradient.
const PaintMeshGradientType = "mesh_gradient"

// MeshPoint is one vertex: its position and the handles the file gives for it.
// A nil handle is generated.
type MeshPoint struct {
	Pos                      Pt
	Left, Right, Top, Bottom *Pt
}

// MeshSpec is a mesh gradient's grid.
type MeshSpec struct {
	Columns, Rows int
	Points        []MeshPoint // row-major, Columns*Rows of them
}

// defaultMeshSize is the grid a new mesh gradient has.
const defaultMeshSize = 3

// maxMeshSize bounds a grid's columns and rows.
const maxMeshSize = 64

// Valid reports whether the grid has a vertex to paint between.
func (m MeshSpec) Valid() bool { return m.Columns >= 2 && m.Rows >= 2 }

// ReadMesh reads a mesh gradient paint. Missing or malformed points fall back
// to the regular grid.
func ReadMesh(paint map[string]any) MeshSpec {
	m := MeshSpec{Columns: meshCount(paint["columns"]), Rows: meshCount(paint["rows"])}
	m.Points = make([]MeshPoint, m.Columns*m.Rows)
	list, _ := paint["points"].([]any)
	if len(list) != len(m.Points) {
		list = nil
	}
	for i := range m.Points {
		if !m.Valid() {
			break
		}
		if list != nil {
			if p, ok := readMeshPoint(list[i]); ok {
				m.Points[i] = p
				continue
			}
		}
		m.Points[i] = MeshPoint{Pos: m.DefaultPosition(i)}
	}
	return m
}

func meshCount(v any) int {
	f, ok := Number(v)
	if !ok {
		return defaultMeshSize
	}
	return max(0, min(maxMeshSize, int(f)))
}

func readMeshPoint(v any) (MeshPoint, bool) {
	if pos, ok := readPt(v); ok {
		return MeshPoint{Pos: pos}, true
	}
	m, ok := v.(map[string]any)
	if !ok {
		return MeshPoint{}, false
	}
	pos, ok := readPt(m["position"])
	if !ok {
		return MeshPoint{}, false
	}
	p := MeshPoint{Pos: pos}
	for key, dst := range map[string]**Pt{"leftHandle": &p.Left, "rightHandle": &p.Right, "topHandle": &p.Top, "bottomHandle": &p.Bottom} {
		if h, ok := readPt(m[key]); ok {
			*dst = &h
		}
	}
	return p, true
}

func readPt(v any) (Pt, bool) {
	list, ok := v.([]any)
	if !ok || len(list) != 2 {
		return Pt{}, false
	}
	x, okX := Number(list[0])
	y, okY := Number(list[1])
	return Pt{x, y}, okX && okY
}

// DefaultPosition is where vertex i sits on the regular grid.
func (m MeshSpec) DefaultPosition(i int) Pt {
	return Pt{X: float64(i%m.Columns) / float64(m.Columns-1), Y: float64(i/m.Columns) / float64(m.Rows-1)}
}

// IsEdge reports whether vertex i is on the border of the grid.
func (m MeshSpec) IsEdge(i int) bool {
	col, row := i%m.Columns, i/m.Columns
	return col == 0 || row == 0 || col == m.Columns-1 || row == m.Rows-1
}

// MeshColors lists the vertex colours, one per vertex; a missing one is white.
func MeshColors(paint map[string]any, m MeshSpec) []any {
	colors := make([]any, m.Columns*m.Rows)
	list, _ := paint["colors"].([]any)
	for i := range colors {
		if i < len(list) && list[i] != nil {
			colors[i] = list[i]
		} else {
			colors[i] = "#FFFFFF"
		}
	}
	return colors
}

// handles returns vertex (col, row)'s bezier control offsets.
func (m MeshSpec) handles(col, row int) (left, right, top, bottom Pt) {
	at := func(c, r int) Pt { return m.Points[r*m.Columns+c].Pos }
	// A tangent runs between the neighbours either side of the vertex, a sixth
	// of that span for an inner vertex and a third of the way to the single
	// neighbour of an edge one.
	tangent := func(prev, next Pt, edge bool) Pt {
		if edge {
			return next.sub(prev).scale(1.0 / 3)
		}
		return next.sub(prev).scale(1.0 / 6)
	}
	p := m.Points[row*m.Columns+col]
	c0, c1 := max(col-1, 0), min(col+1, m.Columns-1)
	r0, r1 := max(row-1, 0), min(row+1, m.Rows-1)
	along := tangent(at(c0, row), at(c1, row), c1-c0 < 2)
	down := tangent(at(col, r0), at(col, r1), r1-r0 < 2)
	pick := func(given *Pt, generated Pt) Pt {
		if given != nil {
			return *given
		}
		return generated
	}
	return pick(p.Left, along.scale(-1)), pick(p.Right, along), pick(p.Top, down.scale(-1)), pick(p.Bottom, down)
}

func bezier(a, b, c, d Pt, t float64) Pt {
	u := 1 - t
	return a.scale(u * u * u).add(b.scale(3 * u * u * t)).add(c.scale(3 * u * t * t)).add(d.scale(t * t * t))
}

// MeshCell is the patch between four neighbouring vertices.
type MeshCell struct {
	a, b, c, d  Pt // top-left, top-right, bottom-right, bottom-left
	top, bot    [4]Pt
	left, right [4]Pt
	idx         [4]int
}

// Cell returns the patch whose top-left vertex is (col, row).
func (m MeshSpec) Cell(col, row int) MeshCell {
	ia, ib := row*m.Columns+col, row*m.Columns+col+1
	id, ic := (row+1)*m.Columns+col, (row+1)*m.Columns+col+1
	pa, pb, pc, pd := m.Points[ia].Pos, m.Points[ib].Pos, m.Points[ic].Pos, m.Points[id].Pos
	_, ra, _, ba := m.handles(col, row)
	lb, _, _, bb := m.handles(col+1, row)
	_, rd, td, _ := m.handles(col, row+1)
	lc, _, tc, _ := m.handles(col+1, row+1)
	return MeshCell{
		a: pa, b: pb, c: pc, d: pd,
		top:   [4]Pt{pa, pa.add(ra), pb.add(lb), pb},
		bot:   [4]Pt{pd, pd.add(rd), pc.add(lc), pc},
		left:  [4]Pt{pa, pa.add(ba), pd.add(td), pd},
		right: [4]Pt{pb, pb.add(bb), pc.add(tc), pc},
		idx:   [4]int{ia, ib, ic, id},
	}
}

// Vertices are the indices of the cell's corners: top-left, top-right,
// bottom-right, bottom-left.
func (c MeshCell) Vertices() [4]int { return c.idx }

// At is the point of the patch at u across and v down, both 0..1: a Coons
// patch over the four bezier edges.
func (c MeshCell) At(u, v float64) Pt {
	top := bezier(c.top[0], c.top[1], c.top[2], c.top[3], u)
	bot := bezier(c.bot[0], c.bot[1], c.bot[2], c.bot[3], u)
	left := bezier(c.left[0], c.left[1], c.left[2], c.left[3], v)
	right := bezier(c.right[0], c.right[1], c.right[2], c.right[3], v)
	corners := c.a.scale((1 - u) * (1 - v)).add(c.b.scale(u * (1 - v))).add(c.d.scale((1 - u) * v)).add(c.c.scale(u * v))
	return top.scale(1 - v).add(bot.scale(v)).add(left.scale(1 - u)).add(right.scale(u)).sub(corners)
}

// NewMeshGradient is a mesh gradient with a regular three by three grid.
// color, when given, colours the top-left vertex.
func NewMeshGradient(color any) map[string]any {
	palette := []any{
		"#FF8A5B", "#E5446D", "#7A5AF8",
		"#FFC857", "#F06292", "#5B8DEF",
		"#FFE29A", "#B388FF", "#3DDBD9",
	}
	if color != nil {
		palette[0] = color
	}
	m := MeshSpec{Columns: defaultMeshSize, Rows: defaultMeshSize}
	points := make([]any, len(palette))
	for i := range points {
		points[i] = ptValue(m.DefaultPosition(i))
	}
	return map[string]any{"type": PaintMeshGradientType, "columns": float64(m.Columns), "rows": float64(m.Rows), "colors": palette, "points": points}
}

func ptValue(p Pt) []any { return []any{round4(p.X), round4(p.Y)} }

// ResizeMesh changes the grid to columns x rows on the regular layout. Each
// new vertex takes the colour of the old vertex at the same place in the grid,
// so token bindings survive.
func ResizeMesh(paint map[string]any, columns, rows int) {
	old := ReadMesh(paint)
	colors := MeshColors(paint, old)
	columns, rows = max(2, min(maxMeshSize, columns)), max(2, min(maxMeshSize, rows))
	next := MeshSpec{Columns: columns, Rows: rows}
	nextColors := make([]any, columns*rows)
	points := make([]any, columns*rows)
	for i := range nextColors {
		pos := next.DefaultPosition(i)
		col := int(pos.X*float64(old.Columns-1) + 0.5)
		row := int(pos.Y*float64(old.Rows-1) + 0.5)
		nextColors[i] = colors[row*old.Columns+col]
		points[i] = ptValue(pos)
	}
	paint["columns"], paint["rows"] = float64(columns), float64(rows)
	paint["colors"], paint["points"] = nextColors, points
}

// SetMeshPoint moves vertex i to pos (normalised, kept in the box), keeping
// its handles. Edge vertices keep their place.
func SetMeshPoint(paint map[string]any, i int, pos Pt) {
	m := ReadMesh(paint)
	if i < 0 || i >= len(m.Points) || m.IsEdge(i) {
		return
	}
	points := make([]any, len(m.Points))
	for k := range points {
		points[k] = meshPointValue(paint, m, k)
	}
	pos = Pt{max(0, min(1, pos.X)), max(0, min(1, pos.Y))}
	if obj, ok := points[i].(map[string]any); ok {
		obj["position"] = ptValue(pos)
	} else {
		points[i] = ptValue(pos)
	}
	paint["points"] = points
}

// meshPointValue is vertex k as stored in the paint, or its default.
func meshPointValue(paint map[string]any, m MeshSpec, k int) any {
	if list, _ := paint["points"].([]any); len(list) == len(m.Points) {
		return CloneValue(list[k])
	}
	return ptValue(m.Points[k].Pos)
}

// SetMeshColor writes the colour of vertex i.
func SetMeshColor(paint map[string]any, i int, color any) {
	colors := MeshColors(paint, ReadMesh(paint))
	if i < 0 || i >= len(colors) {
		return
	}
	colors[i] = color
	paint["colors"] = colors
}
