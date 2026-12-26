// Package cmd implements the CLI commands for StackEye.
package cmd

import "github.com/spf13/cobra"

// NewProbeDepsCmd creates and returns the probe deps parent command.
// This command provides management of probe dependencies for hierarchical alerting.
func NewProbeDepsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deps",
		Short: "Manage probe dependencies",
		Long: `Manage parent/child probe dependencies .

A dependency records that one probe relies on another, such as a web server on
its database. The dependency tree then shows what a failure can affect.

Dependencies don't change alerts yet: when a parent probe fails, every child
probe that fails too still sends its own alert.

Dependency Operations:
  list      List dependencies for a specific probe
  add       Add a parent dependency to a probe
  remove    Remove a parent dependency from a probe
  clear     Remove all dependencies from a probe
  tree      Display organization-wide dependency tree
  wizard    Interactive guided dependency setup

Examples:
  # List dependencies for a probe
  stackeye probe deps list <probe-id>

  # Add a parent dependency (web server depends on database)
  stackeye probe deps add <web-server-id> --parent <database-id>

  # Remove a parent dependency
  stackeye probe deps remove <web-server-id> --parent <database-id>

  # Clear all dependencies from a probe
  stackeye probe deps clear <probe-id>

  # View ASCII tree of all dependencies
  stackeye probe deps tree

  # Run interactive dependency wizard
  stackeye probe deps wizard

Common Dependency Patterns:
  Database -> Application Servers
    The app servers can't work without the database

  Load Balancer -> Backend Servers
    The backends are only reached through the load balancer

  Core Router -> All Downstream Devices
    The devices are only reached through the router

For more information about a specific command:
  stackeye probe deps [command] --help`,
		Aliases: []string{"dependencies", "dependency", "dep"},
	}

	// Register all subcommands
	cmd.AddCommand(NewProbeDepsListCmd())
	cmd.AddCommand(NewProbeDepsAddCmd())
	cmd.AddCommand(NewProbeDepsRemoveCmd()) // Task #8025
	cmd.AddCommand(NewProbeDepsClearCmd())  // Task #8026
	cmd.AddCommand(NewProbeDepsTreeCmd())   // Task #8027
	cmd.AddCommand(NewProbeDepsWizardCmd()) // Task #8028

	return cmd
}
