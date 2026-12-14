// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-cli/internal/dryrun"
	"github.com/StackEye-IO/stackeye-cli/internal/output"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/StackEye-IO/stackeye-go-sdk/client/admin"
	"github.com/spf13/cobra"
)

// adminWorkerKeyCreateTimeout is the maximum time to wait for the API response.
const adminWorkerKeyCreateTimeout = 30 * time.Second

// workerKeyCreateNameDeprecation is shown when --name is passed. The legacy
// wk_* worker keys had a display name; the M2M keys that replaced them
// (stackeye-7201) do not, so the value is accepted for compatibility and ignored.
const workerKeyCreateNameDeprecation = "worker keys are now M2M keys, which have no display name; the value is ignored"

// workerKeyCreateRegion is the region flag value.
var workerKeyCreateRegion string

// workerKeyCreateName is the deprecated name flag value. It is accepted so
// existing scripts keep working, and is never sent to the API.
var workerKeyCreateName string

// NewAdminWorkerKeyCreateCmd creates and returns the worker-key create command.
func NewAdminWorkerKeyCreateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new worker key",
		Long: `Create a new worker authentication key for a regional probe.

This command creates a regional M2M (machine-to-machine) key for
authenticating regional probe workers with the central API server. The
legacy wk_* worker-key format is retired, so the key is minted with the same
API as 'stackeye admin m2m-key create --region <region>'. The full key is only
displayed once at creation time - store it securely as it cannot be
retrieved later.

Worker keys are assigned to a specific region and used by the probe
controller in that region to authenticate API requests.

IMPORTANT: The key value shown in the output is sensitive and will only
be displayed this one time. Copy it immediately and store it securely.

The --name flag is deprecated and ignored: M2M keys have no display name.

Examples:
  # Create a worker key for NYC region
  stackeye admin worker-key create --region nyc3

  # Output as JSON for scripting
  stackeye admin worker-key create --region fra1 -o json`,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runAdminWorkerKeyCreate(cmd.Context())
		},
	}

	// Add required flags
	cmd.Flags().StringVarP(&workerKeyCreateRegion, "region", "r", "", "Region identifier for the worker key (required)")
	_ = cmd.MarkFlagRequired("region")

	// Deprecated flag, kept so existing invocations do not fail to parse.
	cmd.Flags().StringVarP(&workerKeyCreateName, "name", "n", "", "Deprecated and ignored: M2M worker keys have no display name")
	_ = cmd.Flags().MarkDeprecated("name", workerKeyCreateNameDeprecation)

	return cmd
}

// runAdminWorkerKeyCreate executes the worker-key create command logic.
func runAdminWorkerKeyCreate(ctx context.Context) error {
	// cobra's MarkFlagRequired only checks that --region was passed, so
	// --region="" still reaches here. Reject it before the dry-run and the API
	// call: an empty region would mint a GLOBAL key (stackeye-7201).
	region, err := validateWorkerKeyRegion(workerKeyCreateRegion)
	if err != nil {
		return err
	}

	// Dry-run check: after flag validation, before API calls
	if GetDryRun() {
		dryrun.PrintAction("create", "worker key",
			"Region", region,
			"Key type", "m2m",
		)
		return nil
	}

	// Get authenticated API client
	apiClient, err := api.GetClient()
	if err != nil {
		return fmt.Errorf("failed to initialize API client: %w", err)
	}

	response, err := createWorkerKey(ctx, apiClient, region)
	if err != nil {
		return err
	}

	// Check output format - use JSON/YAML if requested, otherwise pretty print
	cfg := GetConfig()
	if cfg != nil && cfg.Preferences != nil {
		switch cfg.Preferences.OutputFormat {
		case "json", "yaml":
			return output.Print(response)
		}
	}

	// Pretty print for table format (default)
	printWorkerKeyCreated(response)
	return nil
}

