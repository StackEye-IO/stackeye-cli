// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-cli/internal/output"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/spf13/cobra"
)

// orgGetTimeout is the maximum time to wait for the API response.
const orgGetTimeout = 30 * time.Second

// OrgDetail combines organization info with billing and usage details.
// Plan and usage are left out when the API key may not read them.
type OrgDetail struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	// Plan and billing info
	Plan          string  `json:"plan,omitempty"`
	PlanStatus    string  `json:"plan_status,omitempty"`
	TrialEndsAt   *string `json:"trial_ends_at,omitempty"`
	NextBillingAt *string `json:"next_billing_at,omitempty"`

	// Usage and limits
	MonitorCount    *int `json:"monitor_count,omitempty"`
	MonitorLimit    *int `json:"monitor_limit,omitempty"`
	TeamMemberCount *int `json:"team_member_count,omitempty"`
	TeamMemberLimit *int `json:"team_member_limit,omitempty"`
}

// NewOrgGetCmd creates and returns the org get subcommand.
func NewOrgGetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "get [id|name]",
		Short: "Get organization details",
		Long: `Get detailed information about the organization of your API key.

Shows the organization, its plan, plan limits and current usage. Plan and usage
need an API key with the billing:read permission; without it they are left out.

An API key belongs to one organization. If you give an ID or a name of another
organization, the command says how to switch.

Examples:
  # Get current organization details
  stackeye org get

  # Get organization by UUID
  stackeye org get 550e8400-e29b-41d4-a716-446655440000

  # Get organization by name
  stackeye org get "Acme Corp"

  # Output as JSON for scripting
  stackeye org get -o json

  # Output as YAML
  stackeye org get -o yaml`,
		Aliases: []string{"show", "info"},
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var identifier string
			if len(args) > 0 {
				identifier = args[0]
			}
			return runOrgGet(cmd.Context(), identifier)
		},
	}

	return cmd
}

// runOrgGet executes the org get command logic.
func runOrgGet(ctx context.Context, identifier string) error {
	// Get authenticated API client
	apiClient, err := api.GetClient()
	if err != nil {
		return fmt.Errorf("failed to initialize API client: %w", err)
	}

	// Create timeout context
	reqCtx, cancel := context.WithTimeout(ctx, orgGetTimeout)
	defer cancel()

	org, err := keyOrganization(reqCtx, apiClient)
	if err != nil {
		return err
	}
	if identifier != "" && !organizationMatches(identifier, org.OrganizationID, org.OrganizationName) {
		return fmt.Errorf("the API key in use belongs to organization %q, not to %q; run 'stackeye org switch' to change organizations", org.OrganizationName, identifier)
	}

	detail := OrgDetail{ID: org.OrganizationID, Name: org.OrganizationName}

	billing, billingErr := client.GetBillingInfo(reqCtx, apiClient)
	if billingErr == nil {
		detail.Plan = billing.Plan
		detail.PlanStatus = billing.Status
		detail.MonitorCount = &billing.MonitorCount
		detail.MonitorLimit = &billing.MonitorLimit
		detail.TrialEndsAt = billing.TrialEndsAt
		detail.NextBillingAt = billing.NextBillingAt
	}

	usage, usageErr := client.GetUsage(reqCtx, apiClient)
	if usageErr == nil {
		detail.TeamMemberCount = &usage.TeamMembersCount
		detail.TeamMemberLimit = &usage.TeamMembersLimit
		// Usage may have more accurate monitor counts
		if usage.MonitorsCount > 0 || detail.MonitorCount == nil {
			detail.MonitorCount = &usage.MonitorsCount
		}
		if usage.MonitorsLimit > 0 || detail.MonitorLimit == nil {
			detail.MonitorLimit = &usage.MonitorsLimit
		}
	}

	// The organization itself is known, so missing plan details are only a note.
	if err := errors.Join(billingErr, usageErr); err != nil {
		fmt.Fprintf(os.Stderr, "Note: some plan and usage details are missing: %v\n", err)
	}

	return output.Print(detail)
}
