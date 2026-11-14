package cli

import (
	"fmt"
	"maquette/internal/errreport"
	"maquette/internal/projects"

	"github.com/spf13/cobra"
)

func newImportCmd() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "import <file.pen> [--project dir]",
		Short: "Import a pen.dev design into the project",
		Long: `Converts a pen.dev design to .mqt in the project's .maquette folder and prints
the new path. The project is the current directory unless --project is given.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, err := projects.ImportDesign(projects.Project{Path: project}, args[0])
			if err != nil {
				errreport.Capture(err)
				return failed(cmd.Name(), err)
			}
			fmt.Println(path)
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", ".", "project folder to import into")
	return cmd
}
