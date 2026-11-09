package editor

// mcpserver.go implements the pinned tool bus (MCP-01/02): a unix
// socket serving newline-delimited tool_request frames, matching the
// observed reference protocol, plus the headless CLI (CLI-01/02).

import (
	"bufio"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/dop251/goja"

	"penpoc/internal/agent"
	"penpoc/internal/errreport"
	"penpoc/internal/history"
	"penpoc/internal/pen"
	"penpoc/internal/projects"
)

//go:embed skills
var skillFiles embed.FS

const skillMD = `penpoc design skill` // placeholder; real text served from embed

// toolRequest/toolResponse mirror the observed reference wire shape:
// {"type":"tool_request","data":{"client_id","request_id","name","payload"}}
type toolRequest struct {
	Type string `json:"type"`
	Data struct {
		ClientID  string          `json:"client_id"`
		RequestID int             `json:"request_id"`
		Name      string          `json:"name"`
		Payload   json.RawMessage `json:"payload"`
	} `json:"data"`
}

type toolResponse struct {
	Type string `json:"type"`
	Data struct {
		RequestID int    `json:"request_id"`
		Result    any    `json:"result,omitempty"`
		Error     string `json:"error,omitempty"`
	} `json:"data"`
}

// toolHost executes MCP tools against a document+session. filePath in
// a payload selects among open documents when several exist (MCP-02).
type toolHost struct {
	sessions map[string]*session // file path → session
	dispatch func(func())        // GUI hosts run socket requests on the document's UI thread.
	mu       sync.Mutex          // Headless hosts serialize requests from concurrent clients.

	turns         map[string]*agentTurn // in-app agent turns by token
	endedTurns    map[string]bool       // tokens of finished turns, refused so a lingering agent cannot act unscoped
	recordVersion func(path string, data []byte, reason history.Reason)
	openDesign    func(path string) (string, error)              // opens a design in the editor; returns its registered path
	renameDesign  func(from, to string) (string, error)          // renames an open or closed design's file; returns its new path
	activeProject func() *projects.Project                       // the project for clients that are not Agent panel turns
	closeDesign   func(path string)                              // closes a design's editor window without keeping its unsaved edits
	askExternal   func(agent.Permission) (agent.Decision, error) // asks the user for clients that are not Agent panel turns
	projects      func() []projects.Project                      // the projects paths belong to; the app's registered projects when nil

	failedSnippets map[string]string // editId → latest failed execute snippet, kept for `edits` retries
	editSeq        int
}

// Registration follows the document's owner thread, including Save As and close.
func (h *toolHost) registerSession(oldPath, newPath string, s *session) {
	if oldPath != newPath && h.sessions[oldPath] == s {
		delete(h.sessions, oldPath)
	}
	if newPath != "" {
		if h.sessions == nil {
			h.sessions = make(map[string]*session)
		}
		h.sessions[newPath] = s
	}
}

func (h *toolHost) unregisterSession(path string, s *session) {
	if h.sessions[path] == s {
		delete(h.sessions, path)
	}
}

// openSessions are the open documents a client may use: all of them, or for
// an agent turn those in its scope.
func (h *toolHost) openSessions(turn *agentTurn) map[string]*session {
	if turn == nil {
		return h.sessions
	}
	open := map[string]*session{}
	for path, s := range h.sessions {
		if turn.allows(path) {
			open[path] = s
		}
	}
	return open
}

func (h *toolHost) pick(turn *agentTurn, filePath string) (*session, error) {
	open := h.openSessions(turn)
	if s, ok := open[filePath]; ok {
		return s, nil
	}
	if filePath == "" && len(open) == 1 {
		for _, s := range open {
			return s, nil
		}
	}
	if filePath == "" {
		return nil, fmt.Errorf("filePath required: %d documents open", len(open))
	}
	return nil, fmt.Errorf("document not open: %s", filePath)
}

func (h *toolHost) call(name string, payload json.RawMessage) (any, error) {
	return h.callFrom("", name, payload)
}

