// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-cli/internal/config"
	"github.com/StackEye-IO/stackeye-cli/internal/output"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/spf13/cobra"
)

// orgListTimeout is the maximum time to wait for the API response.
const orgListTimeout = 30 * time.Second

// savedOrganization is an organization that the CLI has an API key for.
type savedOrganization struct {
	Current string `table:"CURRENT" json:"-" yaml:"-"`
	Name    string `table:"NAME" json:"name" yaml:"name"`
	Context string `table:"CONTEXT" json:"context" yaml:"context"`
	ID      string `table:"ID" json:"id" yaml:"id"`
	APIURL  string `table:"API URL,wide" json:"api_url" yaml:"api_url"`

	IsCurrent bool `table:"-" json:"is_current" yaml:"is_current"`
}

// NewOrgListCmd creates and returns the org list subcommand.
func NewOrgListCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the organizations you are logged in to",
		Long: `List the organizations you are logged in to.

An API key belongs to one organization, so this shows the organizations of your
saved contexts and marks the one in use. To add another organization, run
'stackeye login' and choose it in the browser. The website shows all
organizations you belong to.

Examples:
  # List the organizations
  stackeye org list

  # Output as JSON for scripting
  stackeye org list -o json

  # Output as YAML
  stackeye org list -o yaml`,
		Aliases: []string{"ls"},
		RunE: func(cmd *cobra.Command, args []string) error {
			return runOrgList(cmd.Context())
		},
	}

	return cmd
}

// runOrgList executes the org list command logic.
func runOrgList(ctx context.Context) error {
	cfg := GetConfig()
	if cfg == nil {
		return fmt.Errorf("failed to load config: %w", api.ErrConfigNotLoaded)
	}

	orgs := []savedOrganization{}
	add := func(o savedOrganization) {
		if o.IsCurrent {
			o.Current = "*"
		}
		orgs = append(orgs, o)
	}

	// A key from the environment wins over every saved context.
	envKey := os.Getenv(config.EnvAPIKey) != ""
	if envKey {
		creds, err := api.GetCredentials()
		if err != nil {
			return fmt.Errorf("failed to initialize API client: %w", err)
		}
		reqCtx, cancel := context.WithTimeout(ctx, orgListTimeout)
		defer cancel()
		org, err := keyOrganization(reqCtx, client.New(creds.APIKey, creds.APIURL, api.GetClientOptions()...))
		if err != nil {
			return err
		}
		add(savedOrganization{
			Name: org.OrganizationName, ID: org.OrganizationID, APIURL: creds.APIURL,
			Context: creds.Source, IsCurrent: true,
		})
	}

	for _, name := range cfg.ContextNames() {
		saved, err := cfg.GetContext(name)
		if err != nil || saved == nil || saved.APIKey == "" {
			continue // logged out, or not usable
		}
		add(savedOrganization{
			Name: saved.OrganizationName, ID: saved.OrganizationID, APIURL: saved.EffectiveAPIURL(),
			Context: name, IsCurrent: !envKey && name == cfg.CurrentContext,
		})
	}

	if len(orgs) == 0 {
		return output.PrintEmpty("You are not logged in to any organization. Run 'stackeye login' first.")
	}
	return output.Print(orgs)
}
