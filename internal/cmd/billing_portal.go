// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"errors"
	"fmt"

	"github.com/StackEye-IO/stackeye-cli/internal/auth"
	"github.com/StackEye-IO/stackeye-cli/internal/browser"
	"github.com/StackEye-IO/stackeye-cli/internal/config"
	"github.com/StackEye-IO/stackeye-cli/internal/output"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/spf13/cobra"
)

// portalFlags holds flag values for the portal command.
var portalFlags struct {
	urlOnly bool
}

// browserOpener is the function used to open URLs in the browser.
// It can be overridden in tests.
var browserOpener = browser.Open

// NewBillingPortalCmd creates and returns the billing portal command.
func NewBillingPortalCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "portal",
		Short: "Open the billing page on the website",
		Long: `Open the billing page on the StackEye website. The Stripe customer portal
opens from there, after you sign in.

The customer portal allows you to:
  - Update payment methods
  - View and download invoices
  - Manage subscription plans
  - Cancel or modify subscriptions

By default, this command opens the page in your default browser.
Use --url-only to print the URL without opening the browser.

Examples:
  # Open the billing page in the browser
  stackeye billing portal

  # Get the URL without opening browser (for scripting)
  stackeye billing portal --url-only

  # Output as JSON for automation
  stackeye billing portal --url-only -o json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBillingPortal()
		},
	}

	// Add flags
	cmd.Flags().BoolVar(&portalFlags.urlOnly, "url-only", false, "Print the URL without opening the browser")

	return cmd
}

// runBillingPortal opens the website's billing page. The Stripe portal itself
// needs a signed-in person, so no API key can open it.
func runBillingPortal() error {
	cfg := GetConfig()
	origin, ok := auth.WebOrigin(config.GetAPIURL(cfg))
	if !ok {
		return errors.New("the billing page is on the website of your StackEye server, under Settings > Billing")
	}
	page := origin + "/settings/organization/billing"

	if cfg != nil && cfg.Preferences != nil {
		switch cfg.Preferences.OutputFormat {
		case "json", "yaml":
			return output.Print(&client.PortalSessionResponse{SessionURL: page})
		}
	}
	if portalFlags.urlOnly {
		fmt.Println(page)
		return nil
	}

	fmt.Printf("Billing page: %s\n", page)
	if err := browserOpener(page); err != nil {
		fmt.Println("Could not open the browser. Open the address above yourself.")
	}
	return nil
}
