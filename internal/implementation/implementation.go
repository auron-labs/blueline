// Package implementation records which design nodes a project has implemented
// in code, and tells whether the design or the code has changed since. The
// records live in the project's .blueline/implementation.json, which a project
// can turn off; nothing is written to the designs themselves.
package implementation

import (
	"blueline/internal/appdata"
	"blueline/internal/atomicfile"
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/projects"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/auron-labs/mygo/framework/logging"
)

const (
	fileName    = "implementation.json"
	fileVersion = 1
)

// ErrNotEnabled is returned when a project has not turned tracking on.
var ErrNotEnabled = errors.New("implementation tracking is off for this project")

// File is the project's implementation.json.
type File struct {
	Version int    `json:"version"`
	Enabled bool   `json:"enabled"`
	Links   []Link `json:"links"`
	// UIPaths are the folders and files, relative to the project root, that
	// hold interface code. Code there that no link names is reported.
	UIPaths []string `json:"uiPaths,omitempty"`
	Ignore  Ignored  `json:"ignore,omitzero"`
}

// Link records that a design node was implemented in code, with the hashes of
// the design and the code at that time.
type Link struct {
	Design     string     `json:"design"` // relative to .blueline/, forward slashes
	Node       string     `json:"node"`
	DesignHash string     `json:"designHash"`
	Code       []CodeFile `json:"code"`
	StampedAt  string     `json:"stampedAt"`
}

// CodeFile is a code file of a link: its path relative to the project root,
// forward slashes, and the hash of its bytes.
type CodeFile struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
}

// Path is the sidecar file of the project at root.
func Path(root string) string { return filepath.Join(projects.DesignDir(root), fileName) }

// Load reads the project's file. A project without one has tracking on and no links.
func Load(root string) (File, error) {
	data, err := os.ReadFile(filepath.Clean(Path(root)))
	if errors.Is(err, os.ErrNotExist) {
		return File{Version: fileVersion, Enabled: true}, nil
	}
	if err != nil {
		return File{}, fmt.Errorf("read %s: %w", Path(root), err)
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return File{}, fmt.Errorf("%s: %w", Path(root), err)
	}
	if f.Version != fileVersion {
		return File{}, fmt.Errorf("%s: unsupported version %d (supported: %d)", Path(root), f.Version, fileVersion)
	}
	return f, nil
}

// Enabled reports whether the project at root tracks implementation. A file
// that cannot be read leaves tracking off.
func Enabled(root string) bool {
	f, err := Load(root)
	return err == nil && f.Enabled
}

func (f File) save(root string) error {
	f.Version = fileVersion
	if f.Links == nil {
		f.Links = []Link{}
	}
	if err := projects.Initialize(projects.Project{Path: root}); err != nil {
		return err
	}
	return atomicfile.WriteJSON(Path(root), f, 0o644)
}

// SetEnabled turns tracking on or off, creating the file if needed and keeping
// the links.
func SetEnabled(root string, on bool) error {
	f, err := Load(root)
	if err != nil {
		return err
	}
	if f.Enabled == on {
		return nil
	}
	f.Enabled = on
	return f.save(root)
}

// Find returns the link of a node in a design.
func (f File) Find(design, node string) (Link, bool) {
	for _, l := range f.Links {
		if l.Design == design && l.Node == node {
			return l, true
		}
	}
	return Link{}, false
}

// ForDesign returns the links of a design.
func (f File) ForDesign(design string) []Link {
	var links []Link
	for _, l := range f.Links {
		if l.Design == design {
			links = append(links, l)
		}
	}
	return links
}

// DesignRel is the name of the design at path as a link records it: relative
// to the project's .blueline folder.
func DesignRel(root, path string) (string, error) {
	rel, ok := (projects.Project{Path: root}).Rel(path)
	if !ok {
		return "", fmt.Errorf("%s is not a design of this project", path)
	}
	return rel, nil
}

// DesignPath is the file of a link's design.
func DesignPath(root, design string) string {
	return filepath.Join(projects.DesignDir(root), filepath.FromSlash(design))
}

// LoadDesign reads a design from the project's folder. It returns nil for a
// design that no longer exists.
func LoadDesign(root, design string) (*ble.Document, error) {
	path := DesignPath(root, design)
	f, err := os.Open(filepath.Clean(path))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil //nolint:nilnil // a design that is gone is a result, not a failure
	}
	if err != nil {
		return nil, fmt.Errorf("read design: %w", err)
	}
	defer func() { _ = f.Close() }()
	return ble.Parse(f, filepath.Dir(path))
}

