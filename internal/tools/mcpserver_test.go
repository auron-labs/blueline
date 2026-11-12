package tools

import (
	"encoding/json"
	"fmt"
	"maquette/internal/mqt"
	"maquette/internal/session"
	"strings"
	"sync"
	"testing"
)

func TestDocumentStyleSelectsFileAndAddsSystemContext(t *testing.T) {
	consumer := session.New(parseFixture(t, "romlin.mqt"))
	library := session.New(parseFixture(t, "romlin.lib.mqt"))
	plain := session.New(mqt.NewDocument())
	h := newTestHost(map[string]*session.Session{"/consumer.mqt": consumer, "/system.lib.mqt": library, "/plain.mqt": plain})
	for _, file := range []string{"", "/missing.mqt"} {
		payload, _ := json.Marshal(map[string]string{"name": "document", "filePath": file})
		if _, err := h.Call("get_style", payload); err == nil {
			t.Fatalf("ambiguous/missing file %q accepted", file)
		}
	}
	for path, alias := range map[string]string{"/consumer.mqt": "romlin", "/system.lib.mqt": ""} {
		payload, _ := json.Marshal(map[string]string{"name": "document", "filePath": path})
		value, err := h.Call("get_style", payload)
		if err != nil {
			t.Fatal(err)
		}
		result := value.(map[string]any)
		context := result["designSystem"].(*mqt.DesignSystemContext)
		if result["name"] != "document" || result["themes"] == nil || context.Alias != alias || context.Title != "Romlin" || len(context.Tokens) == 0 {
			t.Fatalf("wrong document/additive fields: %+v", result)
		}
		if alias != "" && len(result["variables"].(map[string]*mqt.Variable)) != 1 {
			t.Fatal("context replaced the consumer's existing variable result")
		}
		if _, repeated := result["variables"]; alias == "" && repeated {
			t.Fatal("the system's tokens are listed again as variables")
		}
	}
	value, err := h.Call("get_style", json.RawMessage(`{"name":"document","filePath":"/plain.mqt"}`))
	if err != nil || value.(map[string]any)["designSystem"] != nil {
		t.Fatalf("ordinary document style changed: %v %v", value, err)
	}
	// Qualified bindings and nested refs use the established transactional execute surface.
	_, err = h.Call("execute", json.RawMessage(`{"filePath":"/consumer.mqt","input":"doc.set('body-copy','fill','$romlin:color.ink'); doc.create('ref',{ref:'romlin:game-card',x:20,y:460})"}`))
	if err != nil || consumer.WS.UndoLabel() != "MCP execute" || consumer.Doc.FindLocal("body-copy").Str("fill") != "$romlin:color.ink" {
		t.Fatalf("qualified execute: %v", err)
	}
	if !consumer.WS.Undo() || !strings.Contains(ReadSkill("SKILL.md"), "filePath") {
		t.Fatal("execute undo or bundled tool discovery missing")
	}
}

func TestToolHostDocumentLifecycle(t *testing.T) {
	s := session.New(mqt.NewDocument())
	h := newTestHost(nil)
	h.RegisterSession("", "/old.mqt", s)
	h.RegisterSession("/old.mqt", "/new.mqt", s)
	if _, err := h.pick(nil, "/old.mqt"); err == nil {
		t.Fatal("Save As left the old path registered")
	}
	if got, err := h.pick(nil, "/new.mqt"); err != nil || got != s {
		t.Fatalf("saved document: %v, %v", got, err)
	}
	h.UnregisterSession("/new.mqt", session.New(mqt.NewDocument()))
	if _, err := h.pick(nil, "/new.mqt"); err != nil {
		t.Fatal("closing an older session removed a newer registration")
	}
	h.UnregisterSession("/new.mqt", s)
	if _, err := h.pick(nil, "/new.mqt"); err == nil {
		t.Fatal("closed document remained callable")
	}
}

func TestToolHostSerializesConcurrentEdits(t *testing.T) {
	s := session.New(mqt.NewDocument())
	h := newTestHost(map[string]*session.Session{"/design.mqt": s})
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var req toolRequest
			req.Data.RequestID = i
			req.Data.Name = "execute"
			req.Data.Payload = json.RawMessage(`{"filePath":"/design.mqt","input":"doc.create('rectangle',{width:20,height:20})"}`)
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
	s := session.New(mqt.NewDocument())
	s.Doc.Variables = map[string]*mqt.Variable{"color": {Type: "color", Value: "#FFFFFF"}}
	h := newTestHost(map[string]*session.Session{"/design.mqt": s})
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
				Variables map[string]*mqt.Variable `json:"variables"`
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
