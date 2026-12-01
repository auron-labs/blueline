package session

import (
	"blueline/internal/benchdoc"
	"blueline/internal/ble"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A layer that only moved keeps the findings it had; the session's findings
// must still be what checking the design afresh finds, overlap included.
func TestFindingsAfterMovesMatchAFreshCheck(t *testing.T) {
	paths, err := benchdoc.MultiScreen(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(paths.Design)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ble.Parse(strings.NewReader(string(data)), filepath.Dir(paths.Design))
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	if len(s.CheckFindings()) == 0 {
		t.Fatal("the fixture has no findings to keep")
	}
	s1 := doc.Find("s1")
	x1, _ := s1.Num("x")
	y1, _ := s1.Num("y")
	for i, at := range [][2]float64{{10, 20}, {x1 + 15, y1 + 30}, {-400.5, 7.25}, {x1, y1}} {
		screen := doc.Find("s0")
		if err := s.WS.EditSimple("Move", func(*ble.Document) { screen.Set("x", at[0]); screen.Set("y", at[1]) }); err != nil {
			t.Fatal(err)
		}
		if !s.WS.MovedOnly(screen) {
			t.Fatalf("move %d was not seen as a move", i)
		}
		got, want := s.CheckFindings(), New(doc).CheckFindings()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("after move %d the session has %d findings, a fresh check %d", i, len(got), len(want))
		}
		if i == 1 && !hasKind(got, ble.FindingOverlap) {
			t.Fatal("moving a screen onto another did not report the overlap")
		}
	}
}

// Moving a layer whose position is a token to a literal is not just a move:
// the token's finding goes.
func TestMovingOffAMissingTokenDropsItsFinding(t *testing.T) {
	doc, err := ble.Parse(strings.NewReader(`{"version":"1","children":[
		{"id":"a","type":"frame","x":"$nowhere","y":0,"width":10,"height":10}]}`), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := New(doc)
	if !hasKind(s.CheckFindings(), ble.FindingMissingToken) {
		t.Fatal("no finding for the missing token")
	}
	if err := s.WS.EditSimple("Move", func(d *ble.Document) { d.Find("a").Set("x", 40.) }); err != nil {
		t.Fatal(err)
	}
	if hasKind(s.CheckFindings(), ble.FindingMissingToken) {
		t.Fatal("the missing token's finding outlived the token")
	}
}

func hasKind(findings []ble.BindingFinding, kind string) bool {
	for _, f := range findings {
		if f.Kind == kind {
			return true
		}
	}
	return false
}
