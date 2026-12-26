// Package cmd implements the CLI commands for StackEye.
package cmd

import "github.com/spf13/cobra"

// NewPrivateRegionCmd creates and returns the private-region parent command.
// This command provides access to private monitoring region lifecycle operations.
//
// Task: #10495 — Add CLI private-region lifecycle commands and tests (F-838)
func NewPrivateRegionCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "private-region",
		Short: "Manage private monitoring regions",
		Long: `Manage private monitoring regions (checks from inside your own network).

Private regions run StackEye probe checks inside your own infrastructure,
such as corporate data centers or VPCs. A Station on your side runs the checks
of a region. It joins the region with an enrollment key.

Commands:
  list    List all private regions
  get     Get details of a specific private region
  create  Create a new private region

Examples:
  # List all private regions
  stackeye private-region list

  # Create a new private region
  stackeye private-region create --slug nyc-office --display-name "NYC Office" \
      --continent "North America" --country-code US

  # Get a private region by ID
  stackeye private-region get --id prv-nyc-office

  # Create an enrollment key for a Station in the region
  stackeye enrollment-key create --capability private_relay --private-region prv-nyc-office`,
		Aliases: []string{"pr", "private-regions"},
	}

	// Register subcommands
	cmd.AddCommand(NewPrivateRegionListCmd())
	cmd.AddCommand(NewPrivateRegionGetCmd())
	cmd.AddCommand(NewPrivateRegionCreateCmd())
	cmd.AddCommand(newRemovedRegionKeyCmd("rotate-key", "stackeye enrollment-key rotate", "rotate"))
	cmd.AddCommand(newRemovedRegionKeyCmd("revoke", "stackeye enrollment-key revoke"))

	return cmd
}
