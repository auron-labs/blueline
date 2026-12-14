package toolhost

import (
	"blueline/internal/ble"
	"blueline/internal/session"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestDocumentStyleSelectsFileAndAddsSystemContext(t *testing.T) {
	consumer := session.New(parseFixture(t, "romlin.ble"))
	library := session.New(parseFixture(t, "romlin.lib.ble"))
	plain := session.New(ble.NewDocument())
	h := newTestHost(map[string]*session.Session{"/consumer.ble": consumer, "/system.lib.ble": library, "/plain.ble": plain})
	for _, file := range []string{"", "/missing.ble"} {
		payload, _ := json.Marshal(map[string]string{"name": "document", "filePath": file})
		if _, err := h.Call("get_style", payload); err == nil {
			t.Fatalf("ambiguous/missing file %q accepted", file)
		}
	}
	for path, alias := range map[string]string{"/consumer.ble": "romlin", "/system.lib.ble": ""} {
		payload, _ := json.Marshal(map[string]string{"name": "document", "filePath": path})
		value, err := h.Call("get_style", payload)
		if err != nil {
			t.Fatal(err)
		}
		result := value.(map[string]any)
		context := result["designSystem"].(*ble.DesignSystemContext)
		if result["name"] != "document" || result["themes"] == nil || context.Alias != alias || context.Title != "Romlin" || len(context.Tokens) == 0 {
			t.Fatalf("wrong document/additive fields: %+v", result)
		}
		if alias != "" && len(result["variables"].(map[string]*ble.Variable)) != 1 {
			t.Fatal("context replaced the consumer's existing variable result")
		}
		if _, repeated := result["variables"]; alias == "" && repeated {
			t.Fatal("the system's tokens are listed again as variables")
		}
	}
	value, err := h.Call("get_style", json.RawMessage(`{"name":"document","filePath":"/plain.ble"}`))
	if err != nil || value.(map[string]any)["designSystem"] != nil {
		t.Fatalf("ordinary document style changed: %v %v", value, err)
	}
	// Qualified bindings and nested refs use the established transactional execute surface.
	_, err = h.Call("execute", json.RawMessage(`{"filePath":"/consumer.ble","input":"doc.set('body-copy','fill','$romlin:color.ink'); doc.create('ref',{ref:'romlin:game-card',x:20,y:460})"}`))
	if err != nil || consumer.WS.UndoLabel() != "MCP execute" || consumer.Doc.FindLocal("body-copy").Str("fill") != "$romlin:color.ink" {
		t.Fatalf("qualified execute: %v", err)
	}
	if !consumer.WS.Undo() || !strings.Contains(ReadSkill("SKILL.md"), "filePath") {
		t.Fatal("execute undo or bundled tool discovery missing")
	}
}

func TestToolHostDocumentLifecycle(t *testing.T) {
	s := session.New(ble.NewDocument())
	h := newTestHost(nil)
	h.RegisterSession("", "/old.ble", s)
	h.RegisterSession("/old.ble", "/new.ble", s)
	if _, err := h.pick(nil, "/old.ble"); err == nil {
		t.Fatal("Save As left the old path registered")
	}
	if got, err := h.pick(nil, "/new.ble"); err != nil || got != s {
		t.Fatalf("saved document: %v, %v", got, err)
	}
	h.UnregisterSession("/new.ble", session.New(ble.NewDocument()))
	if _, err := h.pick(nil, "/new.ble"); err != nil {
		t.Fatal("closing an older session removed a newer registration")
	}
	h.UnregisterSession("/new.ble", s)
	if _, err := h.pick(nil, "/new.ble"); err == nil {
		t.Fatal("closed document remained callable")
	}
}

func TestToolHostSerializesConcurrentEdits(t *testing.T) {
	s := session.New(ble.NewDocument())
	h := newTestHost(map[string]*session.Session{"/design.ble": s})
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			payload := json.RawMessage(`{"filePath":"/design.ble","input":"doc.create('rectangle',{width:20,height:20})"}`)
			if _, err := h.Serve("", "", "execute", payload); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := s.Doc.NodeCount(); n != 12 {
		t.Fatalf("concurrent edits lost nodes: got %d", n)
	}
}

func TestToolHostDispatchEncodesBeforeReturning(t *testing.T) {
	s := session.New(ble.NewDocument())
	s.Doc.Variables = map[string]*ble.Variable{"color": {Type: "color", Value: "#FFFFFF"}}
	h := newTestHost(map[string]*session.Session{"/design.ble": s})
	dispatched := false
	testEnv(h).dispatch = func(fn func()) {
		dispatched = true
		fn()
		s.Doc.Variables["color"].Value = "#000000"
	}
	raw, err := h.Serve("", "", "get_style", json.RawMessage(`{"name":"document"}`))
	if err != nil || !dispatched {
		t.Fatalf("dispatch: %v", err)
	}
	var result struct {
		Variables map[string]*ble.Variable `json:"variables"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(result.Variables["color"].Value); got != "#FFFFFF" {
		t.Fatalf("response retained a mutable document map: %s", got)
	}
}

func TestDocumentStyleSectionsReturnOnlyTheNamedParts(t *testing.T) {
	library := session.New(parseFixture(t, "romlin.lib.ble"))
	h := newTestHost(map[string]*session.Session{"/system.lib.ble": library})
	style := func(sections string) (any, error) {
		return h.Call("get_style", json.RawMessage(`{"name":"document","filePath":"/system.lib.ble","sections":`+sections+`}`))
	}

	value, err := style(`["tokens"]`)
	if err != nil {
		t.Fatal(err)
	}
	context := value.(map[string]any)["designSystem"].(*ble.DesignSystemContext)
	if len(context.Tokens) == 0 || context.Title != "Romlin" || len(context.Themes) == 0 {
		t.Errorf("requested part or identifying fields missing: %+v", context)
	}
	if context.Overview != "" || context.TextStyles != nil || context.Components != nil {
		t.Errorf("unrequested parts returned: %+v", context)
	}

	if _, err := style(`["tokens","palette"]`); err == nil || !strings.Contains(err.Error(), "palette") {
		t.Errorf("unknown section: %v", err)
	}
}

// save names the screens execute changed, which the MCP App view draws.
func TestSaveListsChangedScreens(t *testing.T) {
	s := session.New(ble.NewDocument())
	s.Save = func() error { return nil }
	h := newTestHost(map[string]*session.Session{"/design.ble": s})
	call := func(tool, args string) map[string]any {
		t.Helper()
		value, err := h.Call(tool, json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		return value.(map[string]any)
	}
	execute := func(input string) {
		t.Helper()
		payload, _ := json.Marshal(map[string]string{"filePath": "/design.ble", "input": input})
		call("execute", string(payload))
	}
	changed := func() string {
		t.Helper()
		return fmt.Sprint(call("save", `{"filePath":"/design.ble"}`)["changedFrames"])
	}

	execute("doc.create('frame',{id:'a',width:40,height:30}); doc.create('frame',{id:'b',x:100,width:40,height:30})")
	execute("doc.create('frame',{id:'part',reusable:true,x:200,width:40,height:30})")
	if got := changed(); got != "[a b]" {
		t.Fatalf("created screens: %s", got)
	}
	execute("doc.createTree('b',{type:'rectangle',id:'r',width:4,height:4}); doc.children('a')")
	if got := changed(); got != "[b]" {
		t.Fatalf("a changed layer names its screen, a read none: %s", got)
	}
	if got := changed(); got != "[]" {
		t.Fatalf("nothing changed since the last save: %s", got)
	}
}
