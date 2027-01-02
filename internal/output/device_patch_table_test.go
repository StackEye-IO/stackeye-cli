package output

import (
	"testing"
	"time"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
)

func TestFormatPatches(t *testing.T) {
	yes, no := true, false
	n := func(v int) *int { return &v }
	for _, tc := range []struct {
		want  string
		patch *client.DevicePatch
	}{
		{"unknown", nil},
		{"unknown", &client.DevicePatch{Stale: true}},
		{"up to date", &client.DevicePatch{UpdatesPending: n(0), SecurityPending: n(0), RebootRequired: &no}},
		{"up to date, reboot", &client.DevicePatch{UpdatesPending: n(0), SecurityPending: n(0), RebootRequired: &yes}},
		{"12 pending, 3 security, reboot (stale)", &client.DevicePatch{UpdatesPending: n(12), SecurityPending: n(3), RebootRequired: &yes, Stale: true}},
		{"12 pending", &client.DevicePatch{UpdatesPending: n(12), SecurityPending: n(0), RebootRequired: &no}},
		{"12 pending, security unknown, reboot unknown", &client.DevicePatch{UpdatesPending: n(12)}},
		{"updates unknown, 2 security", &client.DevicePatch{SecurityPending: n(2), RebootRequired: &no}},
		{"updates unknown, reboot", &client.DevicePatch{RebootRequired: &yes}},
	} {
		if got := formatPatches(tc.patch); got != tc.want {
			t.Errorf("formatPatches(%+v) = %q, want %q", tc.patch, got, tc.want)
		}
	}
}

func TestFormatDevicePatchStates(t *testing.T) {
	at := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	yes, zero, age, apt := true, 0, 5400, "apt"
	rows := FormatDevicePatchStates([]client.DevicePatchSource{
		{DevicePatch: client.DevicePatch{Source: "drydock", ObservedAt: at}},
		{DevicePatch: client.DevicePatch{Source: "station", ObservedAt: at, Stale: true, UpdatesPending: &zero, SecurityPending: &zero,
			RebootRequired: &yes, ListsAgeSeconds: &age, BootTime: &at, LastPatchedAt: &at}, PackageManager: &apt},
	})
	want := []DevicePatchTableRow{
		{"drydock", "unknown", "unknown", "unknown", "2026-12-31 10:00 UTC", "unknown", "unknown", "unknown", "unknown"},
		{"station", "0", "0", "required", "2026-12-31 10:00 UTC (stale)", "2026-12-31 10:00 UTC", "2026-12-31 10:00 UTC", "1h30m", "apt"},
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want[i])
		}
	}
}

func TestFormatDevices(t *testing.T) {
	host, probes := "web-01.example.com", 4
	rows := FormatDevices([]client.Device{{Name: "web-01", Status: "up", Hostname: &host, ProbeCount: &probes, Source: "stackeye"}, {Name: "web-02"}})
	if rows[0].Hostname != host || rows[0].Probes != "4" || rows[0].Patches != "unknown" {
		t.Errorf("row = %+v", rows[0])
	}
	if rows[1].Hostname != "-" || rows[1].Probes != "-" {
		t.Errorf("missing values: %+v", rows[1])
	}
}
