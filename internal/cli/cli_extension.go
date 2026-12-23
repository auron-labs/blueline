package cli

import (
	"blueline/internal/cliexit"
	"blueline/internal/extapi"
	"fmt"

	"github.com/spf13/cobra"
)

func newExtensionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "extension",
		Short: "Manage the browser extension's pairing key",
	}
	cmd.AddCommand(newExtensionKeyCmd())
	return cmd
}

func newExtensionKeyCmd() *cobra.Command {
	var renew bool
	cmd := &cobra.Command{
		Use:   "key [--new]",
		Short: "Print the key that pairs the browser extension with Blueline",
		Long: `Prints the pairing key to paste into the browser extension. The key is
created the first time it is needed. --new replaces it, so an extension holding
the old key stops being accepted.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			keyFor := extapi.Key
			if renew {
				keyFor = extapi.NewKey
			}
			key, err := keyFor()
			if err != nil {
				return cliexit.Fail("extension key", err)
			}
			fmt.Println(key)
			return nil
		},
	}
	cmd.Flags().BoolVar(&renew, "new", false, "replace the key with a new one")
	return cmd
}
