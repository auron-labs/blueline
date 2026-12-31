package ble

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const stressDoc = `{"version":"1","themes":{"mode":["light","dark"]},"variables":{"gap":{"type":"number","value":8}},"children":[
	{"id":"comp","type":"frame","reusable":true,"width":100,"height":40,"children":[{"id":"label","type":"text","content":"Hi"},{"id":"icon","type":"rectangle","width":4}]},
	{"id":"s1","type":"frame","x":0,"y":0,"width":300,"height":300,"children":[
		{"id":"card","type":"frame","width":100,"height":100,"children":[
			{"id":"t1","type":"text","content":"A"},
			{"id":"r1","type":"rectangle","width":4,"height":4,"meta":{"a":{"b":1}}}]},
		{"id":"inst","type":"ref","ref":"comp","x":5,"y":5}]},
	{"id":"s2","type":"frame","x":400,"y":0,"width":300,"height":300,"children":[
		{"id":"r2","type":"rectangle","width":10,"height":10},
		{"id":"group","type":"group","children":[{"id":"r3","type":"rectangle","width":3,"height":3},{"id":"frame-1","type":"frame","children":[{"id":"frame-2","type":"frame"}]}]}]}],
	"blueline":{"schemaVersion":1}}`

// TestRandomActionsKeepHistoryExact mixes edits, coalesced edits, gestures,
// workspace operations, undo and redo at random, and checks every state
// against Bytes.
func TestRandomActionsKeepHistoryExact(t *testing.T) {
	libDir := t.TempDir()
	libPath := filepath.Join(libDir, "lib.lib.ble")
	writeDoc(t, libPath, NewDesignSystem("Lib"))
	for seed := range uint64(50) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) { runStress(t, seed, libPath) })
	}
}

type stressHarness struct {
	t      *testing.T
	rng    *rand.Rand
	ws     *Workspace
	states [][]byte
	pos    int
	lib    string
	log    []string
}

func (h *stressHarness) now() []byte {
	b, err := h.ws.Doc.Bytes()
	if err != nil {
		h.t.Fatal(err)
	}
	return b
}

func (h *stressHarness) failf(format string, args ...any) {
	h.t.Helper()
	h.t.Fatalf("%s\nlog:\n%s", fmt.Sprintf(format, args...), strings.Join(h.log, "\n"))
}

func (h *stressHarness) checkUndoBefore(open bool) {
	h.t.Helper()
	for back := range h.ws.UndoDepth() {
		_, doc, err := h.ws.UndoBefore(back)
		if err != nil {
			h.failf("UndoBefore(%d) (open gesture %v): %v", back, open, err)
		}
		got, _ := doc.Bytes()
		if want := h.states[h.pos-1-back]; !bytes.Equal(got, want) {
			h.failf("UndoBefore(%d) (open gesture %v) differs:\n%s\nwant\n%s", back, open, got, want)
		}
	}
}

// settle records the state after an action that may have pushed or merged a step.
func (h *stressHarness) settle(prevDepth int, prevBytes []byte, what string) {
	h.t.Helper()
	cur := h.now()
	depth := h.ws.UndoDepth()
	switch {
	case depth == prevDepth+1:
		h.states = append(h.states[:h.pos+1], cur)
		h.pos++
	case depth == prevDepth && !bytes.Equal(cur, prevBytes):
		h.states = h.states[:h.pos+1]
		h.states[h.pos] = cur
	case depth == prevDepth:
	default:
		h.failf("%s: depth %d -> %d", what, prevDepth, depth)
	}
	if h.ws.RedoDepth() != len(h.states)-1-h.pos {
		h.failf("%s: redo depth %d, want %d", what, h.ws.RedoDepth(), len(h.states)-1-h.pos)
	}
	if h.ws.UndoDepth() != h.pos {
		h.failf("%s: undo depth %d, want %d", what, h.ws.UndoDepth(), h.pos)
	}
}

