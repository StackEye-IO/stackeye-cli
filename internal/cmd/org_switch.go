// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-cli/internal/config"
	"github.com/StackEye-IO/stackeye-cli/internal/output"
	sdkconfig "github.com/StackEye-IO/stackeye-go-sdk/config"
	"github.com/spf13/cobra"
)

// orgSwitchTimeout is the maximum time to wait for the API response.
const orgSwitchTimeout = 30 * time.Second

// SwitchResult represents the result of an organization switch.
type SwitchResult struct {
	OrganizationID   string `json:"organization_id"`
	OrganizationName string `json:"organization_name"`
	Context          string `json:"context"`
	Message          string `json:"message"`
}

// NewOrgSwitchCmd creates and returns the org switch subcommand.
func NewOrgSwitchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "switch <id|name|context>",
		Short: "Switch to a different organization",
		Long: `Switch to another organization you are logged in to.

An API key belongs to one organization, so this changes to the saved context of
that organization. Name it by its ID, its name or its context, as shown by
'stackeye org list'. The key of the context is checked before the change.

If you are not logged in to the organization yet, run 'stackeye login' and
choose it in the browser.

Examples:
  # Switch by name
  stackeye org switch "Acme Corp"

  # Switch by ID
  stackeye org switch 550e8400-e29b-41d4-a716-446655440000

  # Verify the switch worked
  stackeye org get`,
		Aliases: []string{"use", "select"},
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runOrgSwitch(cmd.Context(), args[0])
		},
	}

	return cmd
}

// runOrgSwitch executes the org switch command logic.
func runOrgSwitch(ctx context.Context, identifier string) error {
	// A key from the environment wins over every saved context, so a switch
	// would change nothing.
	if os.Getenv(config.EnvAPIKey) != "" {
		return fmt.Errorf("%s is set, so commands use the organization of that key; unset it to switch", config.EnvAPIKey)
	}

	// Edit the file as it is on disk, not the flag-merged config root holds,
	// so one-run overrides (--output, --debug, ...) are never persisted.
	cfg, err := loadContextFile()
	if err != nil {
		return err
	}

	name, err := findOrganizationContext(cfg, identifier)
	if err != nil {
		return err
	}
	saved, err := cfg.GetContext(name)
	if err != nil {
		return fmt.Errorf("failed to get context %q: %w", name, err)
	}

	// The saved organization can be out of date, so ask the API whose key it is.
	reqCtx, cancel := context.WithTimeout(ctx, orgSwitchTimeout)
	defer cancel()
	org, err := keyOrganization(reqCtx, newCredentialClient(saved.APIKey, saved.EffectiveAPIURL(), api.GetClientOptions()...))
	if err != nil {
		return fmt.Errorf("cannot switch to context %q: %w", name, err)
	}
	if identifier != name && !organizationMatches(identifier, org.OrganizationID, org.OrganizationName) {
		return fmt.Errorf("the API key of context %q belongs to organization %q, not to %q; run 'stackeye login' and choose the organization in the browser", name, org.OrganizationName, identifier)
	}

	message := fmt.Sprintf("Switched to organization %q", org.OrganizationName)
	if cfg.CurrentContext == name {
		message = fmt.Sprintf("Already using organization %q", org.OrganizationName)
	}
	if cfg.CurrentContext != name || saved.OrganizationID != org.OrganizationID || saved.OrganizationName != org.OrganizationName {
		cfg.CurrentContext = name
		saved.OrganizationID, saved.OrganizationName = org.OrganizationID, org.OrganizationName
		// Save to the file LoadFile read (--config, STACKEYE_CONFIG, or the
		// default), never the SDK's default path (stackeye-6972).
		if err := config.SaveFile(cfg); err != nil {
			return fmt.Errorf("failed to save config: %w", err)
		}
	}
	warnEnvContextShadows(name)

	return output.Print(SwitchResult{
		OrganizationID:   org.OrganizationID,
		OrganizationName: org.OrganizationName,
		Context:          name,
		Message:          message,
	})
}

// findOrganizationContext returns the logged-in context that identifier names,
// by context name or by the ID or name of its organization. If several fit, the
// current one wins, then the only one on the current API URL.
func findOrganizationContext(cfg *sdkconfig.Config, identifier string) (string, error) {
	var fits, sameURL []string
	current, _ := cfg.GetContext(cfg.CurrentContext)
	for _, name := range cfg.ContextNames() {
		saved, err := cfg.GetContext(name)
		if err != nil || saved == nil || saved.APIKey == "" {
			continue
		}
		if name == identifier {
			return name, nil
		}
		if !organizationMatches(identifier, saved.OrganizationID, saved.OrganizationName) {
			continue
		}
		if name == cfg.CurrentContext {
			return name, nil
		}
		fits = append(fits, name)
		if current != nil && saved.EffectiveAPIURL() == current.EffectiveAPIURL() {
			sameURL = append(sameURL, name)
		}
	}
	switch {
	case len(fits) == 0:
		return "", fmt.Errorf("you are not logged in to organization %q; run 'stackeye login' and choose it in the browser, or see 'stackeye org list'", identifier)
	case len(sameURL) == 1:
		return sameURL[0], nil
	case len(fits) == 1:
		return fits[0], nil
	}
	return "", fmt.Errorf("several contexts belong to organization %q: %s; name the context instead", identifier, strings.Join(fits, ", "))
}
