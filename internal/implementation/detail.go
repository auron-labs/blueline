package implementation

// detail.go says what changed since a link was stamped. A link stores hashes,
// not contents, so the stamped version is found in git history by hash.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/gitrepo"
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// historyDepth is how many commits of a file are searched for the stamped version.
const historyDepth = 200

// maxDesignChanges caps the design changes a Detail lists.
const maxDesignChanges = 50

// CodeChange is a changed code file against the version that was stamped.
type CodeChange struct {
	Path    string `json:"path"`
	Base    string `json:"base"` // the commit holding the stamped version
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// DesignChange is one change to a layer since the stamp. Change is "added",
// "removed" or "changed"; a changed layer names the Property and its values.
type DesignChange struct {
	Layer    string `json:"layer"`
	Name     string `json:"name,omitempty"`
	Change   string `json:"change"`
	Property string `json:"property,omitempty"`
	Before   any    `json:"before,omitempty"`
	After    any    `json:"after,omitempty"`
}

// DesignChanges lists the first changes and counts all of them.
type DesignChanges struct {
	Total   int            `json:"total"`
	Changes []DesignChange `json:"changes"`
}

// Detail is what changed since the stamp. A part is absent when the stamped
// version cannot be found: not a git repository, no git, or the stamped
// content was never committed.
type Detail struct {
	Code   []CodeChange   `json:"code,omitempty"`
	Design *DesignChanges `json:"design,omitempty"`
}

// Detail describes how the link differs from its stamp, given its current
// Check. Its design is in the project at root and its code in codeRoot, as for
// Mark. It runs git, so it is not for the inspector's poll.
func (l Link) Detail(root, codeRoot string, design *ble.Document, check Check) Detail {
	var d Detail
	if check.Status != Unverified && (check.Status != DesignAhead || design == nil) {
		return d
	}
	if _, ok, err := gitrepo.Find(root); !ok {
		if err != nil {
			slog.Warn("implementation detail left out", "project", root, "error", err)
		}
		return d
	}
	var err error
	if check.Status == DesignAhead {
		d.Design, err = l.designChanges(root, design)
	} else {
		for i, c := range l.Code {
			// A theme file compared by value has no stamped version to diff.
			if state := check.Code[i]; (state.Changed || state.Missing) && !state.Compared {
				change, found, changeErr := codeChange(codeRoot, c)
				if found {
					d.Code = append(d.Code, change)
				}
				err = errors.Join(err, changeErr)
			}
		}
	}
	if err != nil {
		slog.Warn("implementation detail incomplete", "project", root, "design", l.Design, "node", l.Node, "error", err)
	}
	return d
}

func codeChange(codeRoot string, c CodeFile) (CodeChange, bool, error) {
	base, err := baseCommit(codeRoot, c.Path, c.Hash, func(data []byte) bool { return hashBytes(data) == c.Hash })
	if base == "" {
		return CodeChange{}, false, err
	}
	out, err := gitrepo.Run(context.Background(), codeRoot, nil, "diff", "--numstat", base, "--", c.Path)
	if err != nil {
		return CodeChange{}, false, err
	}
	// "<added>\t<removed>\t<path>"; binary files count "-" and read as 0.
	fields := strings.Fields(string(out))
	change := CodeChange{Path: c.Path, Base: base}
	if len(fields) >= 2 {
		change.Added, _ = strconv.Atoi(fields[0])
		change.Removed, _ = strconv.Atoi(fields[1])
	}
	return change, true, nil
}

func (l Link) designChanges(root string, current *ble.Document) (*DesignChanges, error) {
	rel := path.Join(docpath.DesignDirName, l.Design)
	matches := func(data []byte) bool {
		hash, found, err := linkHash(l.parse(root, data), l.Node)
		return err == nil && found && hash == l.DesignHash
	}
	base, err := baseCommit(root, rel, l.DesignHash, matches)
	if base == "" {
		return nil, err
	}
	data, err := gitrepo.Run(context.Background(), root, nil, "cat-file", "blob", base+":./"+rel)
	if err != nil {
		return nil, err
	}
	before := l.parse(root, data)
	var changes []DesignChange
	if l.Node == TokensNode {
		changes = diffTokens(before, current)
	} else {
		was, now := before.FindLocal(l.Node), current.FindLocal(l.Node)
		if was == nil || now == nil {
			return nil, nil //nolint:nilnil // a layer missing from either version has no changes to list
		}
		changes = diffLayers(was, now)
	}
	total := len(changes)
	return &DesignChanges{Total: total, Changes: changes[:min(total, maxDesignChanges)]}, nil
}

// parse reads a version of the link's design, nil when it cannot be parsed.
func (l Link) parse(root string, data []byte) *ble.Document {
	doc, err := ble.Parse(bytes.NewReader(data), filepath.Dir(DesignPath(root, l.Design)))
	if err != nil {
		return nil
	}
	return doc
}

// layer is a node as the design hash sees it, without its descendants.
type layer struct {
	name  string
	props map[string]any
}

func layers(root *ble.Node) (ids []string, byID map[string]layer) {
	byID = map[string]layer{}
	var walk func(n *ble.Node, isRoot bool)
	walk = func(n *ble.Node, isRoot bool) {
		props := layerProps(n, isRoot)
		if len(n.Children()) > 0 {
			childIDs := make([]string, len(n.Children()))
			for i, c := range n.Children() {
				childIDs[i] = c.ID
				walk(c, false)
			}
			props["children"] = childIDs
		}
		ids = append(ids, n.ID)
		byID[n.ID] = layer{n.Name(), props}
	}
	walk(root, true)
	return ids, byID
}

// diffLayers compares two versions of a node's subtree by layer id.
func diffLayers(before, after *ble.Node) []DesignChange {
	beforeIDs, was := layers(before)
	afterIDs, is := layers(after)
	var changes []DesignChange
	for _, id := range beforeIDs {
		if _, ok := is[id]; !ok {
			changes = append(changes, DesignChange{Layer: id, Name: was[id].name, Change: "removed"})
		}
	}
	for _, id := range afterIDs {
		old, ok := was[id]
		if !ok {
			changes = append(changes, DesignChange{Layer: id, Name: is[id].name, Change: "added"})
			continue
		}
		keys := map[string]bool{}
		for k := range old.props {
			keys[k] = true
		}
		for k := range is[id].props {
			keys[k] = true
		}
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			if !reflect.DeepEqual(old.props[k], is[id].props[k]) {
				changes = append(changes, DesignChange{Layer: id, Name: is[id].name, Change: "changed", Property: k, Before: old.props[k], After: is[id].props[k]})
			}
		}
	}
	return changes
}