// createWorkerKey mints a regional M2M key for a probe worker. The legacy
// admin.CreateWorkerKey endpoint is retired (the API answers 410 Gone) and
// deprecated in the SDK in favour of admin.CreateM2MKey (stackeye-7201).
func createWorkerKey(ctx context.Context, apiClient *client.Client, region string) (*admin.CreateM2MKeyResponse, error) {
	// CreateM2MKeyRequest.Region is omitempty, and the API reads a missing
	// region as a global key valid in every region. A worker key is always
	// regional, so never send a blank region.
	region, err := validateWorkerKeyRegion(region)
	if err != nil {
		return nil, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, adminWorkerKeyCreateTimeout)
	defer cancel()

	response, err := admin.CreateM2MKey(reqCtx, apiClient, admin.CreateM2MKeyRequest{Region: region})
	if err != nil {
		return nil, fmt.Errorf("failed to create worker key: %w", err)
	}
	return response, nil
}

// validateWorkerKeyRegion trims the region and rejects a blank one. Global M2M
// keys are made with 'stackeye admin m2m-key create --global', never here.
func validateWorkerKeyRegion(region string) (string, error) {
	region = strings.TrimSpace(region)
	if region == "" {
		return "", fmt.Errorf("--region must not be empty: worker keys are regional (use 'stackeye admin m2m-key create --global' for a global key)")
	}
	return region, nil
}

// printWorkerKeyCreated formats and prints the created worker key in a human-friendly format.
func printWorkerKeyCreated(response *admin.CreateM2MKeyResponse) {
	fmt.Println()
	fmt.Println("╔════════════════════════════════════════════════════════════╗")
	fmt.Println("║              WORKER KEY CREATED SUCCESSFULLY               ║")
	fmt.Println("╚════════════════════════════════════════════════════════════╝")
	fmt.Println()

	// Key details
	fmt.Println("  Key Details:")
	fmt.Println("  ┌─────────────────────────────────────────────────────────┐")
	fmt.Printf("  │  ID:        %-44s │\n", truncateWorkerKeyField(response.Data.ID, 44))
	fmt.Printf("  │  Region:    %-44s │\n", response.Data.Region)
	fmt.Printf("  │  Prefix:    %-44s │\n", response.Data.KeyPrefix)
	fmt.Printf("  │  Type:      %-44s │\n", response.Data.KeyType)
	fmt.Printf("  │  Active:    %-44v │\n", response.Data.IsActive)
	fmt.Printf("  │  Created:   %-44s │\n", formatWorkerKeyTime(response.Data.CreatedAt))
	fmt.Println("  └─────────────────────────────────────────────────────────┘")
	fmt.Println()

	// Important warning about the key
	fmt.Println("  ┌─────────────────────────────────────────────────────────┐")
	fmt.Println("  │  ⚠️  IMPORTANT: Save this key immediately!               │")
	fmt.Println("  │  It will NOT be shown again.                            │")
	fmt.Println("  └─────────────────────────────────────────────────────────┘")
	fmt.Println()

	// The actual key (highlighted)
	fmt.Println("  Worker Key:")
	fmt.Println("  ┌─────────────────────────────────────────────────────────┐")
	fmt.Printf("    %s\n", response.Data.Key)
	fmt.Println("  └─────────────────────────────────────────────────────────┘")
	fmt.Println()

	// Usage hint
	fmt.Println("  Usage:")
	fmt.Println("    Add to your regional probe controller configuration:")
	fmt.Println()
	fmt.Println("    WORKER_KEY=" + response.Data.Key)
	fmt.Println()
	fmt.Println("    Or in the X-Worker-Key header:")
	fmt.Println("    X-Worker-Key: " + response.Data.Key)
	fmt.Println()
}

// truncateWorkerKeyField truncates a string to fit in the display.
func truncateWorkerKeyField(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= 3 {
		return s[:maxLen]
	}
	return s[:maxLen-3] + "..."
}

// formatWorkerKeyTime formats a time.Time for display.
func formatWorkerKeyTime(t time.Time) string {
	if t.IsZero() {
		return "Unknown"
	}
	return t.Format("2006-01-02 15:04:05 MST")
}
