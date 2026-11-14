package cli

import (
	"fmt"
	"maquette/internal/errreport"
	"maquette/internal/implementation"
	"maquette/internal/projects"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

func newImportCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "import <file.pen> [--project dir]",
		Short: "Import a pen.dev design into the project",
		Long: `Converts a pen.dev design to .mqt in the project's .maquette folder and prints
the new path. The project is the git repository holding the current directory
(the main worktree's folder for a linked worktree), else the nearest parent
folder with a .maquette folder, else the current directory. --project names the
project instead.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("project") {
				cwd, err := os.Getwd()
				if err != nil {
					return failed(cmd.Name(), err)
				}
				project = cwd
				if root := implementation.DiscoverRoot(filepath.Clean(cwd)); root != "" {
					project = root
				}
			}
			path, err := projects.ImportDesign(projects.Project{Path: project}, args[0])
			if err != nil {
				errreport.Capture(err)
				return failed(cmd.Name(), err)
			}
			fmt.Println(path)
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "project folder to import into (default: the project holding the current directory)")
	return cmd
}
