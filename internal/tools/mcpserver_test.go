package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"penpoc/internal/pen"
	"penpoc/internal/session"
)

func TestDocumentStyleSelectsFileAndAddsSystemContext(t *testing.T) {
	consumer := session.New(parseFixture(t, "romlin.pen"))
	library := session.New(parseFixture(t, "romlin.lib.pen"))
	plain := session.New(pen.NewDocument())
	h := newTestHost(map[string]*session.Session{"/consumer.pen": consumer, "/system.lib.pen": library, "/plain.pen": plain})
	for _, file := range []string{"", "/missing.pen"} {
		payload, _ := json.Marshal(map[string]string{"name": "document", "filePath": file})
		if _, err := h.Call("get_style", payload); err == nil {
			t.Fatalf("ambiguous/missing file %q accepted", file)
		}
	}
	for path, alias := range map[string]string{"/consumer.pen": "romlin", "/system.lib.pen": ""} {
		payload, _ := json.Marshal(map[string]string{"name": "document", "filePath": path})
		value, err := h.Call("get_style", payload)
		if err != nil {
			t.Fatal(err)
		}
		result := value.(map[string]any)
		context := result["designSystem"].(*pen.DesignSystemContext)
		if result["name"] != "document" || result["variables"] == nil || result["themes"] == nil || context.Alias != alias || context.Title != "Romlin" {
			t.Fatalf("wrong document/additive fields: %+v", result)
		}
		if alias != "" && len(result["variables"].(map[string]*pen.Variable)) != 1 {
			t.Fatal("context replaced the consumer's existing variable result")
		}
	}
	value, err := h.Call("get_style", json.RawMessage(`{"name":"document","filePath":"/plain.pen"}`))
	if err != nil || value.(map[string]any)["designSystem"] != nil {
		t.Fatalf("ordinary document style changed: %v %v", value, err)
	}
	// Qualified bindings and nested refs use the established transactional execute surface.
	_, err = h.Call("execute", json.RawMessage(`{"filePath":"/consumer.pen","input":"doc.set('body-copy','fill','$romlin:color.ink'); doc.create('ref',{ref:'romlin:game-card',x:20,y:460})"}`))
	if err != nil || consumer.WS.UndoLabel() != "MCP execute" || consumer.Doc.FindLocal("body-copy").Str("fill") != "$romlin:color.ink" {
		t.Fatalf("qualified execute: %v", err)
	}
	if !consumer.WS.Undo() || !strings.Contains(ReadSkill("SKILL.md"), "filePath") {
		t.Fatal("execute undo or bundled tool discovery missing")
	}
}

func TestToolHostDocumentLifecycle(t *testing.T) {
	s := session.New(pen.NewDocument())
	h := newTestHost(nil)
	h.RegisterSession("", "/old.pen", s)
	h.RegisterSession("/old.pen", "/new.pen", s)
	if _, err := h.pick(nil, "/old.pen"); err == nil {
		t.Fatal("Save As left the old path registered")
	}
	if got, err := h.pick(nil, "/new.pen"); err != nil || got != s {
		t.Fatalf("saved document: %v, %v", got, err)
	}
	h.UnregisterSession("/new.pen", session.New(pen.NewDocument()))
	if _, err := h.pick(nil, "/new.pen"); err != nil {
		t.Fatal("closing an older session removed a newer registration")
	}
	h.UnregisterSession("/new.pen", s)
	if _, err := h.pick(nil, "/new.pen"); err == nil {
		t.Fatal("closed document remained callable")
	}
}

func TestToolHostSerializesConcurrentEdits(t *testing.T) {
	s := session.New(pen.NewDocument())
	h := newTestHost(map[string]*session.Session{"/design.pen": s})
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
	if n := s.Doc.NodeCount(); n != 12 {
		t.Fatalf("concurrent edits lost nodes: got %d", n)
	}
}

func TestToolHostDispatchEncodesBeforeReturning(t *testing.T) {
	s := session.New(pen.NewDocument())
	s.Doc.Variables = map[string]*pen.Variable{"color": {Type: "color", Value: "#FFFFFF"}}
	h := newTestHost(map[string]*session.Session{"/design.pen": s})
	dispatched := false
	testEnv(h).dispatch = func(fn func()) {
		dispatched = true
		fn()
		s.Doc.Variables["color"].Value = "#000000"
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
