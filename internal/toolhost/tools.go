// Package toolhost implements the tools agents use on Blueline designs and
// the tool host that runs them, in the editor or headless. toolbus carries
// calls to it over the tool socket, and mcpserver relays an agent's calls
// there.
package toolhost

// tools.go is the one list of agent tools, and the value a tool handler
// receives. The tools' schemas are the wire contract in
// internal/toolspec/mcp_tools.json.

import (
	"blueline/internal/ble"
	"blueline/internal/history"
	"blueline/internal/implementation"
	"blueline/internal/session"
	"blueline/internal/toolspec"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

// tool is an agent tool. A tool with offUI waits for something outside the
// editor (the user, a web page), so it must not hold the UI thread; it takes
// the thread itself for its short steps (see Env.OnMain). A tracked tool
// exists only in projects that track implementation. An internal tool is
// called over the tool socket by Blueline's own clients, never offered to
// agents, and has no definition in toolspec's mcp_tools.json.
type tool struct {
	name     string
	offUI    bool
	tracked  bool
	internal bool
	run      func(*toolCall) (any, error)
}

var tools = []tool{
	{name: "execute", run: (*toolCall).executeTool},
	{name: "define_helpers", run: (*toolCall).defineHelpers},
	{name: "get_app_state", run: (*toolCall).appState},
	{name: "get_style", run: (*toolCall).getStyle},
	{name: "read_skill", run: (*toolCall).readSkillTool},
	{name: "deal_direction", run: (*toolCall).dealDirectionTool},
	{name: "write_project_file", run: (*toolCall).writeProjectFile},
	{name: "delete_project_file", run: (*toolCall).deleteProjectFile},
	{name: "save", run: (*toolCall).saveDocument},
	{name: "create_design", run: (*toolCall).createDesign},
	{name: "list_designs", run: (*toolCall).listDesigns},
	{name: "open_design", run: (*toolCall).openDesignTool},
	{name: "rename_design", run: (*toolCall).renameDesignTool},
	{name: "delete_design", offUI: true, run: func(c *toolCall) (any, error) { return c.deleteTool(deleteDesign) }},
	{name: "create_design_system", run: (*toolCall).createDesignSystem},
	{name: "update_design_system", run: (*toolCall).updateDesignSystem},
	{name: "attach_design_system", run: (*toolCall).attachDesignSystem},
	{name: "create_art", run: (*toolCall).createArt},
	{name: "import_svg", run: (*toolCall).importSVG},
	{name: "place_art", run: (*toolCall).placeArt},
	{name: "export_svg", offUI: true, run: (*toolCall).exportSVG},
	{name: "import_tokens", run: (*toolCall).importTokens},
	{name: "import_css_variables", run: (*toolCall).importCSSVariables},
	{name: "export_tokens", run: (*toolCall).exportTokens},
	{name: "delete_design_system", offUI: true, run: func(c *toolCall) (any, error) { return c.deleteTool(deleteDesignSystem) }},
	{name: "list_libraries", run: (*toolCall).listLibraries},
	{name: "create_library", run: (*toolCall).createLibrary},
	{name: "add_library_to_project", run: (*toolCall).addLibraryToProject},
	{name: "use_library", run: (*toolCall).useLibrary},
	{name: "stop_using_library", run: (*toolCall).stopUsingLibrary},
	{name: "bind_library_tokens", run: (*toolCall).bindLibraryTokens},
	{name: "get_library_update", run: (*toolCall).getLibraryUpdate},
	{name: "apply_library_update", run: (*toolCall).applyLibraryUpdate},
	{name: "get_screenshot", offUI: true, run: (*toolCall).screenshot},
	{name: "check_design", offUI: true, run: (*toolCall).checkDesign},
	{name: "list_comments", run: (*toolCall).listComments},
	{name: "add_comment", run: (*toolCall).addComment},
	{name: "resolve_comment", run: (*toolCall).resolveComment},
	{name: "set_metadata", run: (*toolCall).setMetadata},
	{name: "find_image", offUI: true, run: (*toolCall).findImage},
	{name: "export_for_agents", offUI: true, run: (*toolCall).exportForAgents},
	{name: browserToolName, offUI: true, run: (*toolCall).browserTool},
	{name: toolspec.ImportPage, offUI: true, internal: true, run: (*toolCall).importPage},
	{name: "mark_implemented", tracked: true, run: (*toolCall).markImplemented},
	{name: "get_implementation_status", tracked: true, run: (*toolCall).implementationStatus},
	{name: "unlink_implementation", tracked: true, run: (*toolCall).unlinkImplementation},
	{name: "ignore_implementation", tracked: true, run: (*toolCall).ignoreImplementation},
}

func toolNamed(name string) (tool, bool) {
	i := slices.IndexFunc(tools, func(t tool) bool { return t.name == name })
	if i < 0 {
		return tool{}, false
	}
	return tools[i], true
}

type toolCall struct {
	*Host
	turn     *agentTurn // the in-app agent turn making the call; nil for other clients
	clientID string
	root     string // the project folder the client was started in, if it says
	codeRoot string // the checkout that holds the client's code, if it says
	payload  json.RawMessage
	filePath string // the payload's filePath, which scopes the call
	path     string // the payload's path (read_skill)
}

// newCall refuses a call from a finished turn, a payload that is not JSON, and
// a design outside the calling turn's scope, whichever tool is called.
func (h *Host) newCall(clientID, root, codeRoot string, payload json.RawMessage) (*toolCall, error) {
	if h.endedTurns[clientID] {
		return nil, errors.New("this agent turn has ended")
	}
	c := &toolCall{Host: h, turn: h.turns[clientID], clientID: clientID, root: root, codeRoot: codeRoot, payload: payload}
	var p struct {
		FilePath string `json:"filePath"`
		Path     string `json:"path"`
	}
	if len(payload) > 0 {
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, fmt.Errorf("invalid tool payload: %w", err)
		}
	}
	c.filePath, c.path = p.FilePath, p.Path
	if c.turn != nil && c.filePath != "" && !c.turn.allows(c.filePath) {
		return nil, c.turn.scopeError(c.filePath)
	}
	return c, nil
}

