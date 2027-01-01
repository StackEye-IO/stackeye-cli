package cmd

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-cli/internal/output"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/spf13/cobra"
)

// deviceListTimeout is the maximum time to wait for the device and patch endpoints.
const deviceListTimeout = 30 * time.Second

// devicePatchFilters are the values of --patch.
var devicePatchFilters = []string{
	string(client.DevicePatchSecurityPending),
	string(client.DevicePatchRebootRequired),
	string(client.DevicePatchStale),
	string(client.DevicePatchUnknown),
}

// NewDeviceListCmd creates the device list subcommand.
func NewDeviceListCmd() *cobra.Command {
	var patch string
	cmd := &cobra.Command{
		Use:     "list",
		Short:   "List devices with their patch state",
		Aliases: []string{"ls"},
		Long: `List the organization's devices, newest first.

The PATCHES column shows pending updates, pending security updates and whether the
device waits for a reboot. "unknown" means that nothing has reported it. "(stale)"
means that the last report is too old to rely on.

Examples:
  # List all devices
  stackeye device list

  # Only devices with pending security updates
  stackeye device list --patch security_pending

  # Only devices waiting for a reboot, as JSON
  stackeye device list --patch reboot_required -o json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("patch") && !slices.Contains(devicePatchFilters, patch) {
				return fmt.Errorf("invalid value %q for --patch: must be one of: %s", patch, strings.Join(devicePatchFilters, ", "))
			}
			return runDeviceList(cmd.Context(), client.DevicePatchFilter(patch))
		},
	}
	cmd.Flags().StringVar(&patch, "patch", "", "only devices with this patch state: "+strings.Join(devicePatchFilters, ", "))
	_ = cmd.RegisterFlagCompletionFunc("patch", cobra.FixedCompletions(devicePatchFilters, cobra.ShellCompDirectiveNoFileComp))
	return cmd
}

func runDeviceList(ctx context.Context, filter client.DevicePatchFilter) error {
	apiClient, err := api.GetClient()
	if err != nil {
		return fmt.Errorf("failed to initialize API client: %w", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, deviceListTimeout)
	defer cancel()

	var devices []client.Device
	if filter == "" {
		devices, err = client.ListDevices(reqCtx, apiClient)
	} else {
		devices, err = client.ListDevicesByPatch(reqCtx, apiClient, filter)
	}
	if err != nil {
		return fmt.Errorf("failed to list devices: %w", err)
	}
	if len(devices) == 0 && filter != "" {
		return output.PrintEmpty("No devices with this patch state.")
	}
	return output.PrintDevices(devices)
}
