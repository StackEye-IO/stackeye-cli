// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-cli/internal/output"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/StackEye-IO/stackeye-go-sdk/config"
	sdkoutput "github.com/StackEye-IO/stackeye-go-sdk/output"
	"github.com/spf13/cobra"
)

const (
	// whoamiTimeout is the maximum time to wait for the API response.
	whoamiTimeout = 30 * time.Second
)

// NewWhoamiCmd creates and returns the whoami command.
func NewWhoamiCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "whoami",
		Short: "Display current user and context information",
		Long: `Display information about the currently authenticated user and active context.

Shows the user's email, name, and organization details from the current
context. This is useful for verifying which account and organization
you're operating as before running commands.

If you're not logged in, the command will indicate that no credentials
are configured and suggest running 'stackeye login'.

Examples:
  # Show current user info
  stackeye whoami

  # Show user info for a specific context
  stackeye whoami --context production

  # Machine-readable output
  stackeye whoami --output json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runWhoami()
		},
	}

	return cmd
}

// runWhoami executes the whoami command.
func runWhoami() error {
	cfg := GetConfig()
	printer := output.NewPrinter(cfg)
	structured := printer.Format() == sdkoutput.FormatJSON || printer.Format() == sdkoutput.FormatYAML
	signedOut := func(message string) error {
		if structured {
			return printer.Print(map[string]bool{"valid": false})
		}
		fmt.Println("Not logged in.")
		fmt.Println(message)
		return nil
	}
	if cfg == nil {
		return signedOut("Run 'stackeye login' to authenticate.")
	}

	// Check if there's a current context
	if cfg.CurrentContext == "" {
		return signedOut("No context configured. Run 'stackeye login' to authenticate.")
	}

	// Get the current context
	ctx, err := cfg.GetCurrentContext()
	if err != nil {
		return signedOut(fmt.Sprintf("Context '%s' not found. Run 'stackeye login' to authenticate.", cfg.CurrentContext))
	}

	// Check if there's an API key
	if ctx.APIKey == "" {
		return signedOut(fmt.Sprintf("No credentials for context '%s'. Run 'stackeye login' to authenticate.", cfg.CurrentContext))
	}

	// Create API client and verify credentials (with verbosity options)
	opts := api.GetClientOptions()
	apiClient := client.New(ctx.APIKey, ctx.EffectiveAPIURL(), opts...)

	reqCtx, cancel := context.WithTimeout(context.Background(), whoamiTimeout)
	defer cancel()

	// Use VerifyCLICredentials instead of GetCurrentUser
	// This endpoint works with API key auth and returns user info from the API key creator
	verifyResp, err := client.VerifyCLICredentials(reqCtx, apiClient)
	if err != nil {
		return fmt.Errorf("failed to verify credentials: %w", err)
	}

	if !verifyResp.Valid {
		return signedOut("Run 'stackeye login' to authenticate.")
	}

	if structured {
		// Project only display fields. The context itself contains the API key.
		return printer.Print(whoamiOutput{
			Valid:            verifyResp.Valid,
			Context:          cfg.CurrentContext,
			APIURL:           ctx.EffectiveAPIURL(),
			OrganizationID:   verifyResp.OrganizationID,
			OrganizationName: verifyResp.OrganizationName,
			AuthType:         verifyResp.AuthType,
			UserEmail:        verifyResp.UserEmail,
			UserName:         verifyResp.UserName,
			IsPlatformAdmin:  verifyResp.IsPlatformAdmin,
		})
	}

	// Print user and organization information
	printWhoamiInfoFromVerify(cfg.CurrentContext, ctx, verifyResp)

	return nil
}

type whoamiOutput struct {
	Valid            bool   `json:"valid" yaml:"valid"`
	Context          string `json:"context" yaml:"context"`
	APIURL           string `json:"api_url" yaml:"api_url"`
	OrganizationID   string `json:"organization_id" yaml:"organization_id"`
	OrganizationName string `json:"organization_name" yaml:"organization_name"`
	AuthType         string `json:"auth_type" yaml:"auth_type"`
	UserEmail        string `json:"user_email,omitempty" yaml:"user_email,omitempty"`
	UserName         string `json:"user_name,omitempty" yaml:"user_name,omitempty"`
	IsPlatformAdmin  bool   `json:"is_platform_admin" yaml:"is_platform_admin"`
}

// printWhoamiInfoFromVerify formats and prints the user and context information
// from the CLI credential verification response.
func printWhoamiInfoFromVerify(contextName string, ctx *config.Context, resp *client.CLIVerifyResponse) {
	fmt.Println()

	// User info (if available from API key creator)
	if resp.UserEmail != "" {
		fmt.Printf("User:         %s\n", resp.UserEmail)
		if resp.UserName != "" && resp.UserName != resp.UserEmail {
			fmt.Printf("Name:         %s\n", resp.UserName)
		}
		if resp.IsPlatformAdmin {
			fmt.Printf("Role:         Platform Admin\n")
		}
		fmt.Println()
	}

	// Context info
	fmt.Printf("Context:      %s\n", contextName)
	fmt.Printf("Organization: %s (%s)\n", resp.OrganizationName, resp.OrganizationID)
	fmt.Printf("API URL:      %s\n", ctx.EffectiveAPIURL())
	fmt.Printf("Auth Type:    %s\n", resp.AuthType)

	fmt.Println()
}