// decode reads the call's payload as T. A payload that does not fit T fails
// with invalid(err), the tool's own wording.
func decode[T any](c *toolCall, invalid func(error) error) (T, error) {
	var p T
	if err := json.Unmarshal(c.payload, &p); err != nil {
		return p, invalid(err)
	}
	return p, nil
}

// invalidPayload words a decode failure as "<tool>: invalid payload: <cause>".
func invalidPayload(tool string) func(error) error {
	return func(err error) error { return fmt.Errorf("%s: invalid payload: %w", tool, err) }
}

// fixedError words a decode failure as msg, the same message the tool gives
// for a missing field.
func fixedError(msg string) func(error) error {
	return func(error) error { return errors.New(msg) }
}

// edit runs an edit to the design at path in s. In an agent turn, all of the
// turn's edits to a design are one undo step and the design's state before the
// turn is kept.
func (c *toolCall) edit(path string, s *session.Session, run func() (any, error)) (any, error) {
	if c.turn == nil {
		return run()
	}
	var before []byte
	var was *ble.Document
	if c.turn.changed[s] == nil {
		var err error
		if before, err = s.Doc.Bytes(); err != nil {
			return nil, err
		}
		was = s.Doc.Clone()
	}
	s.WS.Coalesce("agent:" + c.turn.token)
	defer s.WS.Coalesce("")
	result, err := run()
	if err != nil || before == nil {
		return result, err
	}
	after, afterErr := s.Doc.Bytes()
	if afterErr != nil || string(after) == string(before) {
		return result, afterErr
	}
	change := &Change{Path: path, Before: was}
	c.turn.changed[s] = change
	c.turn.changes = append(c.turn.changes, change)
	c.env.RecordVersion(path, before, history.BeforeAgent)
	return result, nil
}

// toolNames lists the names of the tools offered to an agent, in the tool
// table's order. The tracking tools are offered only when tracking is on.
func toolNames(tracking bool) []string { return offeredToolNames(tracking, false) }

// offeredToolNames is toolNames for a host that may be headless, which has no
// editor window and so no browser.
func offeredToolNames(tracking, headless bool) []string {
	var names []string
	for _, t := range tools {
		if !t.internal && (tracking || !t.tracked) && (!headless || t.name != browserToolName) {
			names = append(names, t.name)
		}
	}
	return names
}

// ToolNames lists the names of the tools offered for the active project, sorted.
func (h *Host) ToolNames() []string {
	project := h.env.ActiveProject()
	names := offeredToolNames(project != nil && implementation.Enabled(project.Path), h.headless())
	slices.Sort(names)
	return names
}
