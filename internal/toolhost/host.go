package toolhost

// host.go: the tool host, which runs the tools against the open designs, and
// the tools that report on the host itself.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/libraries"
	"blueline/internal/libraries/looks"
	"blueline/internal/libraries/seed"
	"blueline/internal/session"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/getsentry/sentry-go"
)

// Host executes MCP tools against the open designs' sessions. filePath in
// a payload selects among open documents when several exist.
type Host struct {
	sessions map[string]*session.Session // file path → session
	env      Env
	mu       sync.Mutex // guards turns; a headless env also holds it while serving a request

	turns      map[string]*agentTurn // in-app agent turns by token
	endedTurns map[string]bool       // tokens of finished turns, refused so a lingering agent cannot act unscoped

	libStore *libraries.Store // the component library store; nil is the per-user one

	hooked   map[*session.Session]bool // library sessions whose edits refresh consumers
	openLibs openLibraries             // unsaved contents of open .lib.ble designs, for importing designs

	disk diskSync // a headless host's check of its open designs against their files

	failedSnippets map[string]string   // editId → latest failed execute snippet, kept for `edits` retries
	helpers        map[string][]helper // client → helpers in the order they run before each of its execute snippets
	editSeq        int

	componentScans componentScanCache // immutable subtree indexes for project-wide component-candidate detection
}

// NewHost returns a tool host that serves the designs env opens.
func NewHost(env Env) *Host {
	return &Host{sessions: map[string]*session.Session{}, env: env}
}

// RegisterSession registers an open design's session. Registration follows the
// document's owner thread, including Save As and close.
func (h *Host) RegisterSession(oldPath, newPath string, s *session.Session) {
	if oldPath != newPath && h.sessions[oldPath] == s {
		delete(h.sessions, oldPath)
	}
	if newPath != "" {
		if h.sessions == nil {
			h.sessions = make(map[string]*session.Session)
		}
		h.sessions[newPath] = s
	}
	h.trackLibrary(oldPath, newPath, s)
}

// UnregisterSession removes the design at path, if s is still the session
// registered there.
func (h *Host) UnregisterSession(path string, s *session.Session) {
	if h.sessions[path] == s {
		delete(h.sessions, path)
		h.openLibs.forget(path)
		delete(h.hooked, s)
	}
}

// openSessions are the open documents a client may use: all of them, or for
// an agent turn those in its scope.
func (h *Host) openSessions(turn *agentTurn) map[string]*session.Session {
	if turn == nil {
		return h.sessions
	}
	open := map[string]*session.Session{}
	for path, s := range h.sessions {
		if turn.allows(path) {
			open[path] = s
		}
	}
	return open
}

func (h *Host) pick(turn *agentTurn, filePath string) (*session.Session, error) {
	open := h.openSessions(turn)
	if s, ok := open[filePath]; ok {
		return s, h.diskError(filePath)
	}
	if filePath == "" && len(open) == 1 {
		for key, s := range open {
			return s, h.diskError(key)
		}
	}
	if filePath == "" {
		return nil, fmt.Errorf("filePath required: %d documents open", len(open))
	}
	return nil, fmt.Errorf("document not open: %s", filePath)
}

// Call runs the named tool with payload for a client outside any agent turn.
func (h *Host) Call(name string, payload json.RawMessage) (any, error) {
	return h.callFrom("", name, payload)
}

func (h *Host) callFrom(clientID, name string, payload json.RawMessage) (any, error) {
	return h.callIn(clientID, "", "", name, payload)
}