func runStress(t *testing.T, seed uint64, libPath string) {
	rng := rand.New(rand.NewPCG(seed, 99)) //nolint:gosec // G404: seeded so a failing run can be replayed
	d, err := Parse(strings.NewReader(stressDoc), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := NewWorkspace(d)
	var histErr error
	ws.OnHistoryError = func(err error) { histErr = err }
	h := &stressHarness{t: t, rng: rng, ws: ws, lib: libPath}
	h.states = [][]byte{h.now()}
	for range 120 {
		if !bytes.Equal(h.now(), h.states[h.pos]) {
			h.failf("design drifted from state %d", h.pos)
		}
		prevDepth, prevBytes := ws.UndoDepth(), h.now()
		switch r := rng.IntN(100); {
		case r < 45:
			label := fmt.Sprintf("edit%d", len(h.log))
			h.log = append(h.log, label)
			_ = ws.Edit(label, func(d *Document) error { return h.ops(d, 1+rng.IntN(3)) })
			h.settle(prevDepth, prevBytes, label)
		case r < 57:
			key := fmt.Sprintf("k%d", rng.IntN(2))
			h.log = append(h.log, "coalesce "+key)
			ws.Coalesce(key)
			_ = ws.Edit("coalesced", func(d *Document) error { return h.ops(d, 1+rng.IntN(2)) })
			ws.Coalesce("")
			h.settle(prevDepth, prevBytes, "coalesced")
		case r < 70:
			h.log = append(h.log, "gesture")
			if rng.IntN(3) == 0 {
				ws.Coalesce(fmt.Sprintf("k%d", rng.IntN(2)))
			}
			ws.BeginGesture()
			for range 1 + rng.IntN(4) {
				_ = ws.Edit("gesture", func(d *Document) error { return h.ops(d, 1+rng.IntN(2)) })
				cur := h.now()
				if ws.Undo() || ws.Redo() {
					h.failf("undo or redo ran during a gesture")
				}
				if !bytes.Equal(cur, h.now()) {
					h.failf("blocked undo changed the design")
				}
			}
			if rng.IntN(2) == 0 {
				h.checkUndoBefore(true)
			}
			ws.EndGesture()
			ws.Coalesce("")
			h.settle(prevDepth, prevBytes, "gesture")
		case r < 76:
			h.log = append(h.log, "workspace op")
			h.wsOp()
			h.settle(prevDepth, prevBytes, "workspace op")
		case r < 88:
			for range 1 + rng.IntN(3) {
				h.log = append(h.log, "undo")
				ok := ws.Undo()
				if h.pos == 0 {
					if ok {
						h.failf("undo with no history")
					}
					break
				}
				if !ok {
					h.failf("undo failed at %d: %v", h.pos, histErr)
				}
				h.pos--
				if got := h.now(); !bytes.Equal(got, h.states[h.pos]) {
					h.failf("undo to state %d differs:\n%s\nwant\n%s", h.pos, got, h.states[h.pos])
				}
			}
		default:
			for range 1 + rng.IntN(3) {
				h.log = append(h.log, "redo")
				ok := ws.Redo()
				if h.pos == len(h.states)-1 {
					if ok {
						h.failf("redo with nothing to redo")
					}
					break
				}
				if !ok {
					h.failf("redo failed at %d: %v", h.pos, histErr)
				}
				h.pos++
				if got := h.now(); !bytes.Equal(got, h.states[h.pos]) {
					h.failf("redo to state %d differs:\n%s\nwant\n%s", h.pos, got, h.states[h.pos])
				}
			}
		}
	}
	h.checkUndoBefore(false)
	// Undo all, redo all, undo all.
	for h.pos > 0 {
		if !ws.Undo() {
			h.failf("final undo failed at %d: %v", h.pos, histErr)
		}
		h.pos--
		if got := h.now(); !bytes.Equal(got, h.states[h.pos]) {
			h.failf("final undo to state %d differs:\n%s\nwant\n%s", h.pos, got, h.states[h.pos])
		}
	}
	for h.pos < len(h.states)-1 {
		if !ws.Redo() {
			h.failf("final redo failed at %d: %v", h.pos, histErr)
		}
		h.pos++
		if got := h.now(); !bytes.Equal(got, h.states[h.pos]) {
			h.failf("final redo to state %d differs:\n%s\nwant\n%s", h.pos, got, h.states[h.pos])
		}
	}
	h.checkUndoBefore(false)
	for h.pos > 0 {
		if !ws.Undo() {
			h.failf("second undo failed at %d: %v", h.pos, histErr)
		}
		h.pos--
		if got := h.now(); !bytes.Equal(got, h.states[h.pos]) {
			h.failf("second undo to state %d differs", h.pos)
		}
	}
}

func (h *stressHarness) pickNodes(d *Document) (nodes, frames []*Node) {
	d.EachNode(func(n *Node) bool {
		nodes = append(nodes, n)
		if n.Type == "frame" || n.Type == "group" {
			frames = append(frames, n)
		}
		return true
	})
	return nodes, frames
}

func (h *stressHarness) wsOp() {
	rng, ws := h.rng, h.ws
	nodes, frames := h.pickNodes(ws.Doc)
	n := nodes[rng.IntN(len(nodes))]
	switch rng.IntN(5) {
	case 0:
		sibs := n.siblings()
		var pick []*Node
		for _, s := range sibs {
			if rng.IntN(2) == 0 {
				pick = append(pick, s)
			}
		}
		if len(pick) > 0 {
			_, _ = ws.Group(pick, "Group")
		}
	case 1:
		if len(frames) > 0 {
			_ = ws.Ungroup(frames[rng.IntN(len(frames))])
		}
	case 2:
		_, _ = ws.WrapInFrame([]*Node{n})
	case 3:
		var refs []*Node
		for _, x := range nodes {
			if x.Type == "ref" {
				refs = append(refs, x)
			}
		}
		if len(refs) > 0 {
			_ = ws.Detach(refs[rng.IntN(len(refs))])
		}
	default:
		if n.parent != nil || len(ws.Doc.Children) > 2 {
			_ = ws.Delete(n)
		}
	}
}

// ops makes count random changes through the tracked operations.
func (h *stressHarness) ops(d *Document, count int) error {
	rng := h.rng
	for range count {
		nodes, frames := h.pickNodes(d)
		pick := func(list []*Node) *Node { return list[rng.IntN(len(list))] }
		parentOrTop := func() *Node {
			if rng.IntN(4) == 0 || len(frames) == 0 {
				return nil
			}
			return pick(frames)
		}
		lenOf := func(p *Node) int {
			if p == nil {
				return len(d.Children)
			}
			return len(p.children)
		}
		op := rng.IntN(22)
		h.log = append(h.log, fmt.Sprintf("  op %d", op))
		switch op {
		case 0, 1:
			pick(nodes).Set("width", float64(rng.IntN(100)))
		case 2:
			n := pick(nodes)
			if m, ok := n.Value("meta").(map[string]any); ok && rng.IntN(2) == 0 {
				// changed in place before Set
				m["k"] = float64(rng.IntN(9))
				n.Set("meta", m)
			} else {
				n.Set("meta", map[string]any{"zz": float64(rng.IntN(9)), "id": "s1", "type": "frame"})
			}
		case 3:
			pick(nodes).Set("width", nil)
		case 4:
			p := parentOrTop()
			sub := NewNode(lowestFreeID(d, "frame"), "frame", map[string]any{"width": 5.0})
			sub.AppendChild(NewNode(lowestFreeID(d, "rectangle"), "rectangle", nil))
			d.Insert(p, rng.IntN(lenOf(p)+1), sub)
			// fix up the child id after the parent took one
			if c := sub.children[0]; d.Find(c.ID) != c {
				c.ID += "x"
			}
		case 5:
			p := parentOrTop()
			d.Insert(p, rng.IntN(lenOf(p)+1), NewNode(lowestFreeID(d, "rectangle"), "rectangle", map[string]any{"height": float64(rng.IntN(9))}))
		case 6, 7:
			if n := pick(nodes); n.parent != nil || len(d.Children) > 2 {
				n.Remove()
			}
		case 8, 9:
			n, p := pick(nodes), parentOrTop()
			if p != nil && p.Type == "ref" {
				continue
			}
			_ = d.MoveNode(n, p, rng.IntN(lenOf(p)+1))
		case 10:
			// remove X and put a new node with its id elsewhere
			n := pick(nodes)
			if n.parent == nil && len(d.Children) <= 2 {
				continue
			}
			id := n.ID
			n.Remove()
			p := parentOrTop()
			if p != nil && (p == n || !d.attached(p)) {
				p = nil
			}
			d.Insert(p, rng.IntN(lenOf(p)+1), NewNode(id, "rectangle", map[string]any{"width": 1.0}))
		case 11:
			// swap the nesting of a frame and its frame child
			var pairs [][2]*Node
			for _, a := range frames {
				for _, b := range a.children {
					if b.Type == "frame" {
						pairs = append(pairs, [2]*Node{a, b})
					}
				}
			}
			if len(pairs) == 0 {
				continue
			}
			pr := pairs[rng.IntN(len(pairs))]
			a, b := pr[0], pr[1]
			_ = d.MoveNode(b, a.parent, a.Index())
			_ = d.MoveNode(a, b, rng.IntN(len(b.children)+1))
		case 12:
			// move a child out of its parent, then remove the parent
			var cands []*Node
			for _, f := range frames {
				if len(f.children) > 0 && (f.parent != nil || len(d.Children) > 2) {
					cands = append(cands, f)
				}
			}
			if len(cands) == 0 {
				continue
			}
			f := pick(cands)
			c := f.children[rng.IntN(len(f.children))]
			c.Set("x", float64(rng.IntN(50)))
			dest := f.parent
			idx := f.Index()
			d.Move(c, dest, idx)
			f.Remove()
		case 13:
			// remove a parent, then take one of its children back
			var cands []*Node
			for _, f := range frames {
				if len(f.children) > 0 && f.parent != nil {
					cands = append(cands, f)
				}
			}
			if len(cands) == 0 {
				continue
			}
			f := pick(cands)
			parent, idx := f.parent, f.Index()
			f.Remove()
			kids := slices.Clone(f.children)
			for i, k := range kids {
				if rng.IntN(2) == 0 {
					d.Move(k, parent, idx+i)
				}
			}
		case 14:
			switch rng.IntN(4) {
			case 0:
				d.Variables["gap"].Value = float64(rng.IntN(30))
			case 1:
				d.SetMetadata("k", strconv.Itoa(rng.IntN(5)))
			case 2:
				d.Themes["mode"] = append(slices.Clone(d.Themes["mode"]), fmt.Sprintf("m%d", rng.IntN(5)))
			case 3:
				if _, ok := d.Variables["tone"]; ok {
					delete(d.Variables, "tone")
				} else {
					d.Variables["tone"] = &Variable{Type: "color", Value: "#fff"}
				}
			}
		case 15:
			if d.Imports["lib"] == "" {
				d.Imports = map[string]string{"lib": h.lib}
			} else {
				d.Imports = nil
			}
			_ = d.loadLibraries(map[string]bool{})
		case 16:
			p := parentOrTop()
			if p != nil && (p.Reusable() || p.componentOwner() != nil) {
				p = nil
			}
			d.Insert(p, rng.IntN(lenOf(p)+1), NewNode(lowestFreeID(d, "ref"), "ref", map[string]any{"ref": "comp", "x": 1.0}))
		case 17:
			for _, n := range nodes {
				if n.Type == "ref" {
					n.Set("descendants", map[string]any{"label": map[string]any{"content": strconv.Itoa(rng.IntN(9))}})
					break
				}
			}
		case 18:
			if c := d.Find("label"); c != nil {
				c.Set("content", "L"+strconv.Itoa(rng.IntN(9)))
			}
		case 19:
			// restore a "version": a modified clone
			c := d.Clone()
			cn, _ := h.pickNodes(c)
			cn[rng.IntN(len(cn))].Set("width", float64(100+rng.IntN(9)))
			if rng.IntN(2) == 0 && len(c.Children) > 2 {
				c.Children[len(c.Children)-1].Remove()
			}
			if rng.IntN(2) == 0 {
				c.Variables["gap"] = &Variable{Type: "number", Value: float64(rng.IntN(40))}
			}
			d.ReplaceWith(c)
		case 20:
			// remove a top-level layer and put it back elsewhere
			if len(d.Children) > 1 {
				l := pick(d.Children)
				l.Remove()
				l.Set("y", float64(rng.IntN(9)))
				d.Insert(nil, rng.IntN(len(d.Children)+1), l)
			}
		case 21:
			if rng.IntN(3) == 0 {
				pick(nodes).Set("width", math.Inf(1)) // rejected
			} else {
				return errors.New("random failure")
			}
		}
	}
	return nil
}

// lowestFreeID numbers layers from 1, so that the ids of removed layers are
// reused and a seed always replays the same ids.
func lowestFreeID(d *Document, prefix string) string {
	n := 0
	return idAllocator(d.usedIDs(), func() int { n++; return n })(prefix)
}
