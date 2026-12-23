// Package cli implements blueline-cli, the headless command line that drives
// the same document engine as the editor without opening windows. Commands:
// validate, info, export, render, import, merge, mcp, daemon, serve, agent, eval, exec,
// interactive.
package cli

import (
	"blueline/internal/buildinfo"
	"blueline/internal/cliexit"
	"blueline/internal/toolspec"
	"errors"

	"github.com/spf13/cobra"
)

func newRootCmd() *cobra.Command {
	var configFile string
	root := &cobra.Command{
		Use:     toolspec.CLIName,
		Short:   "Headless design editor commands",
		Version: buildinfo.String(),
		// Cobra reports usage errors: an unknown command or flag, or the wrong
		// arguments. Past this point the arguments are valid and each command
		// reports its own failures, so cobra stays quiet.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			if err := applyConfig(cmd, configFile); err != nil {
				return cliexit.Fail("config", err)
			}
			return nil
		},
	}
	root.PersistentFlags().StringVar(&configFile, "config", "", "config file (default: config.yaml, .toml or .json in the Blueline app data folder)")
	root.SetVersionTemplate(toolspec.CLIName + " {{.Version}}\n")
	root.AddCommand(
		newValidateCmd(),
		newRepairCmd(),
		newInfoCmd(),
		newRenderCmd(),
		newExportCmd(),
		newImportCmd(),
		newMergeCmd(),
		newStatusCmd(),
		newAgentCmd(),
		newEvalCmd(),
		newExecCmd(),
		newInteractiveCmd(),
		newMCPCmd(),
		newDaemonCmd(),
		newServeCmd(),
		newExtensionCmd(),
	)
	return root
}

// Run handles `blueline-cli <command> [flags]` and returns the exit code: 0 on
// success, 1 when a command fails, 2 for a usage error such as an unknown
// command, an unknown flag or a missing argument. No arguments prints the help.
func Run(args []string) int {
	root := newRootCmd()
	root.SetArgs(args)
	cmd, err := root.ExecuteC()
	if err == nil {
		return 0
	}
	if status, ok := errors.AsType[cliexit.StatusError](err); ok {
		return int(status)
	}
	if cmd.SilenceErrors {
		// Validation that cobra runs after PersistentPreRunE, such as a missing
		// required flag. Print it as cobra would have.
		cmd.PrintErrln(cmd.ErrPrefix(), err)
		cmd.PrintErrln(cmd.UsageString())
	}
	return cliexit.Usage
}
