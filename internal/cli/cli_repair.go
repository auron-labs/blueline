package cli

// cli_repair.go: the repair command, which fixes .ble files that do not load
// because of unescaped quotes in their strings.

import (
	"blueline/internal/cliexit"
	"blueline/internal/repair"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
)

func newRepairCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "repair <dir-or-file>... [--dry-run]",
		Short: "Fix .ble files with unescaped quotes in their strings",
		Long: `Checks .ble and .lib.ble files, or the design files of a folder (all of
them for a project or .blueline folder, else those directly in it), and fixes
those that fail to load because a string value holds unescaped double quotes. A repair is kept only when the result loads and validates; any other file is
left untouched and the reason is reported. Before a file is replaced, the
project must not be open elsewhere and the original is copied to
<file>.bak-<timestamp> beside it.

Several paths may be given, so a shell glob such as * works: files that are not
.ble files are skipped.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var files []string
			for _, arg := range args {
				found, err := repair.Files(arg)
				if err != nil {
					return cliexit.Fail(cmd.Name(), err)
				}
				files = append(files, found...)
			}
			if len(files) == 0 {
				fmt.Println("no .ble files to check")
				return nil
			}
			now := time.Now()
			bad := false
			for _, path := range files {
				if !repairFile(path, dryRun, now) {
					bad = true
				}
			}
			if bad {
				return cliexit.StatusError(cliexit.Failed)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "report what would change without writing anything")
	return cmd
}

// repairFile checks and, unless dryRun, repairs one file, printing the
// outcome. It reports whether the file is now fine or was repairable.
func repairFile(path string, dryRun bool, now time.Time) bool {
	res, err := repair.Plan(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
		return false
	}
	if res.Status == repair.StatusValid {
		fmt.Printf("%s: valid, skipped\n", path)
		return true
	}
	fmt.Printf("%s: %s\n  problem: %s\n", path, res.Status, res.Problem)
	if res.Status == repair.StatusFailed {
		fmt.Printf("  not repaired: %s\n", res.Reason)
		return false
	}
	if !dryRun {
		if err := repair.Apply(res, now); err != nil {
			fmt.Fprintf(os.Stderr, "  not repaired: %v\n", err)
			return false
		}
	}
	fmt.Printf("  quotes escaped: %d\n", res.Escaped)
	for _, s := range res.Spans {
		fmt.Printf("  line %d (%d): %s\n", s.Line, s.Escaped, s.Context)
	}
	if dryRun {
		fmt.Println("  dry run: nothing written")
	} else {
		fmt.Printf("  fixed; original saved as %s\n", res.Backup)
	}
	return true
}
