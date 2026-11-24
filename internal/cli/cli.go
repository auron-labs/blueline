// Package cli implements blueline-cli, the headless command line that drives
// the same document engine as the editor without opening windows. Commands:
// validate, info, export, render, import, mcp, daemon, serve, agent, exec,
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
	root := &cobra.Command{
		Use:     programName,
		Short:   "Headless design editor commands",
		Version: buildinfo.String(),
		// Errors are reported by Run, which also picks the exit status.
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.SetVersionTemplate(programName + " {{.Version}}\n")
	root.AddCommand(
		newValidateCmd(),
		newRepairCmd(),
		newInfoCmd(),
		newRenderCmd(),
		newExportCmd(),
		newImportCmd(),
		newAgentCmd(),
		newExecCmd(),
		newInteractiveCmd(),
		newMCPCmd(),
		newDaemonCmd(),
		newServeCmd(),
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
	fmt.Fprintf(os.Stderr, "%s: %v\nRun '%s --help' for usage.\n", programName, err, cmd.CommandPath())
	return 2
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
	}
	return d, s, nil
}

// failed reports err on stderr under the given prefix and returns exit status 1.
func failed(prefix string, err error) error {
	fmt.Fprintf(os.Stderr, "%s: %v\n", prefix, err)
	return exitError(exitFailed)
}