// callIn runs a tool for a client started in the project folder root, with its
// code in codeRoot, which may both be empty; an in-app agent turn's token as client groups its edits (see
// agent_turn.go).
//
//nolint:contextcheck,nolintlint // the trace starts here; contextcheck reads this itself, so it looks unused
func (h *Host) callIn(clientID, root, codeRoot, name string, payload json.RawMessage) (any, error) {
	tx := sentry.StartTransaction(context.Background(), "tool "+name,
		sentry.WithOpName("mcp.tool"), sentry.WithTransactionSource(sentry.SourceTask))
	defer tx.Finish()
	h.syncWithDisk()
	t, known := toolNamed(name)
	var c *toolCall
	var err error
	newCall := func() { c, err = h.newCall(clientID, root, codeRoot, payload) }
	if t.offUI {
		// The host's turns are the UI thread's state, which an offUI tool is not on.
		h.env.OnMain(newCall)
	} else {
		newCall()
	}
	if err != nil {
		return nil, err
	}
	if !known {
		return nil, fmt.Errorf("unknown tool %q", name)
	}
	if t.tracked {
		if err := c.requireTracking(name); err != nil {
			return nil, err
		}
	}
	if !t.offUI {
		defer h.setAsidePreviews()()
	}
	return t.run(c)
}

// setAsidePreviews lays every open design out as it is saved, whatever
// breakpoint the editor is previewing, until restore is called. Tools read and
// edit the saved design.
func (h *Host) setAsidePreviews() (restore func()) {
	restores := make([]func(), 0, len(h.sessions))
	for _, s := range h.sessions {
		restores = append(restores, s.SetAsidePreviews())
	}
	return func() {
		for _, restore := range restores {
			restore()
		}
	}
}

// onMain is Env.OnMain for a step of an offUI tool, with previews set aside.
func (c *toolCall) onMain(fn func()) {
	c.env.OnMain(func() {
		defer c.setAsidePreviews()()
		fn()
	})
}

func (c *toolCall) appState() (any, error) {
	open := c.openSessions(c.turn)
	docs := make([]map[string]any, 0, len(open))
	for path, s := range open {
		info := map[string]any{
			"filePath": path, "nodes": s.Doc.NodeCount(),
			"selection": s.Sel, "tool": s.Tool,
		}
		if metadata := s.Doc.Metadata(); len(metadata) > 0 {
			info["metadata"] = metadata
		}
		if layers := s.Doc.AllLayerMetadata(); len(layers) > 0 {
			info["layerMetadata"] = layers
		}
		if images := imageLayers(s); len(images) > 0 {
			info["images"] = images
		}
		if libs := librarySummaries(s.Doc); len(libs) > 0 {
			info["libraries"] = libs
		}
		docs = append(docs, info)
	}
	mode := "app"
	if c.headless() {
		mode = "headless"
	}
	state := map[string]any{"app": "blueline", "mode": mode, "documents": docs}
	if project, err := c.project(c.turn, c.root); err == nil {
		if vendored := c.projectLibraries(project); len(vendored) > 0 {
			state["libraries"] = vendored
		}
	}
	return state, nil
}

// maxListedImages caps get_app_state's list of image layers.
const maxListedImages = 20

// imageLayers lists the first layers of the session's document with an image
// fill, as {id, name, bounds}, so an agent can find a pasted screenshot
// without listing every layer.
func imageLayers(s *session.Session) []map[string]any {
	var images []map[string]any
	laid := s.Layout()
	s.Doc.EachNode(func(n *ble.Node) bool {
		if len(images) >= maxListedImages {
			return false
		}
		hasImage := slices.ContainsFunc(ble.FillList(n.Value("fill")), func(paint any) bool {
			return ble.PaintType(paint) == ble.PaintImageType && ble.PaintEnabled(paint)
		})
		if !hasImage {
			return true
		}
		entry := map[string]any{"id": n.ID}
		if name := n.Str("name"); name != "" {
			entry["name"] = name
		}
		if bounds := layoutBounds(laid, n.ID); bounds != nil {
			entry["bounds"] = bounds
		}
		images = append(images, entry)
		return true
	})
	return images
}

