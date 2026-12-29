package cli

// cli_status.go: the status command, which reports how the project's
// implemented designs stand against their code.

import (
	"blueline/internal/ble"
	"blueline/internal/cliexit"
	"blueline/internal/implementation"
	"blueline/internal/projects"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// projectRoot is the folder --project names, else the project holding the
// current directory, else the current directory.
func projectRoot(flag string) (string, error) {
	if flag != "" {
		return flag, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("current directory: %w", err)
	}
	if root := projects.RootOfDir(filepath.Clean(cwd)); root != "" {
		return root, nil
	}
	return cwd, nil
}

// codeRootOf is the folder that holds the code of the project at root for a
// command run in the current directory.
func codeRootOf(root string) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("current directory: %w", err)
	}
	return projects.CodeRootOfDir(cwd, root), nil
}

func newStatusCmd() *cobra.Command {
	var project string
	var asJSON, check bool
	cmd := &cobra.Command{
		Use:   "status [--project dir] [--json] [--check]",
		Short: "Report which designs are implemented and what drifted",
		Long: `Reports, for a project that tracks implementation, every design's links with
their status and what changed behind the ones that are not in sync, and the
screens and components that have no link, and the interface code (the
project's uiPaths) that no link names. It reads the files on disk. The
project is chosen as for import. In a linked worktree, that worktree's code
is compared with the main worktree's designs.

--json prints the report as the get_implementation_status tool returns it.
--check exits with status 1 when any link is not in sync; screens without a
link and code with no design do not fail it.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			root, err := projectRoot(project)
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			codeRoot := root
			if project == "" {
				if codeRoot, err = codeRootOf(root); err != nil {
					return cliexit.Fail(cmd.Name(), err)
				}
			}
			report, err := implementation.Report(root, codeRoot, "", func(design string) (*ble.Document, error) {
				return implementation.LoadDesign(root, design)
			})
			if errors.Is(err, implementation.ErrNotEnabled) {
				return cliexit.Fail(cmd.Name(), fmt.Errorf("%w; turn on \"Track implementation\" in the project's settings", err))
			}
			if err != nil {
				return cliexit.Fail(cmd.Name(), err)
			}
			if asJSON {
				out, err := json.MarshalIndent(report, "", "  ")
				if err != nil {
					return cliexit.Fail(cmd.Name(), err)
				}
				fmt.Println(string(out))
			} else {
				printStatus(report)
			}
			if check && report.Totals.NotInSync() > 0 {
				return cliexit.StatusError(cliexit.Failed)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "project folder (default: the project holding the current directory)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the report as JSON")
	cmd.Flags().BoolVar(&check, "check", false, "exit with status 1 when any link is not in sync")
	return cmd
}

func printStatus(r implementation.ProjectReport) {
	for _, d := range r.Designs {
		if d.StaleCount() == 0 && len(d.Unlinked) == 0 {
			continue
		}
		fmt.Println(d.Design)
		if d.Error != "" {
			fmt.Println("  could not be read:", d.Error)
		}
		names := map[string]int{}
		for _, l := range d.Links {
			names[nodeLabel(l)]++
		}
		for _, l := range d.Links {
			if l.Error != "" {
				fmt.Printf("  %s: %s\n", l.Node, l.Error)
			} else if l.Status != implementation.InSync {
				label := nodeLabel(l)
				if names[label] > 1 && l.Name != "" {
					label += " [" + l.Node + "]"
				}
				line := fmt.Sprintf("  %s: %s", label, l.Status.Label())
				if summary := l.Summary(); summary != "" {
					line += " (" + summary + ")"
				}
				fmt.Println(line)
			}
		}
		for _, n := range d.Unlinked {
			fmt.Printf("  %s: not implemented\n", n.Name)
		}
	}
	for _, file := range r.Undesigned {
		fmt.Printf("%s: no design\n", file)
	}
	t := r.Totals
	fmt.Printf("%d in sync, %d not in sync, %d not implemented, %d with no design\n", t.InSync, t.NotInSync(), t.Unlinked, t.Undesigned)
}

func nodeLabel(l implementation.LinkReport) string {
	if l.Name != "" {
		return l.Name
	}
	return l.Node
}
