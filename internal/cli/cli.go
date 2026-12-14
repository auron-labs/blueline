// Package cli implements blueline-cli, the headless command line that drives
// the same document engine as the editor without opening windows. Commands:
// validate, info, export, render, import, merge, mcp, daemon, serve, agent, eval, exec,
// interactive.
package cli

import (
	"blueline/internal/ble"
	"blueline/internal/buildinfo"
	"blueline/internal/session"
	"blueline/internal/toolhost"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

const programName = "blueline-cli"

// exitError is returned by a command that has already reported its failure and
// only needs the process to exit with this status.
type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }

// exit turns a status a command computed into the error cobra passes back.
func exit(code int) error {
	if code == 0 {
		return nil
	}
	return exitError(code)
}

func newRootCmd() *cobra.Command {
	var configFile string
	root := &cobra.Command{
		Use:     programName,
		Short:   "Headless design editor commands",
		Version: buildinfo.String(),
		// Cobra reports usage errors: an unknown command or flag, or the wrong
		// arguments. Past this point the arguments are valid and each command
		// reports its own failures, so cobra stays quiet.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			cmd.SilenceErrors, cmd.SilenceUsage = true, true
			if err := applyConfig(cmd, configFile); err != nil {
				return failed("config", err)
			}
			return nil
		},
	}
	root.PersistentFlags().StringVar(&configFile, "config", "", "config file (default: config.yaml, .toml or .json in the Blueline app data folder)")
	root.SetVersionTemplate(programName + " {{.Version}}\n")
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
		newVersionCmd(),
	)
	return root
}

func newVersionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version and build revision",
		Args:  cobra.NoArgs,
		Run:   func(*cobra.Command, []string) { fmt.Println(programName + " " + buildinfo.String()) },
	}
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
	if code, ok := errors.AsType[exitError](err); ok {
		return int(code)
	}
	if cmd.SilenceErrors {
		// Validation that cobra runs after PersistentPreRunE, such as a missing
		// required flag. Print it as cobra would have.
		cmd.PrintErrln(cmd.ErrPrefix(), err)
		cmd.PrintErrln(cmd.UsageString())
	}
	return exitUsage
}

// loadDesign opens the design at path for a command that works on one file. A
// failure is reported under the command's name and returned as exit status 1.
// Rendering commands also load the fonts the design uses.
func loadDesign(cmd *cobra.Command, path string, withFonts bool) (*ble.Document, *session.Session, error) {
	d, err := toolhost.LoadDesign(path)
	if err != nil {
		return nil, nil, failed(cmd.Name(), err)
	}
	s := session.New(d)
	if withFonts {
		s.LoadMissingFonts()
		s.LoadMissingIconifyIcons()
	}
	return d, s, nil
}

// failed reports err on stderr under the given prefix and returns exit status 1.
func failed(prefix string, err error) error {
	fmt.Fprintf(os.Stderr, "%s: %v\n", prefix, err)
	return exitError(exitFailed)
}
