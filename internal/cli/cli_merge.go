package cli

// cli_merge.go: the merge command, which combines several of a project's
// designs into a new one.

import (
	"blueline/internal/ble"
	"blueline/internal/docpath"
	"blueline/internal/history"
	"blueline/internal/implementation"
	"blueline/internal/projectlock"
	"blueline/internal/projects"
	"blueline/internal/render"
	"blueline/internal/session"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/auron-labs/mygo/framework/errorreport"
	"github.com/spf13/cobra"
)

// mergeAspect is the width to height ratio the merged canvas is tidied to,
// there being no window to take it from.
const mergeAspect = 16.0 / 10

func newMergeCmd() *cobra.Command {
	var project, output string
	var deleteMerged bool
	cmd := &cobra.Command{
		Use:   "merge --output-name name <design> <design>... [--delete-merged] [--project dir]",
		Short: "Merge designs into a new one",
		Long: `Combines designs from the project's .blueline folder into a new design, tidies
its canvas and prints the new path. A design is named by its path inside
.blueline, with or without .ble. The design system is that of the first design
that has one; layers of the others are moved to it where it has a token or
component of the same name. The project is chosen as for import.`,
		Example: `  blueline-cli merge --output-name "Checkout" Cart Payment Receipt`,
		Args:    cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := projectRoot(project)
			if err != nil {
				return failed(cmd.Name(), err)
			}
			path, notes, err := mergeDesigns(root, output, args, deleteMerged)
			for _, note := range notes {
				fmt.Fprintln(os.Stderr, "note:", note)
			}
			if err != nil {
				errorreport.Capture(err, "newMergeCmd", "cli")
				return failed(cmd.Name(), err)
			}
			fmt.Println(path)
			return nil
		},
	}
	cmd.Flags().StringVar(&output, "output-name", "", "name of the new design")
	cmd.Flags().BoolVar(&deleteMerged, "delete-merged", false, "delete the merged designs, keeping a version of each in its history")
	cmd.Flags().StringVar(&project, "project", "", "project folder (default: the project holding the current directory)")
	_ = cmd.MarkFlagRequired("output-name")
	return cmd
}

// mergeSource is one design being merged.
type mergeSource struct {
	path string
	data []byte // as saved
	doc  *ble.Document
}