// callFrom runs a tool for a client; an in-app agent turn's token as client
// groups its edits (see agent_turn.go).
func (h *toolHost) callFrom(clientID, name string, payload json.RawMessage) (any, error) {
	if h.endedTurns[clientID] {
		return nil, errors.New("this agent turn has ended")
	}
	turn := h.turns[clientID]
	var p struct {
		FilePath string `json:"filePath"`
		Path     string `json:"path"`
	}
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, fmt.Errorf("invalid tool payload: %w", err)
		}
	}
	// An agent turn's session is confined to its scope, whichever tool it calls.
	if turn != nil && p.FilePath != "" && !turn.allows(p.FilePath) {
		return nil, turn.scopeError(p.FilePath)
	}
	switch name {
	case "get_app_state":
		docs := []map[string]any{}
		for path, s := range h.openSessions(turn) {
			docs = append(docs, map[string]any{
				"filePath": path, "nodes": s.doc.NodeCount(),
				"selection": s.sel, "tool": s.tool,
			})
		}
		return map[string]any{"app": "penpoc", "documents": docs}, nil
	case "get_style":
		return h.getStyle(turn, payload)
	case "read_skill":
		return h.readSkillTool(turn, p.Path), nil
	case "save":
		return h.saveDocument(turn, p.FilePath)
	case "execute":
		s, err := h.pickOrOpen(turn, p.FilePath)
		if err != nil {
			return nil, err
		}
		if turn != nil {
			return h.editInTurn(turn, p.FilePath, s, func() (any, error) { return h.execute(s, payload, "Agent changes") })
		}
		return h.execute(s, payload, executeLabel(payload))
	case "get_screenshot":
		return h.screenshot(turn, payload)
	case "check_design":
		return h.checkDesign(turn, payload)
	case "list_comments":
		return h.listComments(turn, payload)
	case "add_comment":
		return h.addComment(turn, payload)
	case "resolve_comment":
		return h.resolveComment(turn, payload)
	case "export_for_agents":
		return h.exportForAgents(turn, payload)
	case "list_designs":
		return h.listDesigns(turn)
	case "create_design":
		return h.createDesign(turn, payload)
	case "open_design":
		return h.openDesignTool(payload)
	case "rename_design":
		return h.renameDesignTool(payload)
	case "create_design_system":
		return h.createDesignSystem(turn, payload)
	case "update_design_system":
		return h.updateDesignSystem(turn, payload)
	case "attach_design_system":
		return h.attachDesignSystem(turn, payload)
	case "import_tokens":
		return h.importTokens(turn, payload)
	case "import_css_variables":
		return h.importCSSVariables(turn, payload)
	case "export_tokens":
		return h.exportTokens(turn, payload)
	case browserToolName:
		// Reached only without a UI thread to protect (see response).
		return h.browserTool(clientID, payload)
	case "delete_design":
		// The delete tools are only reached here without a UI thread to protect (see response).
		return h.deleteDesignTool(clientID, payload)
	case "delete_design_system":
		return h.deleteDesignSystemTool(clientID, payload)
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

// saveDocument writes an open document through its session's save hook,
// which keeps the editor's saved/dirty state in step with the file.
func (h *toolHost) saveDocument(turn *agentTurn, filePath string) (any, error) {
	if filePath == "" {
		return nil, fmt.Errorf("save: filePath required")
	}
	s, err := h.pick(turn, filePath)
	if err != nil {
		return nil, err
	}
	if s.save == nil {
		return nil, fmt.Errorf("save: %s cannot be saved", filePath)
	}
	if err := s.save(); err != nil {
		return nil, fmt.Errorf("save %s: %w", filePath, err)
	}
	return map[string]any{"ok": true, "filePath": filePath}, nil
}

// executeLabel is the undo step label of an execute call: its `description`,
// which the contract defines as the label of the call.
func executeLabel(payload json.RawMessage) string {
	var p struct {
		Description string `json:"description"`
	}
	if json.Unmarshal(payload, &p) == nil {
		if label := strings.TrimSpace(p.Description); label != "" {
			return label
		}
	}
	return "MCP execute"
}

// execute resolves an execute call's snippet from `input`, or from `edits`
// applied to the failed snippet stored under `editId`, and runs it. A failure
// keeps the snippet under an editId, named in the error, so the agent can
// patch it instead of resending it.
func (h *toolHost) execute(s *session, payload json.RawMessage, label string) (any, error) {
	var p struct {
		Input  string `json:"input"`
		EditID string `json:"editId"`
		Edits  []struct {
			Find    string `json:"find"`
			Replace string `json:"replace"`
			All     bool   `json:"all"`
		} `json:"edits"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("execute: invalid payload: %w", err)
	}
	snippet, editID := p.Input, p.EditID
	switch {
	case editID != "" && p.Input != "":
		return nil, errors.New("execute: editId must not be sent with input; send input alone, or edits with editId")
	case len(p.Edits) > 0 && editID == "":
		return nil, errors.New("execute: edits requires the editId printed by the failed execute call")
	case editID != "":
		if len(p.Edits) == 0 {
			return nil, errors.New("execute: editId requires edits")
		}
		failed, ok := h.failedSnippets[editID]
		if !ok {
			return nil, fmt.Errorf("execute: unknown editId %q; it must come from a failed execute call", editID)
		}
		snippet = failed
		for i, e := range p.Edits {
			if e.Find == "" {
				return nil, fmt.Errorf("execute: edits[%d].find is empty", i)
			}
			n := strings.Count(snippet, e.Find)
			if n == 0 {
				return nil, fmt.Errorf("execute: edits[%d].find %q does not match the snippet", i, e.Find)
			}
			if n > 1 && !e.All {
				return nil, fmt.Errorf("execute: edits[%d].find %q matches %d times; make it unique or set all", i, e.Find, n)
			}
			snippet = strings.ReplaceAll(snippet, e.Find, e.Replace)
		}
	case p.Input == "":
		return nil, errors.New("execute: input required")
	}
	out, err := s.runSnippet(snippet, label)
	if err == nil {
		delete(h.failedSnippets, editID)
		return out, nil
	}
	if editID == "" {
		h.editSeq++
		editID = fmt.Sprintf("edit-%d", h.editSeq)
	}
	if h.failedSnippets == nil {
		h.failedSnippets = make(map[string]string)
	}
	h.failedSnippets[editID] = snippet
	return nil, fmt.Errorf("%w\n\nTo fix, retry with edits and editId %q instead of resending input; nothing was committed", err, editID)
}

// runSnippet runs a JavaScript snippet against the document inside a
// Workspace transaction (undoable), matching the reference `execute`
// contract: a `doc` binding exposes find/create/set/remove. The snippet's
// result is its top-level `return` value or, without one, its last expression.
func (s *session) runSnippet(input, label string) (any, error) {
	var out any
	var read, written []string
	err := s.ws.Edit(label, func(d *pen.Document) error {
		read, written = read[:0], written[:0] // the edit may run more than once
		vm := goja.New()
		find := func(id string) *pen.Node {
			var hit *pen.Node
			d.EachNode(func(n *pen.Node) bool {
				if n.ID == id {
					hit = n
					return false
				}
				return true
			})
			return hit
		}
		doc := map[string]any{
			"find": find,
			"create": func(call goja.FunctionCall) goja.Value {
				if len(call.Arguments) < 2 {
					return vm.ToValue(nil)
				}
				typ := call.Arguments[0].String()
				var props map[string]any
				if raw := call.Arguments[1].Export(); raw != nil {
					props, _ = raw.(map[string]any)
				}
				if err := strokeError(props["stroke"]); err != nil {
					panic(vm.NewGoError(err))
				}
				n := &pen.Node{Type: typ, ID: d.NewID(typ), Props: props}
				var parent *pen.Node
				if len(call.Arguments) > 2 {
					if pid, ok := call.Arguments[2].Export().(string); ok {
						parent = find(pid)
					}
				}
				d.AddChild(parent, n)
				written = append(written, n.ID)
				return vm.ToValue(n.ID)
			},
			"set": func(id, key string, v any) (bool, error) {
				if key == "stroke" {
					if err := strokeError(v); err != nil {
						return false, err
					}
				}
				if n := find(id); n != nil {
					n.Set(key, v)
					written = append(written, id)
					return true, nil
				}
				return false, nil
			},
			"remove": func(id string) bool {
				if n := find(id); n != nil {
					if parent := n.Parent(); parent != nil {
						written = append(written, parent.ID)
					}
					n.Remove()
					return true
				}
				return false
			},
			"children": func() []string {
				var ids []string
				d.EachNode(func(n *pen.Node) bool { ids = append(ids, n.ID); return true })
				return ids
			},
			"variables": func() map[string]*pen.Variable { return d.Variables },
		}
		installDocHelpers(doc, d, find, func(write bool, ids ...string) {
			if write {
				written = append(written, ids...)
			} else {
				read = append(read, ids...)
			}
		})
		vm.Set("doc", doc)
		prog, err := compileSnippet(input)
		if err != nil {
			return err
		}
		v, err := vm.RunProgram(prog)
		if err != nil {
			return err
		}
		out = v.Export()
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.refresh()
	s.markAgent(false, read...)
	s.markAgent(true, written...)
	return map[string]any{"ok": true, "result": out}, nil
}

// compileSnippet compiles a snippet as a script, so its last expression is
// the result. Only a script that does not compile is retried inside a function
// body, where a top-level `return` is legal. Compiling first (rather than
// RunString) avoids goja doubling the "SyntaxError:" prefix on syntax errors.
func compileSnippet(src string) (*goja.Program, error) {
	prog, err := goja.Compile("", src, false)
	if err == nil {
		return prog, nil
	}
	if wrapped, werr := goja.Compile("", "(function(){"+src+"\n})()", false); werr == nil {
		return wrapped, nil
	}
	return nil, err
}

// getStyle lists bundled style archetypes or returns one style's
// parameters (MCP-01).
func (h *toolHost) getStyle(turn *agentTurn, payload json.RawMessage) (any, error) {
	var p struct {
		Name     string         `json:"name"`
		Params   map[string]any `json:"params"`
		FilePath string         `json:"filePath"`
	}
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, fmt.Errorf("invalid style payload: %w", err)
		}
	}
	if p.Name == "" {
		return map[string]any{"styles": []map[string]any{
			{"name": "starter", "description": "Bundled starter kit (assets/starter.lib.pen)"},
			{"name": "document", "description": "The open document's own variables"},
		}}, nil
	}
	if p.Name == "document" {
		s, err := h.pickOrOpen(turn, p.FilePath)
		if err != nil {
			return nil, err
		}
		result := map[string]any{"name": "document", "variables": s.doc.Variables, "themes": s.doc.Themes}
		if system := s.doc.DesignSystemContext(); system != nil {
			result["designSystem"] = system
		} else if available := h.availableDesignSystems(turn); len(available) > 0 {
			result["availableDesignSystems"] = available
			result["note"] = "This design has no design system attached. Attach one with attach_design_system, then call get_style again."
		}
		return result, nil
	}
	if p.Name == "starter" {
		lib, err := starterLibrary()
		if err != nil {
			return nil, err
		}
		return map[string]any{"name": "starter", "variables": lib.Variables}, nil
	}
	return nil, fmt.Errorf("unknown style %q", p.Name)
}

// readSkill serves the bundled agent skill files (read_skill).
func readSkill(path string) string {
	if path == "" {
		path = "SKILL.md"
	}
	if b, err := skillFiles.ReadFile("skills/" + filepath.Clean(path)); err == nil {
		return string(b)
	}
	return fmt.Sprintf("no such skill file: %s", path)
}

// readSkillTool answers read_skill: the bundled skill, which points at the
// project's own guidance when it has some, and that guidance itself as
// "project/SKILL.md".
func (h *toolHost) readSkillTool(turn *agentTurn, path string) string {
	project, err := h.project(turn)
	if path == projectSkillPath {
		if err != nil {
			return "no project guidance: " + err.Error()
		}
		text, err := readProjectSkill(project)
		if err != nil {
			return "no project guidance: " + err.Error()
		}
		return projectSkillNotice + text
	}
	text := readSkill(path)
	if (path == "" || path == "SKILL.md") && err == nil && hasProjectSkill(project) {
		text += "\n\n## Project guidance\n\nThis project has its own guidance. Read it with `read_skill {path:\"" + projectSkillPath + "\"}` after this file.\n"
	}
	return text
}

// ---------- socket server (MCP-02) ----------

// appSocketPath is where the running GUI serves its tool bus.
func appSocketPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".penpoc", "socket", "penpoc.sock")
}

