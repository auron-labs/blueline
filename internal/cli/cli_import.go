package cli

import (
	"blueline/internal/projects"
	"fmt"

	"github.com/auron-labs/mygo-framework/v2/errorreport"
	"github.com/spf13/cobra"
)

func newImportCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "import <file.pen> [--project dir]",
		Short: "Import a pen.dev design into the project",
		Long: `Converts a pen.dev design to .ble in the project's .blueline folder and prints
the new path. The project is the git repository holding the current directory
(the main worktree's folder for a linked worktree), else the nearest parent
folder with a .blueline folder, else the current directory. --project names the
project instead.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			root, err := projectRoot(project)
			if err != nil {
				return failed(cmd.Name(), err)
			}
			path, err := projects.ImportDesign(projects.Project{Path: root}, args[0])
			if err != nil {
				errorreport.Capture(err, "newImportCmd", "cli")
				return failed(cmd.Name(), err)
			}
			fmt.Println(path)
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "project folder to import into (default: the project holding the current directory)")
	return cmd
}
