package cmd

import (
	"context"
	"fmt"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-cli/internal/output"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/spf13/cobra"
)

// NewDevicePatchStatusCmd creates the device patch-status subcommand.
func NewDevicePatchStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "patch-status <device-id>",
		Short: "Show a device's patch state from every source",
		Long: `Show the patch state that each source reported for a device: pending updates,
pending security updates, and whether the device waits for a reboot.

The device can be specified by UUID or by exact name match. "unknown" means that the
source could not tell. Use -o wide for the boot time and the age of the package lists.

Examples:
  # Show a device's patch state
  stackeye device patch-status web-01

  # Output as JSON for scripting
  stackeye device patch-status web-01 -o json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDevicePatchStatus(cmd.Context(), args[0])
		},
	}
}

func runDevicePatchStatus(ctx context.Context, device string) error {
	apiClient, err := api.GetClient()
	if err != nil {
		return fmt.Errorf("failed to initialize API client: %w", err)
	}
	id, err := ResolveDeviceID(ctx, apiClient, device)
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, deviceListTimeout)
	defer cancel()
	states, err := client.GetDevicePatchState(reqCtx, apiClient, id)
	if err != nil {
		return fmt.Errorf("failed to get the device's patch state: %w", err)
	}
	return output.PrintDevicePatchStates(states)
}

// NewDevicePatchSummaryCmd creates the device patch-summary subcommand.
func NewDevicePatchSummaryCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "patch-summary",
		Short: "Count devices by patch state",
		Long: `Count the organization's devices by patch state. A device can be in several groups.
To see the devices of a group, use "stackeye device list --patch <group>".

Examples:
  # Count devices by patch state
  stackeye device patch-summary

  # Output as JSON for scripting
  stackeye device patch-summary -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDevicePatchSummary(cmd.Context())
		},
	}
}

func runDevicePatchSummary(ctx context.Context) error {
	apiClient, err := api.GetClient()
	if err != nil {
		return fmt.Errorf("failed to initialize API client: %w", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, deviceListTimeout)
	defer cancel()
	summary, err := client.GetDevicePatchSummary(reqCtx, apiClient)
	if err != nil {
		return fmt.Errorf("failed to get the patch summary: %w", err)
	}
	return output.PrintDevicePatchSummary(*summary)
}
