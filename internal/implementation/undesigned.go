package implementation

// undesigned.go finds interface code that no design is linked to, and holds
// what a project has set aside as not meant to be tracked.

import (
	"blueline/internal/gitrepo"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Ignored is what a project does not want reported: code files and screens
// or components with no link.
type Ignored struct {
	// Code entries are matched with path.Match against a file's path and its
	// base name; an entry that matches a folder covers what is under it.
	Code  []string      `json:"code,omitempty"`
	Nodes []IgnoredNode `json:"nodes,omitempty"`
}

// IgnoredNode is a screen or component set aside, as a link names its design.
type IgnoredNode struct {
	Design string `json:"design"`
	Node   string `json:"node"`
}

func (f File) ignoresNode(design, node string) bool {
	return slices.Contains(f.Ignore.Nodes, IgnoredNode{design, node})
}

// ignoresCode reports whether file, a path relative to the project root with
// forward slashes, or a folder above it matches an ignore entry.
func (f File) ignoresCode(file string) bool {
	for p := file; p != "." && p != "/"; p = path.Dir(p) {
		for _, pattern := range f.Ignore.Code {
			full, _ := path.Match(pattern, p)
			base, _ := path.Match(pattern, path.Base(p))
			// A name with pattern characters, such as [id].go, matches itself.
			if full || base || pattern == p || pattern == path.Base(p) {
				return true
			}
		}
	}
	return false
}

// Undesigned lists the files under the project's uiPaths in codeRoot that no
// link names and the ignore list does not cover, sorted.
func Undesigned(codeRoot string, f File) ([]string, error) {
	linked := map[string]bool{}
	for _, l := range f.Links {
		for _, c := range l.Code {
			linked[c.Path] = true
		}
	}
	files := []string{}
	if len(f.UIPaths) == 0 {
		return files, nil
	}
	all, err := uiFiles(codeRoot, f.UIPaths)
	if err != nil {
		return nil, err
	}
	for _, p := range all {
		if !linked[p] && !f.ignoresCode(p) {
			files = append(files, p)
		}
	}
	slices.Sort(files)
	return slices.Compact(files), nil
}

// uiFiles lists the files under paths: the ones git tracks or would not
// ignore, or every file when the project is not a git repository.
func uiFiles(root string, paths []string) ([]string, error) {
	_, inGit, err := gitrepo.Find(root)
	if err != nil {
		return nil, fmt.Errorf("list interface code: %w", err)
	}
	if inGit {
		out, err := gitrepo.Run(context.Background(), root, nil, append([]string{"ls-files", "--cached", "--others", "--exclude-standard", "-z", "--"}, paths...)...)
		if err != nil {
			return nil, fmt.Errorf("list interface code: %w", err)
		}
		return strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 }), nil
	}
	// Outside git there is no ignore list, so dependency folders are walked too.
	var files []string
	for _, p := range paths {
		err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(p)), func(abs string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if d.IsDir() && d.Name() == ".git" {
				return fs.SkipDir
			}
			if d.Type().IsRegular() {
				rel, err := filepath.Rel(root, abs)
				if err != nil {
					return fmt.Errorf("%s: %w", abs, err)
				}
				files = append(files, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("list %s: %w", p, err)
		}
	}
	return files, nil
}

// update loads the project's file, which must track implementation, applies
// change and saves it when change reports a difference.
func update(root string, change func(*File) bool) error {
	f, err := Load(root)
	if err != nil {
		return err
	}
	if !f.Enabled {
		return ErrNotEnabled
	}
	if !change(&f) {
		return nil
	}
	return f.save(root)
}

// insideProject is p, absolute or relative to root, as a cleaned path relative
// to root with forward slashes. Unlike a code file of a link it need not exist:
// it may be a folder or a pattern.
func insideProject(root, p string) (string, error) {
	if filepath.IsAbs(p) {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return "", fmt.Errorf("%s is outside the project", p)
		}
		p = rel
	}
	rel := path.Clean(filepath.ToSlash(p))
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%s is outside the project", p)
	}
	return rel, nil
}

// SetUIPaths replaces the folders and files that hold the project's interface
// code, relative to the project root.
func SetUIPaths(root string, paths []string) error {
	var cleaned []string
	for _, p := range paths {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		rel, err := insideProject(root, p)
		if err != nil {
			return err
		}
		cleaned = append(cleaned, rel)
	}
	return update(root, func(f *File) bool {
		changed := !slices.Equal(f.UIPaths, cleaned) && (len(f.UIPaths) > 0 || len(cleaned) > 0)
		f.UIPaths = cleaned
		return changed
	})
}

// SetCodeIgnored adds or removes an ignore entry for code, a path absolute or
// relative to codeRoot.
func SetCodeIgnored(root, codeRoot, code string, ignored bool) error {
	code, err := insideProject(codeRoot, code)
	if err != nil {
		return err
	}
	return update(root, func(f *File) bool {
		before := len(f.Ignore.Code)
		f.Ignore.Code = slices.DeleteFunc(f.Ignore.Code, func(c string) bool { return c == code })
		if ignored {
			f.Ignore.Code = append(f.Ignore.Code, code)
		}
		return ignored || len(f.Ignore.Code) != before
	})
}

// SetNodeIgnored adds or removes a screen or component of design from the
// ones left out of the unlinked list.
func SetNodeIgnored(root, design, node string, ignored bool) error {
	entry := IgnoredNode{design, node}
	return update(root, func(f *File) bool {
		before := len(f.Ignore.Nodes)
		f.Ignore.Nodes = slices.DeleteFunc(f.Ignore.Nodes, func(n IgnoredNode) bool { return n == entry })
		if ignored {
			f.Ignore.Nodes = append(f.Ignore.Nodes, entry)
		}
		return ignored || len(f.Ignore.Nodes) != before
	})
}
