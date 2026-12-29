package cli

// cli_diff.go: the diff command, which shows how a project's designs differ
// between two git revisions as pictures of their screens.

import (
	"blueline/internal/atomicfile"
	"blueline/internal/cliexit"
	"blueline/internal/docpath"
	"blueline/internal/fonts"
	"blueline/internal/gitrepo"
	"blueline/internal/imagestore"
	"blueline/internal/implementation"
	"blueline/internal/projects"
	"blueline/internal/render"
	"blueline/internal/session"
	"blueline/internal/textfmt"
	"bytes"
	"cmp"
	"context"
	_ "embed" // for the report template
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// What happened to a design file or a screen between the two revisions.
const (
	diffAdded   = "added"
	diffChanged = "changed"
	diffRemoved = "removed"
)

// workingTree names the second side of a diff with one revision.
const workingTree = "working tree"

//go:embed cli_diff.html
var diffPage string

var diffTemplate = template.Must(template.New("diff").Parse(diffPage))

type diffReport struct {
	Before, After string // the revisions as given
	Designs       []designDiff
}

// designDiff is a design file that differs.
type designDiff struct {
	Path    string // inside .blueline, with forward slashes
	Status  string
	Error   string // why the file could not be compared or drawn in full
	Screens []screenDiff
}

// screenDiff is a top-level frame that differs. A picture is empty when the
// frame is not in that revision or has no size to draw.
type screenDiff struct {
	Name, Status  string
	Before, After template.URL
	LooksSame     bool // changed in the file only: both pictures are identical
}

// screen is a top-level frame of one revision of a design.
type screen struct {
	id, name, hash string
	png            []byte
}

func newDiffCmd() *cobra.Command {
	var project, out string
	cmd := &cobra.Command{
		Use:   "diff <rev> [<rev>] [--out dir] [--project dir]",
		Short: "Show how designs differ between git revisions",
		Long: `Compares the designs, design systems and art files in the project's .blueline
folder at two git revisions, or at one revision and the working tree. It writes
an HTML report with a before and an after picture of each screen (top-level
frame) that was added, removed or changed, and prints a summary. A screen is
changed when its layers differ, as implementation tracking compares them, or
when it looks different, as after a change to a token or component it uses. The
project is chosen as for import; in a linked worktree, that worktree's
revisions and files are compared.`,
		Example: `  blueline-cli diff HEAD
  blueline-cli diff main my-branch --out design-diff`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := projectRoot(project)
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			if project == "" {
				if root, err = codeRootOf(root); err != nil {
					return cliexit.Fail(cmd.Name(), err)
				}
			}
			after := ""
			if len(args) == 2 {
				after = args[1]
			}
			report, err := diffDesigns(root, args[0], after)
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			page, err := writeDiffReport(out, report)
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			failed := printDiff(report)
			fmt.Println("Report:", page)
			if failed {
				return cliexit.StatusError(cliexit.Failed)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "folder for the report (default: a new folder in the temporary folder)")
	cmd.Flags().StringVar(&project, "project", "", "project folder (default: the project holding the current directory)")
	return cmd
}

// diffDesigns compares the designs of the project at root at the revision
// before with those at after, or in the working tree when after is "".
func diffDesigns(root, before, after string) (diffReport, error) {
	ctx := context.Background() // each git command has its own timeout
	report := diffReport{Before: before, After: cmp.Or(after, workingTree)}
	root, err := filepath.Abs(root)
	if err != nil {
		return report, fmt.Errorf("project folder: %w", err)
	}
	out, err := gitrepo.Run(ctx, root, nil, "rev-parse", "--show-toplevel", "--show-prefix")
	if err != nil {
		return report, err
	}
	// The prefix line is empty when the project is the repository's folder.
	top, prefix, _ := strings.Cut(string(out), "\n")
	prefix = strings.TrimSuffix(prefix, "\n")

	temp, err := os.MkdirTemp("", "blueline-diff-tree-")
	if err != nil {
		return report, fmt.Errorf("temporary folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(temp) }()

	sides := [2]map[string]string{}
	for i, rev := range []string{before, after} {
		projectDir := root
		if rev != "" {
			dir := filepath.Join(temp, []string{"before", "after"}[i])
			if err := checkoutDesigns(ctx, top, rev, dir); err != nil {
				return report, err
			}
			projectDir = filepath.Join(dir, "tree", filepath.FromSlash(prefix))
			if err := os.MkdirAll(projectDir, 0o700); err != nil {
				return report, fmt.Errorf("temporary folder: %w", err)
			}
		}
		if sides[i], err = designsIn(projectDir); err != nil {
			return report, err
		}
	}
	if len(sides[0])+len(sides[1]) == 0 {
		return report, fmt.Errorf("no designs in %s at either revision", projects.DesignDir(root))
	}

	all := maps.Clone(sides[0])
	maps.Copy(all, sides[1])
	for _, name := range slices.SortedFunc(maps.Keys(all), func(a, b string) int {
		return cmp.Or(projects.CompareNames(a, b), strings.Compare(a, b))
	}) {
		d, differs, err := diffDesign(name, sides[0][name], sides[1][name])
		if err != nil {
			return report, err
		}
		if differs {
			report.Designs = append(report.Designs, d)
		}
	}
	return report, nil
}

// checkoutDesigns writes what the designs of revision rev can draw from into
// dir/tree: every .blueline folder, and the designs, images and fonts
// elsewhere in the repository at top. It goes through an index of its own, so
// git converts each file as for a checkout and the repository's index is left
// alone.
func checkoutDesigns(ctx context.Context, top, rev, dir string) error {
	commit, err := gitrepo.Run(ctx, top, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return fmt.Errorf("unknown revision %q: %w", rev, err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "tree"), 0o700); err != nil {
		return fmt.Errorf("temporary folder: %w", err)
	}
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(dir, "index")}
	if _, err := gitrepo.RunEnv(ctx, top, env, nil, "read-tree", strings.TrimSpace(string(commit))); err != nil {
		return err
	}
	files, err := gitrepo.RunEnv(ctx, top, env, nil, "ls-files", "-z")
	if err != nil {
		return err
	}
	var wanted strings.Builder
	for file := range strings.SplitSeq(string(files), "\x00") {
		ext := strings.TrimPrefix(strings.ToLower(path.Ext(file)), ".")
		if docpath.IsDocument(file) || imagestore.IsImageFile(file) || slices.Contains(fonts.FileExtensions, ext) ||
			slices.Contains(strings.Split(file, "/"), docpath.DesignDirName) {
			wanted.WriteString(file + "\x00")
		}
	}
	_, err = gitrepo.RunEnv(ctx, top, env, strings.NewReader(wanted.String()),
		"checkout-index", "-z", "--stdin", "--prefix="+filepath.ToSlash(filepath.Join(dir, "tree"))+"/")
	return err
}

// designsIn maps each design of the project at root, by its path inside
// .blueline, to its file.
func designsIn(root string) (map[string]string, error) {
	files, err := projects.DesignFiles(root)
	if err != nil {
		return nil, err
	}
	designs := map[string]string{}
	for _, file := range files {
		rel, err := filepath.Rel(projects.DesignDir(root), file)
		if err != nil {
			return nil, fmt.Errorf("locate %s: %w", file, err)
		}
		designs[filepath.ToSlash(rel)] = file
	}
	return designs, nil
}

// diffDesign compares two files of the design called name, "" for the revision
// that does not have it, and reports whether anything about it differs: its
// content, or how one of its screens looks.
func diffDesign(name, before, after string) (designDiff, bool, error) {
	d := designDiff{Path: name, Status: diffChanged}
	switch {
	case before == "":
		d.Status = diffAdded
	case after == "":
		d.Status = diffRemoved
	}

	// Both revisions load before either is drawn, so both are drawn with the
	// same fonts.
	var data [2][]byte
	var sessions [2]*session.Session
	var failures []error
	unreadable := false
	for i, file := range []string{before, after} {
		if file == "" {
			continue
		}
		side := []string{"before", "after"}[i]
		var err error
		if data[i], err = os.ReadFile(file); err != nil { //nolint:gosec // G304: a design of the project or of its checked out revision
			return d, false, fmt.Errorf("read design: %w", err)
		}
		s, err := session.Load(file)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", side, err))
			unreadable = true
			continue
		}
		for _, alias := range slices.Sorted(maps.Keys(s.Doc.LibErrors())) {
			failures = append(failures, fmt.Errorf("%s: library %s: %w", side, alias, s.Doc.LibErrors()[alias]))
		}
		s.UseMeasurer(render.Measurer{})
		sessions[i] = s
	}

	// With one side unreadable, every screen of the other would read as added
	// or removed.
	if !unreadable {
		var screens [2][]screen
		for i, s := range sessions {
			if s == nil {
				continue
			}
			var err error
			if screens[i], err = screensOf(s); err != nil {
				return d, false, fmt.Errorf("%s: %w", name, err)
			}
		}
		d.Screens = diffScreens(screens[0], screens[1])
	}
	if err := errors.Join(failures...); err != nil {
		d.Error = strings.ReplaceAll(err.Error(), "\n", "; ")
	}
	differs := d.Status != diffChanged || len(d.Screens) > 0 || d.Error != "" || !bytes.Equal(data[0], data[1])
	return d, differs, nil
}

func screensOf(s *session.Session) ([]screen, error) {
	frames := s.Slides()
	pictures, err := s.LayerPNGs(frames, 1)
	if err != nil {
		return nil, err
	}
	screens := make([]screen, len(frames))
	for i, e := range frames {
		// The hash covers the layer as stored, not as laid out.
		hash, err := implementation.DesignHash(s.Doc.FindLocal(e.Node.ID))
		if err != nil {
			return nil, err
		}
		screens[i] = screen{id: e.Node.ID, name: cmp.Or(e.Name(), e.Node.ID), hash: hash, png: pictures[i]}
	}
	return screens, nil
}

// diffScreens pairs screens by layer id and lists those that differ: in the
// order of after, then the removed ones.
func diffScreens(before, after []screen) []screenDiff {
	was := map[string]screen{}
	for _, s := range before {
		was[s.id] = s
	}
	var diffs []screenDiff
	for _, s := range after {
		old, ok := was[s.id]
		delete(was, s.id)
		same := bytes.Equal(old.png, s.png)
		switch {
		case !ok:
			diffs = append(diffs, screenDiff{Name: s.name, Status: diffAdded, After: pngURL(s.png)})
		case old.hash != s.hash || !same:
			diffs = append(diffs, screenDiff{Name: s.name, Status: diffChanged, Before: pngURL(old.png), After: pngURL(s.png), LooksSame: same})
		}
	}
	for _, s := range before {
		if _, removed := was[s.id]; removed {
			diffs = append(diffs, screenDiff{Name: s.name, Status: diffRemoved, Before: pngURL(s.png)})
		}
	}
	return diffs
}

func pngURL(data []byte) template.URL {
	if data == nil {
		return ""
	}
	return template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(data)) //nolint:gosec // G203: a data URL of bytes encoded here
}

// writeDiffReport writes the report's index.html into dir, or into a new
// temporary folder when dir is "", and returns its path.
func writeDiffReport(dir string, report diffReport) (string, error) {
	var page bytes.Buffer
	if err := diffTemplate.Execute(&page, report); err != nil {
		return "", fmt.Errorf("build the report: %w", err)
	}
	var err error
	if dir == "" {
		dir, err = os.MkdirTemp("", "blueline-diff-")
	} else {
		err = os.MkdirAll(dir, 0o755) //nolint:gosec // G301: a report folder the person named gets ordinary permissions
	}
	if err != nil {
		return "", fmt.Errorf("create report folder: %w", err)
	}
	file := filepath.Join(dir, "index.html")
	if err := atomicfile.WriteFile(file, page.Bytes(), 0o644); err != nil {
		return "", fmt.Errorf("write report: %w", err)
	}
	return file, nil
}

// printDiff prints a line per design that differs and reports whether any
// could not be compared in full.
func printDiff(report diffReport) (failed bool) {
	if len(report.Designs) == 0 {
		fmt.Println("No design changes")
	}
	for _, d := range report.Designs {
		counts := map[string]int{}
		for _, s := range d.Screens {
			counts[s.Status]++
		}
		var parts []string
		for _, status := range []string{diffAdded, diffChanged, diffRemoved} {
			if n := counts[status]; n > 0 {
				parts = append(parts, textfmt.Count(n, "screen", "screens")+" "+status)
			}
		}
		line := d.Path + ": " + d.Status
		if len(parts) > 0 {
			line += " (" + strings.Join(parts, ", ") + ")"
		}
		fmt.Println(line)
		if d.Error != "" {
			fmt.Println("  error:", d.Error)
			failed = true
		}
	}
	return failed
}