// FindProjectRoot is the nearest folder at or above dir that holds a
// .blueline folder or is a registered project, which has none before its first
// design, or "". The search stops at the home folder, whose .blueline is
// appdata.RuntimeDir, not a design folder.
func FindProjectRoot(dir string) string {
	runtimeDir, err := appdata.RuntimeDir()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "FindProjectRoot", "implementation", err)
	}
	registered, err := projects.Load()
	if err != nil {
		logging.ReportUnexpected(context.Background(), slog.Default(), "FindProjectRoot", "implementation", fmt.Errorf("find the project of %s: %w", dir, err))
	}
	for projects.DesignDir(dir) != runtimeDir {
		if fi, err := os.Stat(projects.DesignDir(dir)); err == nil && fi.IsDir() {
			return dir
		}
		if canonical := docpath.Canonical(dir); slices.ContainsFunc(registered, func(p projects.Project) bool { return p.Path == canonical }) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

// DiscoverRoot is the project folder for a client started in dir: the git
// repository holding it (the main worktree's folder for a linked worktree),
// else what FindProjectRoot finds. It is "" when neither exists.
func DiscoverRoot(dir string) string {
	if root := projects.GitRoot(dir); root != "" {
		return root
	}
	return FindProjectRoot(dir)
}

// Linkable returns the node a link may point at: a top-level node of the
// document, or a component.
func Linkable(d *ble.Document, id string) (*ble.Node, error) {
	n := d.FindLocal(id)
	if n == nil {
		return nil, fmt.Errorf("no node %q in this design", id)
	}
	if !isLinkable(n) {
		return nil, fmt.Errorf("node %q is not a screen or component; link a top-level node or a component", id)
	}
	return n, nil
}

// A section groups screens on the canvas and is not one itself.
func isLinkable(n *ble.Node) bool {
	return n.Type != ble.SectionType && (n.Parent() == nil || n.Reusable())
}

// LinkableNodes lists the document's screens and components.
func LinkableNodes(d *ble.Document) []*ble.Node {
	var nodes []*ble.Node
	d.EachNode(func(n *ble.Node) bool {
		if isLinkable(n) {
			nodes = append(nodes, n)
		}
		return true
	})
	return nodes
}

// DesignHash hashes the node's subtree as stored: token bindings stay token
// names and instances stay a ref with their overrides, so a token's value or a
// referenced component changing does not change the hash of what uses it. It
// leaves out what does not change how the node itself renders: layer names,
// and the root's own x and y, its position on the canvas. Comments, agent
// marks and the rest of the Blueline metadata live on the document, not on
// nodes, so they are not part of it.
func DesignHash(n *ble.Node) (string, error) {
	data, err := json.Marshal(projection(n, true)) // maps marshal with sorted keys
	if err != nil {
		return "", fmt.Errorf("hash node %s: %w", n.ID, err)
	}
	return hashBytes(data), nil
}

// layerProps is the part of a node's projection that is its own, without its children.
func layerProps(n *ble.Node, root bool) map[string]any {
	m := map[string]any{"id": n.ID, "type": n.Type}
	for k, v := range n.Props() {
		if k == "name" || (root && (k == "x" || k == "y")) {
			continue
		}
		m[k] = v
	}
	return m
}

func projection(n *ble.Node, root bool) map[string]any {
	m := layerProps(n, root)
	if len(n.Children()) > 0 {
		children := make([]map[string]any, len(n.Children()))
		for i, c := range n.Children() {
			children[i] = projection(c, false)
		}
		m["children"] = children
	}
	return m
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// resolveCode finds a code file of the project: path is absolute or relative
// to root. It returns the file's location and its path relative to root.
func resolveCode(root, path string) (abs, rel string, err error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, filepath.FromSlash(path))
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", fmt.Errorf("project folder: %w", err)
	}
	abs, err = filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("%s does not exist", path)
	}
	if err != nil {
		return "", "", fmt.Errorf("%s: %w", path, err)
	}
	rel, err = filepath.Rel(realRoot, abs)
	if err != nil || escapes(rel) {
		return "", "", fmt.Errorf("%s is outside the project", path)
	}
	if fi, err := os.Stat(abs); err != nil || fi.IsDir() {
		return "", "", fmt.Errorf("%s is not a file", path)
	}
	return abs, filepath.ToSlash(rel), nil
}

// escapes reports whether rel, a path relative to the project root, leaves it.
func escapes(rel string) bool {
	return rel == ".." || strings.HasPrefix(filepath.ToSlash(rel), "../")
}