// serveToolSocket listens on the tool bus socket and answers
// tool_request frames until the app exits.
func serveToolSocket(h *toolHost, sockPath string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(sockPath), 0755); err != nil {
		return nil, err
	}
	os.Remove(sockPath)
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, err
	}
	go func() {
		defer errreport.Recover()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go handleToolConn(h, c)
		}
	}()
	return ln, nil
}

func handleToolConn(h *toolHost, c net.Conn) {
	defer c.Close()
	defer errreport.Recover()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 4096), 8<<20)
	for sc.Scan() {
		var req toolRequest
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil || req.Type != "tool_request" {
			continue
		}
		raw, err := h.response(req)
		if err != nil {
			return
		}
		if _, err := c.Write(append(raw, '\n')); err != nil {
			return
		}
	}
}

func (h *toolHost) response(req toolRequest) ([]byte, error) {
	var resp toolResponse
	resp.Type = "tool_response"
	resp.Data.RequestID = req.Data.RequestID
	resp.Data.Error = "application closed"
	var raw []byte
	var err error
	// The delete tools wait for the user and the browser tool for the page, so
	// they must not hold the UI thread; they take the thread themselves for
	// their short steps.
	kind, isDelete := deleteKinds[req.Data.Name]
	offMain := h.dispatch != nil && (isDelete || req.Data.Name == browserToolName)
	run := func() {
		if offMain {
			if isDelete {
				resp.Data.Result, err = h.deleteTool(kind, req.Data.ClientID, req.Data.Payload)
			} else {
				resp.Data.Result, err = h.browserTool(req.Data.ClientID, req.Data.Payload)
			}
		} else {
			resp.Data.Result, err = h.callFrom(req.Data.ClientID, req.Data.Name, req.Data.Payload)
		}
		resp.Data.Error = ""
		if err != nil {
			resp.Data.Error = err.Error()
		}
		// Results may contain live document maps; serialize before leaving their owner.
		raw, err = json.Marshal(resp)
	}
	if offMain {
		run()
	} else if h.dispatch != nil {
		h.dispatch(run)
	} else {
		h.mu.Lock()
		defer h.mu.Unlock()
		run()
	}
	if raw == nil && err == nil {
		return json.Marshal(resp)
	}
	return raw, err
}
