package session

import (
	"blueline/internal/ble"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScriptNode covers declared inputs, isolated run,
// generated children, error surfacing, and convert-to-layers undo.
func TestScriptNode(t *testing.T) {
	f, err := os.Open("../../fixtures/script-node.ble")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	abs, _ := filepath.Abs("../../fixtures")
	d, err := ble.Parse(f, abs)
	if err != nil {
		t.Fatal(err)
	}
	s := New(d)

	var sn *ble.Expanded
	for _, r := range s.Layout().Roots {
		if r.Node.Type == "script" {
			sn = r
		}
	}
	if sn == nil {
		t.Fatal("no script node")
	}
	if len(sn.Children) != 3 {
		t.Fatalf("generator produced %d kids", len(sn.Children))
	}
	if b, ok := s.Layout().Boxes.Get(sn.Children[2]); !ok || b.Y <= 0 {
		t.Fatalf("generated kid layout wrong: %v", b)
	}
	// Inputs flow through: count=3 honored; a rerun with different
	// inputs regenerates.
	sn.Node.Set("inputs", map[string]any{"count": 2, "label": "X"})
	s.InvalidateLayout()
	sn = s.Layout().Roots[0]
	if len(sn.Children) != 2 {
		t.Fatalf("inputs rerun produced %d", len(sn.Children))
	}

	// Convert to layers: one undoable transaction.
	before := s.Layout().Roots[0].Node.Type
	if err := s.WS.ConvertScript(s.Layout().Roots[0].Node, s.Measurer()); err != nil {
		t.Fatal(err)
	}
	s.InvalidateLayout()
	if g := s.Layout().Roots[0].Node; g.Type != "group" || len(g.Children()) != 2 {
		t.Fatalf("converted: %s kids=%d", g.Type, len(g.Children()))
	}
	s.WS.Undo()
	s.InvalidateLayout()
	if s.Layout().Roots[0].Node.Type != before {
		t.Fatalf("undo did not restore script node: %s", s.Layout().Roots[0].Node.Type)
	}
}

// TestScriptErrors covers containment of missing file,
// infinite loop, and no-host-access errors surface without mutating
// the document.
func TestScriptErrors(t *testing.T) {
	dir := t.TempDir()
	d := ble.NewDocument()
	d.SetDir(dir)
	s := New(d)

	mk := func(uri string) *ble.Expanded {
		n := ble.NewNode(d.NewID("s"), "script", map[string]any{
			"x": 0.0, "y": 0.0, "width": 100.0, "height": 100.0, "scriptUri": uri,
		})
		d.AddChild(nil, n)
		s.InvalidateLayout()
		return s.FindPath(s.Layout().Roots[len(s.Layout().Roots)-1].Path())
	}
	e := mk("nope.ts")
	if e.ScriptError == nil {
		t.Fatal("missing file should error")
	}
	_ = os.WriteFile(filepath.Join(dir, "loop.ts"), []byte(`export default { generate() { for(;;){} } }`), 0o644)
	e = mk("loop.ts")
	if e.ScriptError == nil || !strings.Contains(e.ScriptError.Error(), "limit") {
		t.Fatalf("loop not contained: %v", e.ScriptError)
	}
	_ = os.WriteFile(filepath.Join(dir, "io.ts"), []byte(`export default { generate() { return {children: fetch('x')} } }`), 0o644)
	e = mk("io.ts")
	if e.ScriptError == nil {
		t.Fatal("fetch must not exist in the sandbox")
	}
	if err := d.Validate(); err != nil {
		t.Fatalf("doc invalid after script errors: %v", err)
	}
}