// mergeDesigns writes the designs called names into a new design called output
// and returns its path, with notes on what did not carry over as it was.
func mergeDesigns(root, output string, names []string, deleteMerged bool) (string, []string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", nil, fmt.Errorf("project folder: %w", err)
	}
	dir := projects.DesignDir(root)
	file := func(name string) (string, error) {
		rel := filepath.FromSlash(strings.TrimSuffix(name, docpath.DocumentExt))
		if !filepath.IsLocal(rel) {
			return "", fmt.Errorf("%q is not a design name inside %s", name, docpath.DesignDirName)
		}
		return filepath.Join(dir, rel+docpath.DocumentExt), nil
	}
	out, err := file(output)
	if err != nil {
		return "", nil, err
	}
	exists := fmt.Errorf("%s already exists", out)
	if _, err := os.Lstat(out); err == nil {
		return "", nil, exists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", nil, fmt.Errorf("check %s: %w", out, err)
	}
	if deleteMerged {
		lock, err := projectlock.Acquire(root, projectlock.Holder{Kind: projectlock.KindTools})
		if err != nil {
			return "", nil, err
		}
		defer func() { _ = lock.Release() }()
	}

	var sources []mergeSource
	for _, name := range names {
		path, err := file(name)
		if err != nil {
			return "", nil, err
		}
		if slices.ContainsFunc(sources, func(s mergeSource) bool { return s.path == path }) {
			return "", nil, fmt.Errorf("%s is named twice", name)
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: a design inside the project's design folder
		if err != nil {
			return "", nil, fmt.Errorf("read design: %w", err)
		}
		// Every design is read as though it were saved where the merged one goes.
		moved, err := projects.RebaseDesign(data, filepath.Dir(path), filepath.Dir(out))
		if err != nil {
			return "", nil, fmt.Errorf("%s: %w", name, err)
		}
		doc, err := ble.Parse(bytes.NewReader(moved), filepath.Dir(out))
		if err != nil {
			return "", nil, fmt.Errorf("%s: %w", name, err)
		}
		if doc.DesignSystem() != nil || doc.ComponentLibrary() != nil {
			return "", nil, fmt.Errorf("%s is a design system, not a design", name)
		}
		for alias, err := range doc.LibErrors() {
			return "", nil, fmt.Errorf("%s: library %s: %w", name, alias, err)
		}
		sources = append(sources, mergeSource{path, data, doc})
	}

	notes, err := useOneSystem(sources)
	if err != nil {
		return "", notes, err
	}

	merged := sources[0].doc.Clone()
	renamed := make([]map[string]string, len(sources))
	for i, source := range sources[1:] {
		stackBelow(merged, source.doc)
		ids, more, err := merged.MergeDesign(source.doc)
		if err != nil {
			return "", notes, fmt.Errorf("%s: %w", names[i+1], err)
		}
		renamed[i+1] = ids
		notes = append(notes, more...)
	}

	s := session.New(merged)
	s.LoadDocumentFonts()
	s.LoadMissingFonts()
	s.UseMeasurer(render.Measurer{})
	if err := s.Tidy(mergeAspect); err != nil {
		return "", notes, fmt.Errorf("tidy canvas: %w", err)
	}
	data, err := s.Doc.Bytes()
	if err != nil {
		return "", notes, err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil { //nolint:gosec // G301: a design folder in the person's project gets ordinary permissions
		return "", notes, fmt.Errorf("create design folder: %w", err)
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // G302,G304: a design inside the project's design folder
	if errors.Is(err, fs.ErrExist) {
		return "", notes, exists
	}
	if err != nil {
		return "", notes, fmt.Errorf("create %s: %w", out, err)
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(out)
		return "", notes, fmt.Errorf("write %s: %w", out, err)
	}
	if deleteMerged {
		if err := removeMerged(root, out, s.Doc, sources, renamed); err != nil {
			return "", notes, fmt.Errorf("%s was written, but: %w", out, err)
		}
	}
	return out, notes, nil
}

// useOneSystem attaches the first design system any source uses to the first
// design, and to the others that use a different one.
func useOneSystem(sources []mergeSource) ([]string, error) {
	system := ""
	for _, s := range sources {
		if b := s.doc.Blueline; b != nil && b.DesignSystemAlias != "" {
			system = docpath.Canonical(s.doc.ImportPath(b.DesignSystemAlias))
			break
		}
	}
	if system == "" {
		return nil, nil
	}
	var notes []string
	for i, s := range sources {
		previous := ""
		if b := s.doc.Blueline; b != nil {
			previous = b.DesignSystemAlias
		}
		if previous == "" && i > 0 || previous != "" && docpath.Canonical(s.doc.ImportPath(previous)) == system {
			continue
		}
		if err := ble.NewWorkspace(s.doc).AttachDesignSystem(system); err != nil {
			return notes, fmt.Errorf("%s: use design system %s: %w", filepath.Base(s.path), filepath.Base(system), err)
		}
		if previous == "" {
			continue
		}
		if left := s.doc.SystemBindings(previous); len(left) > 0 {
			notes = append(notes, fmt.Sprintf("%s still takes %s from its own design system", filepath.Base(s.path), strings.Join(left, ", ")))
		} else {
			delete(s.doc.Imports, previous)
		}
	}
	return notes, nil
}

// stackBelow moves src's canvas under d's, so that tidying keeps the designs in
// the order they were named.
func stackBelow(d, src *ble.Document) {
	above, ok := session.New(d).CanvasBounds()
	box, drawn := session.New(src).CanvasBounds()
	if !ok || !drawn {
		return
	}
	shift := above.Y + above.H + 80 - box.Y
	for _, n := range src.Children {
		n.Set("y", n.NumOr("y", 0)+shift)
	}
}

// removeMerged deletes the sources, keeping a last version of each in its
// history and moving its implementation links to the merged design.
func removeMerged(root, out string, merged *ble.Document, sources []mergeSource, renamed []map[string]string) error {
	store, err := history.DefaultStore()
	if err != nil {
		return fmt.Errorf("design history: %w", err)
	}
	to, err := implementation.DesignRel(root, out)
	if err != nil {
		return err
	}
	for i, s := range sources {
		from, err := implementation.DesignRel(root, s.path)
		if err != nil {
			return err
		}
		if _, err := store.Record(s.path, s.data, history.BeforeDelete); err != nil {
			return fmt.Errorf("keep a version of %s: %w", from, err)
		}
		before, err := ble.Parse(bytes.NewReader(s.data), filepath.Dir(s.path))
		if err != nil {
			return fmt.Errorf("%s: %w", from, err)
		}
		if err := implementation.Merged(root, from, to, before, merged, renamed[i]); err != nil {
			return fmt.Errorf("move the implementation links of %s: %w", from, err)
		}
		if err := os.Remove(s.path); err != nil {
			return fmt.Errorf("delete %s: %w", from, err)
		}
	}
	return nil
}
