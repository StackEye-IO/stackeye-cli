package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

// newRemovedRegionKeyCmd stands in for a command that managed the bootstrap
// keys of private regions. The API no longer has those keys: a Station joins a
// private region with an enrollment key. The command stays, hidden, so that a
// script gets an error that says what to run instead.
func newRemovedRegionKeyCmd(use, instead string, aliases ...string) *cobra.Command {
	return &cobra.Command{
		Use:                use,
		Aliases:            aliases,
		Hidden:             true,
		DisableFlagParsing: true, // so that the old flags don't cause a different error
		RunE: func(*cobra.Command, []string) error {
			return fmt.Errorf("private regions no longer have bootstrap keys; Stations join with an enrollment key. Use: %s", instead)
		},
	}
}
