// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/spf13/cobra"
)

// NewOrgCmd creates and returns the org parent command.
// This command provides management of organizations.
func NewOrgCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "org",
		Short: "Manage organizations",
		Long: `Manage organizations for your StackEye account.

Organizations are the top-level billing and access control entity in StackEye.
Each organization has its own subscription, team members, and resources (probes,
alerts, channels). Users can belong to multiple organizations.

An API key belongs to exactly one organization, and every command works on the
organization of the key it uses. To work with several organizations, run
'stackeye login' once for each of them. Every login is saved as a context, and
'stackeye org switch' changes between them.

Key Concepts:
  - Each organization has one subscription plan (Free, Starter, Pro, Team, Enterprise)
  - Resources (probes, alerts, channels) are scoped to organizations
  - Users can have different roles across organizations (owner, admin, member)
  - The current context decides which key, and so which organization, is used

Use 'stackeye org [command] --help' for information about available subcommands.`,
		Aliases: []string{"orgs", "organization", "organizations"},
	}

	// Register subcommands
	cmd.AddCommand(NewOrgListCmd())
	cmd.AddCommand(NewOrgGetCmd())
	cmd.AddCommand(NewOrgSwitchCmd())

	return cmd
}

// keyOrganization asks the API which organization the key of c belongs to.
// The /v1/user routes refuse API keys, so this is the only way to find out.
func keyOrganization(ctx context.Context, c *client.Client) (*client.CLIVerifyResponse, error) {
	verified, err := client.VerifyCLICredentials(ctx, c)
	if err != nil {
		return nil, fmt.Errorf("failed to find the organization of the API key: %w", err)
	}
	if err := checkLoginOrganization(verified, ""); err != nil {
		return nil, err
	}
	return verified, nil
}

// organizationMatches reports whether identifier is the organization's ID or name.
func organizationMatches(identifier, id, name string) bool {
	return identifier != "" && (strings.EqualFold(identifier, id) || strings.EqualFold(identifier, name))
}
