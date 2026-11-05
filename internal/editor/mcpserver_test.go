package editor

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"

	"penpoc/internal/pen"
)

func TestToolHostDocumentLifecycle(t *testing.T) {
	s := newSession(pen.NewDocument())
	h := &toolHost{}
	h.registerSession("", "/old.pen", s)
	h.registerSession("/old.pen", "/new.pen", s)
	if _, err := h.pick("/old.pen"); err == nil {
		t.Fatal("Save As left the old path registered")
	}
	if got, err := h.pick("/new.pen"); err != nil || got != s {
		t.Fatalf("saved document: %v, %v", got, err)
	}
	h.unregisterSession("/new.pen", newSession(pen.NewDocument()))
	if _, err := h.pick("/new.pen"); err != nil {
		t.Fatal("closing an older session removed a newer registration")
	}
	h.unregisterSession("/new.pen", s)
	if _, err := h.pick("/new.pen"); err == nil {
		t.Fatal("closed document remained callable")
	}
}

func TestToolHostSerializesConcurrentEdits(t *testing.T) {
	s := newSession(pen.NewDocument())
	h := &toolHost{sessions: map[string]*session{"/design.pen": s}}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var req toolRequest
			req.Data.RequestID = i
			req.Data.Name = "execute"
			req.Data.Payload = json.RawMessage(`{"filePath":"/design.pen","input":"doc.create('rectangle',{width:20,height:20})"}`)
			raw, err := h.response(req)
			if err != nil {
				t.Error(err)
				return
			}
			var resp toolResponse
			if err := json.Unmarshal(raw, &resp); err != nil || resp.Data.Error != "" || resp.Data.RequestID != i {
				t.Errorf("response %s: %v", raw, err)
			}
		}()
	}
	wg.Wait()
	if n := s.doc.NodeCount(); n != 12 {
		t.Fatalf("concurrent edits lost nodes: got %d", n)
	}
}

func TestToolHostDispatchEncodesBeforeReturning(t *testing.T) {
	s := newSession(pen.NewDocument())
	s.doc.Variables = map[string]*pen.Variable{"color": {Type: "color", Value: "#FFFFFF"}}
	h := &toolHost{sessions: map[string]*session{"/design.pen": s}}
	dispatched := false
	h.dispatch = func(fn func()) {
		dispatched = true
		fn()
		s.doc.Variables["color"].Value = "#000000"
	}
	var req toolRequest
	req.Data.Name = "get_style"
	req.Data.Payload = json.RawMessage(`{"name":"document"}`)
	raw, err := h.response(req)
	if err != nil || !dispatched {
		t.Fatalf("dispatch: %v", err)
	}
	var resp struct {
		Data struct {
			Result struct {
				Variables map[string]*pen.Variable `json:"variables"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(resp.Data.Result.Variables["color"].Value); got != "#FFFFFF" {
		t.Fatalf("response retained a mutable document map: %s", got)
	}
}