func hashFile(path string) (string, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Mark stamps the link of node n of design with the current hashes of the
// design and its code files. codePaths replace the link's files; without them
// an existing link keeps its own, and a new link needs some.
func Mark(root, design string, n *ble.Node, codePaths []string) (Link, error) {
	hash, err := DesignHash(n)
	if err != nil {
		return Link{}, err
	}
	return mark(root, design, n.ID, hash, codePaths)
}

// MarkTokens stamps the link of a design system's tokens, as Mark does a node.
func MarkTokens(root, design string, d *ble.Document, codePaths []string) (Link, error) {
	if _, err := LinkName(d, TokensNode); err != nil {
		return Link{}, err
	}
	hash, err := tokensHash(d)
	if err != nil {
		return Link{}, err
	}
	return mark(root, design, TokensNode, hash, codePaths)
}

func mark(root, design, node, designHash string, codePaths []string) (Link, error) {
	f, err := Load(root)
	if err != nil {
		return Link{}, err
	}
	if !f.Enabled {
		return Link{}, ErrNotEnabled
	}
	link, err := f.stamp(root, design, node, designHash, codePaths)
	if err != nil {
		return Link{}, err
	}
	return link, f.save(root)
}

// Entry is a node of a design and the code files that implement it.
type Entry struct {
	Node      string   `json:"nodeId"`
	CodePaths []string `json:"codePaths"`
}

// MarkAll stamps every entry as Mark and MarkTokens do, in one write: when an
// entry cannot be stamped, none is, and the error names it.
func MarkAll(root, design string, d *ble.Document, entries []Entry) error {
	f, err := Load(root)
	if err != nil {
		return err
	}
	if !f.Enabled {
		return ErrNotEnabled
	}
	for _, e := range entries {
		var hash string
		if e.Node == TokensNode {
			if _, err = LinkName(d, e.Node); err == nil {
				hash, err = tokensHash(d)
			}
		} else {
			var n *ble.Node
			if n, err = Linkable(d, e.Node); err == nil {
				hash, err = DesignHash(n)
			}
		}
		if err == nil {
			_, err = f.stamp(root, design, e.Node, hash, e.CodePaths)
		}
		if err != nil {
			return fmt.Errorf("node %q: %w", e.Node, err)
		}
	}
	return f.save(root)
}

// stamp sets the link of node in f, which the caller saves.
func (f *File) stamp(root, design, node, designHash string, codePaths []string) (Link, error) {
	previous, linked := f.Find(design, node)
	if len(codePaths) == 0 {
		if !linked {
			return Link{}, errors.New("codePaths is required to link a node to its code")
		}
		for _, c := range previous.Code {
			codePaths = append(codePaths, c.Path)
		}
	}
	link := Link{Design: design, Node: node, DesignHash: designHash, StampedAt: time.Now().UTC().Format(time.RFC3339)}
	seen := map[string]bool{}
	for _, p := range codePaths {
		abs, rel, err := resolveCode(root, p)
		if err != nil {
			return Link{}, err
		}
		if seen[rel] {
			continue
		}
		seen[rel] = true
		hash, err := hashFile(abs)
		if err != nil {
			return Link{}, err
		}
		link.Code = append(link.Code, CodeFile{Path: rel, Hash: hash})
	}
	if linked {
		for i, l := range f.Links {
			if l.Design == design && l.Node == node {
				f.Links[i] = link
			}
		}
	} else {
		f.Links = append(f.Links, link)
	}
	return link, nil
}

// Rename keeps links and ignored screens on their designs after the design or
// folder from, inside .blueline, was renamed or moved to to.
func Rename(root, from, to string) error {
	f, err := Load(root)
	if err != nil {
		return err
	}
	changed := false
	renamed := func(design string) string {
		rest, ok := strings.CutPrefix(design, from)
		if !ok || rest != "" && rest[0] != '/' || from == to {
			return design
		}
		changed = true
		return to + rest
	}
	for i := range f.Links {
		f.Links[i].Design = renamed(f.Links[i].Design)
	}
	for i := range f.Ignore.Nodes {
		f.Ignore.Nodes[i].Design = renamed(f.Ignore.Nodes[i].Design)
	}
	if !changed {
		return nil
	}
	return f.save(root)
}

// Merged moves the links and ignored screens of the design from, which is
// about to be deleted, to the design to that now holds its layers, under the
// ids in renamed. before and after are the two designs. A link whose design had
// not changed since it was stamped is stamped with the layer as it is now.
func Merged(root, from, to string, before, after *ble.Document, renamed map[string]string) error {
	f, err := Load(root)
	if err != nil {
		return err
	}
	name := func(id string) string {
		if n, ok := renamed[id]; ok {
			return n
		}
		return id
	}
	changed := false
	for i := range f.Links {
		l := &f.Links[i]
		if l.Design != from {
			continue
		}
		changed = true
		node := name(l.Node)
		if was, is := before.FindLocal(l.Node), after.FindLocal(node); was != nil && is != nil {
			old, err := DesignHash(was)
			if err != nil {
				return err
			}
			if old == l.DesignHash {
				if l.DesignHash, err = DesignHash(is); err != nil {
					return err
				}
			}
		}
		l.Design, l.Node = to, node
	}
	for i := range f.Ignore.Nodes {
		if n := &f.Ignore.Nodes[i]; n.Design == from {
			n.Design, n.Node, changed = to, name(n.Node), true
		}
	}
	if !changed {
		return nil
	}
	return f.save(root)
}

// Unlink removes the link of a node and reports whether there was one.
func Unlink(root, design, node string) (bool, error) {
	f, err := Load(root)
	if err != nil {
		return false, err
	}
	if !f.Enabled {
		return false, ErrNotEnabled
	}
	before := len(f.Links)
	f.Links = slices.DeleteFunc(f.Links, func(l Link) bool { return l.Design == design && l.Node == node })
	if len(f.Links) == before {
		return false, nil
	}
	return true, f.save(root)
}

// Status says how a link stands. It is derived when asked and never stored.
type Status string

const (
	// InSync means the design and the code match the stamp.
	InSync Status = "in_sync"
	// DesignAhead means the design changed since the stamp.
	DesignAhead Status = "design_ahead"
	// Unverified means the design matches, but a code file changed or is gone.
	Unverified Status = "unverified"
	// DesignMissing means the design or its node no longer exists.
	DesignMissing Status = "design_missing"
)

// CodeState is a code file of a link compared with its stamp.
type CodeState struct {
	Path    string `json:"path"`
	Changed bool   `json:"changed"`
	Missing bool   `json:"missing"`
	// Compared marks a theme file compared by token value, not by hash.
	Compared bool `json:"compared,omitempty"`
}

// Check is a link's status and the state of each of its code files.
type Check struct {
	Status     Status      `json:"status"`
	Code       []CodeState `json:"code"`
	TokenDrift *TokenDrift `json:"tokenDrift,omitempty"`
}

// Changed lists the code files that differ from the stamp or are missing.
func (c Check) Changed() []string {
	var paths []string
	for _, f := range c.Code {
		if f.Changed || f.Missing {
			paths = append(paths, f.Path)
		}
	}
	return paths
}

// Check compares the link with its design, nil when the design file no longer
// exists, and with its code files under root.
func (l Link) Check(root string, design *ble.Document) (Check, error) {
	hash, found, err := linkHash(design, l.Node)
	if err != nil {
		return Check{}, err
	}
	if !found {
		return Check{Status: DesignMissing}, nil
	}
	result := Check{Status: InSync, Code: make([]CodeState, len(l.Code))}
	var drift TokenDrift
	declared, allCompared := map[string]bool{}, true
	for i, c := range l.Code {
		state := CodeState{Path: c.Path}
		abs, _, err := resolveCode(root, c.Path)
		if err != nil {
			state.Missing = true
		} else if cmp, ok := l.compareTheme(design, abs); ok {
			state.Compared, state.Changed = true, len(cmp.differs) > 0
			drift.Differs = append(drift.Differs, cmp.differs...)
			maps.Copy(declared, cmp.declared)
		} else if current, err := hashFile(abs); err != nil {
			state.Missing = true
		} else {
			state.Changed = current != c.Hash
		}
		allCompared = allCompared && state.Compared
		result.Code[i] = state
	}
	if allCompared && len(l.Code) > 0 {
		for name := range design.Variables {
			if !declared[name] {
				drift.Missing = append(drift.Missing, name)
			}
		}
		slices.Sort(drift.Missing)
	}
	if len(drift.Differs)+len(drift.Missing) > 0 {
		result.TokenDrift = &drift
	}
	switch {
	case hash != l.DesignHash:
		result.Status = DesignAhead
	case len(result.Changed()) > 0:
		result.Status = Unverified
	}
	return result, nil
}

// compareTheme compares a code file by token value when the link is the
// tokens link and the file declares the system's tokens.
func (l Link) compareTheme(design *ble.Document, abs string) (cssTheme, bool) {
	if l.Node != TokensNode {
		return cssTheme{}, false
	}
	return compareCSS(design, abs)
}
