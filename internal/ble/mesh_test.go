package ble

import (
	"math"
	"testing"
)

func TestMeshPatchPassesThroughItsVertices(t *testing.T) {
	paint := newMeshGradient("#112233")
	SetMeshPoint(paint, 4, Point{0.6, 0.35})
	m := ReadMesh(paint)
	cell := m.Cell(0, 0)
	for _, c := range []struct {
		u, v float64
		want Point
	}{{0, 0, m.Points[0].Pos}, {1, 0, m.Points[1].Pos}, {0, 1, m.Points[3].Pos}, {1, 1, m.Points[4].Pos}} {
		if got := cell.At(c.u, c.v); math.Hypot(got.X-c.want.X, got.Y-c.want.Y) > 1e-9 {
			t.Errorf("patch at (%v,%v) = %v, want %v", c.u, c.v, got, c.want)
		}
	}
}

func TestRegularMeshStaysOnTheGrid(t *testing.T) {
	m := ReadMesh(newMeshGradient(nil))
	got := m.Cell(1, 1).At(0.5, 0.5)
	if math.Hypot(got.X-0.75, got.Y-0.75) > 1e-9 {
		t.Errorf("middle of the last cell = %v, want (0.75, 0.75)", got)
	}
}

func TestExplicitHandlesBendTheEdge(t *testing.T) {
	paint := newMeshGradient(nil)
	paint["points"].([]any)[4] = map[string]any{"position": []any{0.5, 0.5}, "leftHandle": []any{-0.3, 0.2}}
	m := ReadMesh(paint)
	if h := m.Points[4].Left; h == nil || h.X != -0.3 || h.Y != 0.2 {
		t.Fatalf("handle = %v", h)
	}
	if got := m.Cell(0, 1).At(0.5, 0); math.Abs(got.Y-0.5) < 1e-6 {
		t.Error("a handle left the edge straight")
	}
}

func TestMeshEditsKeepEdgesAndBindings(t *testing.T) {
	paint := newMeshGradient(nil)
	SetMeshColor(paint, 4, "$brand")
	SetMeshPoint(paint, 0, Point{0.4, 0.4}) // an edge vertex
	if p := ReadMesh(paint).Points[0].Pos; p != (Point{0, 0}) {
		t.Errorf("edge vertex moved to %v", p)
	}
	SetMeshPoint(paint, 4, Point{2, -1})
	if p := ReadMesh(paint).Points[4].Pos; p != (Point{1, 0}) {
		t.Errorf("vertex left the box: %v", p)
	}

	ResizeMesh(paint, 5, 2)
	m := ReadMesh(paint)
	colors := MeshColors(paint, m)
	if m.Columns != 5 || m.Rows != 2 || len(colors) != 10 || len(m.Points) != 10 {
		t.Fatalf("grid %dx%d, %d colours, %d points", m.Columns, m.Rows, len(colors), len(m.Points))
	}
	if m.Points[4].Pos != (Point{1, 0}) || m.Points[5].Pos != (Point{0, 1}) {
		t.Errorf("points are not regular: %v", m.Points)
	}
}

func TestConvertingToAMeshKeepsTheColour(t *testing.T) {
	paint := ConvertPaint("#336699", PaintMeshGradientType).(map[string]any)
	if MeshColors(paint, ReadMesh(paint))[0] != "#336699" {
		t.Errorf("colours = %v", paint["colors"])
	}
	if back := ConvertPaint(paint, PaintColorType).(map[string]any); back["color"] != "#336699" {
		t.Errorf("back to solid = %v", back)
	}
}