var (
	baseMu    sync.Mutex
	baseCache = map[string]string{} // path and stamped hash to the commit that holds it
)

// baseCommit is the newest commit whose version of file, a path relative to
// root, satisfies matches, or "" when there is none. hash is the stamp, which
// keys the cache; only found commits are cached, since a stamp may be
// committed later.
func baseCommit(root, file, hash string, matches func([]byte) bool) (string, error) {
	key := root + "\x00" + file + "\x00" + hash
	baseMu.Lock()
	cached := baseCache[key]
	baseMu.Unlock()
	if cached != "" {
		return cached, nil
	}
	out, err := gitrepo.Run(context.Background(), root, nil, "log", "--format=%H", "-n", strconv.Itoa(historyDepth), "--", file)
	if err != nil {
		return "", err
	}
	commits := strings.Fields(string(out))
	var specs strings.Builder
	for _, c := range commits {
		specs.WriteString(c + ":./" + file + "\n")
	}
	out, err = gitrepo.Run(context.Background(), root, strings.NewReader(specs.String()), "cat-file", "--batch")
	if err != nil {
		return "", err
	}
	r := bufio.NewReader(bytes.NewReader(out))
	for _, commit := range commits {
		header, err := r.ReadString('\n')
		if err != nil {
			return "", fmt.Errorf("read git cat-file output: %w", err)
		}
		// "<oid> blob <size>" then the content and a newline; a version
		// that does not exist reads "<spec> missing".
		f := strings.Fields(header)
		if len(f) != 3 || f[1] != "blob" {
			continue
		}
		size, err := strconv.Atoi(f[2])
		if err != nil {
			return "", fmt.Errorf("read git cat-file output: %w", err)
		}
		data := make([]byte, size+1)
		if _, err := io.ReadFull(r, data); err != nil {
			return "", fmt.Errorf("read git cat-file output: %w", err)
		}
		if matches(data[:size]) {
			baseMu.Lock()
			baseCache[key] = commit
			baseMu.Unlock()
			return commit, nil
		}
	}
	return "", nil
}
