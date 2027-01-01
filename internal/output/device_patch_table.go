package output

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
	sdkoutput "github.com/StackEye-IO/stackeye-go-sdk/output"
)

// unknownValue is shown for a value that no source reported. It must never read as 0.
const unknownValue = "unknown"

// DeviceTableRow is a row of the device list.
type DeviceTableRow struct {
	Name     string `table:"NAME"`
	Status   string `table:"STATUS"`
	Patches  string `table:"PATCHES"`
	Hostname string `table:"HOSTNAME"`
	Probes   string `table:"PROBES,wide"`
	Source   string `table:"SOURCE,wide"`
	ID       string `table:"ID,wide"`
}

// FormatDevices converts devices into table rows.
func FormatDevices(devices []client.Device) []DeviceTableRow {
	rows := make([]DeviceTableRow, 0, len(devices))
	for _, d := range devices {
		row := DeviceTableRow{Name: d.Name, Status: d.Status, Patches: formatPatches(d.Patch), Hostname: "-", Probes: "-", Source: d.Source, ID: d.ID.String()}
		if d.Hostname != nil && *d.Hostname != "" {
			row.Hostname = *d.Hostname
		}
		if d.ProbeCount != nil {
			row.Probes = strconv.Itoa(*d.ProbeCount)
		}
		rows = append(rows, row)
	}
	return rows
}

// formatPatches describes a patch state in a few words, such as "12 pending, 3 security, reboot".
func formatPatches(p *client.DevicePatch) string {
	if p == nil || (p.UpdatesPending == nil && p.SecurityPending == nil && p.RebootRequired == nil) {
		return unknownValue
	}
	var parts []string
	switch {
	case p.UpdatesPending == nil:
		parts = append(parts, "updates unknown")
	case *p.UpdatesPending == 0:
		parts = append(parts, "up to date")
	default:
		parts = append(parts, fmt.Sprintf("%d pending", *p.UpdatesPending))
	}
	switch {
	case p.SecurityPending != nil && *p.SecurityPending > 0:
		parts = append(parts, fmt.Sprintf("%d security", *p.SecurityPending))
	case p.SecurityPending == nil && p.UpdatesPending != nil && *p.UpdatesPending > 0:
		parts = append(parts, "security unknown")
	}
	if p.RebootRequired == nil {
		parts = append(parts, "reboot unknown")
	} else if *p.RebootRequired {
		parts = append(parts, "reboot")
	}
	text := strings.Join(parts, ", ")
	if p.Stale {
		text += " (stale)"
	}
	return text
}

// PrintDevices prints devices. JSON and YAML have the API's fields.
func PrintDevices(devices []client.Device) error {
	if len(devices) == 0 {
		return PrintEmpty("No devices found.")
	}
	return printRawOr(devices, func() any { return FormatDevices(devices) })
}

// DevicePatchTableRow is one source's patch state.
type DevicePatchTableRow struct {
	Source      string `table:"SOURCE"`
	Updates     string `table:"UPDATES"`
	Security    string `table:"SECURITY"`
	Reboot      string `table:"REBOOT"`
	Observed    string `table:"OBSERVED"`
	LastPatched string `table:"LAST PATCHED"`
	BootTime    string `table:"BOOT TIME,wide"`
	ListsAge    string `table:"LISTS AGE,wide"`
	Manager     string `table:"PACKAGE MANAGER,wide"`
}

// FormatDevicePatchStates converts patch states into table rows.
func FormatDevicePatchStates(states []client.DevicePatchSource) []DevicePatchTableRow {
	count := func(n *int) string {
		if n == nil {
			return unknownValue
		}
		return strconv.Itoa(*n)
	}
	at := func(t *time.Time) string {
		if t == nil {
			return unknownValue
		}
		return t.UTC().Format("2006-01-02 15:04 UTC")
	}
	rows := make([]DevicePatchTableRow, 0, len(states))
	for _, s := range states {
		row := DevicePatchTableRow{Source: s.Source, Updates: count(s.UpdatesPending), Security: count(s.SecurityPending), Reboot: unknownValue,
			Observed: at(&s.ObservedAt), LastPatched: at(s.LastPatchedAt), BootTime: at(s.BootTime), ListsAge: unknownValue, Manager: unknownValue}
		if s.RebootRequired != nil {
			row.Reboot = "not required"
			if *s.RebootRequired {
				row.Reboot = "required"
			}
		}
		if s.Stale {
			row.Observed += " (stale)"
		}
		if s.ListsAgeSeconds != nil {
			row.ListsAge = (time.Duration(*s.ListsAgeSeconds) * time.Second).Round(time.Minute).String()
			row.ListsAge = strings.TrimSuffix(row.ListsAge, "0s")
			if row.ListsAge == "" {
				row.ListsAge = "under 1m"
			}
		}
		if s.PackageManager != nil {
			row.Manager = *s.PackageManager
		}
		rows = append(rows, row)
	}
	return rows
}

// PrintDevicePatchStates prints what each source reported about a device.
func PrintDevicePatchStates(states []client.DevicePatchSource) error {
	if len(states) == 0 {
		return PrintEmpty("Patch state unknown: no source has reported on this device.")
	}
	return printRawOr(states, func() any { return FormatDevicePatchStates(states) })
}

// DevicePatchSummaryRow is the number of devices in one group.
type DevicePatchSummaryRow struct {
	Group   string `table:"PATCH STATE"`
	Devices int    `table:"DEVICES"`
}

// PrintDevicePatchSummary prints the number of devices by patch state.
func PrintDevicePatchSummary(s client.DevicePatchSummary) error {
	return printRawOr(s, func() any {
		return []DevicePatchSummaryRow{
			{string(client.DevicePatchSecurityPending), s.WithSecurityPending},
			{string(client.DevicePatchRebootRequired), s.RebootRequired},
			{string(client.DevicePatchStale), s.Stale},
			{string(client.DevicePatchUnknown), s.Unknown},
			{"all devices", s.DevicesTotal},
		}
	})
}

// printRawOr prints data for JSON and YAML, and rows otherwise.
func printRawOr(data any, rows func() any) error {
	printer := getPrinter()
	if format := printer.Format(); format == sdkoutput.FormatJSON || format == sdkoutput.FormatYAML {
		return printer.Print(data)
	}
	return printer.Print(rows())
}
