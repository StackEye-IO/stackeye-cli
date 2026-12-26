// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-cli/internal/dryrun"
	cliinteractive "github.com/StackEye-IO/stackeye-cli/internal/interactive"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/spf13/cobra"
)

// statusPageRemoveProbeTimeout is the maximum time to wait for the remove-probe API response.
const statusPageRemoveProbeTimeout = 30 * time.Second

// statusPageRemoveProbeFlags holds the flag values for the status-page remove-probe command.
type statusPageRemoveProbeFlags struct {
	probeID string
	yes     bool // Skip confirmation prompt
}

// NewStatusPageRemoveProbeCmd creates and returns the status-page remove-probe subcommand.
func NewStatusPageRemoveProbeCmd() *cobra.Command {
	flags := &statusPageRemoveProbeFlags{}

	cmd := &cobra.Command{
		Use:   "remove-probe <status-page-id>",
		Short: "Remove a probe from a status page",
		Long: `Remove a probe from a status page.

This command removes an existing probe association from a status page. The probe
itself is not deleted, only its display on the status page is removed.

By default, the command will prompt for confirmation before removing. Use --yes
to skip the confirmation prompt for scripting or automation.

Flags:
  --probe-id    Required. The name or ID of the probe to remove
                (see 'stackeye probe list -o wide').
  --yes, -y     Skip confirmation prompt.

Examples:
  # Remove a probe from status page 123 (with confirmation)
  stackeye status-page remove-probe 123 --probe-id "Website"

  # Remove a probe without confirmation
  stackeye status-page remove-probe 123 --probe-id "Website" --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runStatusPageRemoveProbe(cmd.Context(), args[0], flags)
		},
	}

	cmd.Flags().StringVar(&flags.probeID, "probe-id", "", "name or ID of the probe to remove (required, see 'stackeye probe list -o wide')")
	cmd.Flags().BoolVarP(&flags.yes, "yes", "y", false, "skip confirmation prompt")

	_ = cmd.MarkFlagRequired("probe-id")

	return cmd
}

// runStatusPageRemoveProbe executes the status-page remove-probe command logic.
func runStatusPageRemoveProbe(ctx context.Context, idArg string, flags *statusPageRemoveProbeFlags) error {
	// Parse and validate status page ID
	id, err := parseStatusPageID(idArg)
	if err != nil || id == 0 {
		return fmt.Errorf("invalid status page ID %q: must be a positive integer", idArg)
	}

	if flags.probeID == "" {
		return fmt.Errorf("--probe-id is required")
	}

	// Dry-run check: after validation, before API calls
	if GetDryRun() {
		dryrun.PrintAction("remove probe from", "status page",
			"Status Page ID", idArg,
			"Probe", flags.probeID,
		)
		return nil
	}

	// Get authenticated API client
	apiClient, err := api.GetClient()
	if err != nil {
		return fmt.Errorf("failed to initialize API client: %w", err)
	}

	probeID, err := resolveProbeFlag(ctx, apiClient, flags.probeID)
	if err != nil {
		return err
	}

	// Prompt for confirmation unless --yes flag is set or --no-input is enabled
	message := fmt.Sprintf("Are you sure you want to remove probe %s from status page %d?", flags.probeID, id)

	confirmed, err := cliinteractive.Confirm(message, cliinteractive.WithYesFlag(flags.yes))
	if err != nil {
		return err
	}
	if !confirmed {
		fmt.Println("Remove cancelled.")
		return nil
	}

	// Remove the probe from the status page
	removeCtx, cancel := context.WithTimeout(ctx, statusPageRemoveProbeTimeout)
	err = client.RemoveProbeFromStatusPage(removeCtx, apiClient, id, probeID)
	cancel()

	if err != nil {
		return fmt.Errorf("failed to remove probe from status page: %w", err)
	}

	// Display success message
	fmt.Printf("Removed probe %s from status page %d\n", flags.probeID, id)

	return nil
}