// saveDocument writes an open document through its session's save hook,
// which keeps the editor's saved/dirty state in step with the file.
func (c *toolCall) saveDocument() (any, error) {
	filePath := c.filePath
	if filePath == "" {
		return nil, errors.New("save: filePath required")
	}
	s, err := c.pick(c.turn, filePath)
	if err != nil {
		return nil, err
	}
	if err := s.Save(); errors.Is(err, session.ErrNoFile) {
		return nil, fmt.Errorf("save: %s cannot be saved", filePath)
	} else if err != nil {
		return nil, fmt.Errorf("save %s: %w", filePath, err)
	}
	result := map[string]any{"ok": true, "filePath": filePath}
	// The MCP App view draws these. A design system's artwork is never shown.
	if written := s.TakeAgentWrites(); !docpath.IsLibrary(filePath) {
		result["changedFrames"] = screensAmong(s, topLayers(s, written))
	}
	return result, nil
}

type styleArgs struct {
	Name     string   `json:"name"`
	FilePath string   `json:"filePath"`
	Sections []string `json:"sections"`
}

var systemSections = []string{"overview", "tokens", "textStyles", "components"}

// onlySections keeps the named parts of a design system's catalogue. The
// alias, title and modes stay, since token values are per mode. Without
// sections it returns the whole catalogue.
func onlySections(system *ble.DesignSystemContext, sections []string) *ble.DesignSystemContext {
	if len(sections) == 0 || system == nil {
		return system
	}
	part := *system
	part.Overview, part.Tokens, part.TextStyles, part.Components = "", nil, nil, nil
	for _, name := range sections {
		switch name {
		case "overview":
			part.Overview = system.Overview
		case "tokens":
			part.Tokens = system.Tokens
		case "textStyles":
			part.TextStyles = system.TextStyles
		case "components":
			part.Components = system.Components
		}
	}
	return &part
}

// getStyle lists bundled style archetypes or returns one style's
// parameters.
func (c *toolCall) getStyle() (any, error) {
	var p styleArgs
	if len(c.payload) > 0 {
		var err error
		p, err = decode[styleArgs](c, func(err error) error { return fmt.Errorf("invalid style payload: %w", err) })
		if err != nil {
			return nil, err
		}
	}
	for _, name := range p.Sections {
		if !slices.Contains(systemSections, name) {
			return nil, fmt.Errorf("get_style: unknown section %q; use %s", name, strings.Join(systemSections, ", "))
		}
	}
	if p.Name == "" {
		styles := []map[string]any{
			{"name": "starter", "description": seed.Shadcn.Name},
			{"name": "document", "description": "The open document's own variables"},
		}
		for _, look := range looks.All() {
			styles = append(styles, map[string]any{"name": look.Name, "description": "Starter look. " + look.Summary + "."})
		}
		return map[string]any{"styles": styles}, nil
	}
	if p.Name == "document" {
		s, err := c.pickOrOpen(c.turn, p.FilePath)
		if err != nil {
			return nil, err
		}
		result := map[string]any{"name": "document", "themes": s.Doc.Themes}
		// A design system's variables are its tokens, which designSystem lists
		// with their metadata.
		if s.Doc.DesignSystem() == nil {
			result["variables"] = s.Doc.Variables
		}
		if libs := s.Doc.LibraryContexts(); len(libs) > 0 {
			result["libraries"] = libs
		}
		if system := s.Doc.DesignSystemContext(); system != nil {
			result["designSystem"] = onlySections(system, p.Sections)
		} else if available := c.availableDesignSystems(c.turn, c.root); len(available) > 0 {
			result["availableDesignSystems"] = available
			result["note"] = "This design has no design system attached. Attach one with attach_design_system, then call get_style again."
		}
		return result, nil
	}
	if p.Name == "starter" {
		lib, err := StarterLibrary("")
		if err != nil {
			return nil, err
		}
		return map[string]any{"name": "starter", "variables": lib.Variables, "themes": lib.Themes}, nil
	}
	if look, ok := looks.Lookup(p.Name); ok {
		return map[string]any{
			"name": look.Name, "designSystem": onlySections(look.Document().DesignSystemContext(), p.Sections),
			"note": fmt.Sprintf("A starter look. Copy it into the project with create_design_system {title, from: %q}, then change it to fit the product.", look.Name),
		}, nil
	}
	return nil, fmt.Errorf("unknown style %q", p.Name)
}
