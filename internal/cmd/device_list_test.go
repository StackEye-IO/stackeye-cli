package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-go-sdk/config"
)

const patchTestDevice = "550e8400-e29b-41d4-a716-446655440000"

// runDeviceCmd runs a device command against an API that gives the answers by path, and
// returns the requests and what was printed.
func runDeviceCmd(t *testing.T, answers map[string]string, args ...string) (requests []string, printed string, err error) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.RequestURI())
		body, ok := answers[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	prev := api.SetConfigGetter(func() *config.Config {
		return &config.Config{CurrentContext: "test", Contexts: map[string]*config.Context{"test": {APIURL: srv.URL, APIKey: "test-api-key"}}}
	})
	defer api.SetConfigGetter(prev)

	stdout := os.Stdout
	r, w, pipeErr := os.Pipe()
	if pipeErr != nil {
		t.Fatal(pipeErr)
	}
	os.Stdout = w
	cmd := NewDeviceCmd()
	cmd.SetArgs(args)
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	err = cmd.Execute()
	os.Stdout = stdout
	_ = w.Close()
	out, _ := io.ReadAll(r)
	return requests, string(out), err
}

func TestDeviceList(t *testing.T) {
	answers := map[string]string{"/v1/devices": `{"status":"success","data":{"devices":[
		{"id":"` + patchTestDevice + `","name":"web-01","status":"up","patch":{"updates_pending":12,"security_pending":3,"reboot_required":true,"source":"station","observed_at":"2026-12-31T10:00:00Z","stale":false}},
		{"name":"web-02","status":"up","patch":null}]}}`}
	requests, printed, err := runDeviceCmd(t, answers, "list")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(requests, []string{"/v1/devices"}) {
		t.Errorf("requests = %v", requests)
	}
	for _, want := range []string{"PATCHES", "12 pending, 3 security, reboot", "unknown"} {
		if !strings.Contains(printed, want) {
			t.Errorf("%q is missing in:\n%s", want, printed)
		}
	}

	requests, _, err = runDeviceCmd(t, answers, "list", "--patch", "reboot_required")
	if err != nil || !slices.Equal(requests, []string{"/v1/devices?patch=reboot_required"}) {
		t.Errorf("requests = %v, err = %v", requests, err)
	}
}

func TestDeviceList_InvalidPatch(t *testing.T) {
	for _, value := range []string{"security", ""} {
		requests, _, err := runDeviceCmd(t, nil, "list", "--patch", value)
		if err == nil || !strings.Contains(err.Error(), "security_pending, reboot_required, stale, unknown") || len(requests) != 0 {
			t.Errorf("--patch %q: requests = %v, err = %v", value, requests, err)
		}
	}
}

func TestDevicePatchStatus(t *testing.T) {
	path := "/v1/devices/" + patchTestDevice + "/patch-state"
	_, printed, err := runDeviceCmd(t, map[string]string{path: `{"data":{"patch_states":[{"updates_pending":null,"security_pending":0,"reboot_required":false,"source":"drydock","observed_at":"2026-12-31T10:00:00Z"}]}}`},
		"patch-status", patchTestDevice)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"drydock", "unknown", "not required", "2026-12-31 10:00 UTC"} {
		if !strings.Contains(printed, want) {
			t.Errorf("%q is missing in:\n%s", want, printed)
		}
	}

	_, printed, err = runDeviceCmd(t, map[string]string{path: `{"data":{"patch_states":[]}}`}, "patch-status", patchTestDevice)
	if err != nil || !strings.Contains(printed, "no source has reported") {
		t.Errorf("printed %q, err = %v", printed, err)
	}
	if _, _, err = runDeviceCmd(t, nil, "patch-status", patchTestDevice); err == nil {
		t.Error("a missing device must be an error")
	}
}

func TestDevicePatchSummary(t *testing.T) {
	requests, printed, err := runDeviceCmd(t, map[string]string{"/v1/devices/patch-summary": `{"data":{"devices_total":90,"with_security_pending":41,"reboot_required":32,"stale":23,"unknown":14}}`}, "patch-summary")
	if err != nil || len(requests) != 1 {
		t.Fatalf("requests = %v, err = %v", requests, err)
	}
	lines := strings.Fields(printed)
	for group, count := range map[string]string{"security_pending": "41", "reboot_required": "32", "stale": "23", "unknown": "14", "devices": "90"} {
		if i := slices.Index(lines, group); i < 0 || i+1 >= len(lines) || lines[i+1] != count {
			t.Errorf("%s isn't followed by %s in:\n%s", group, count, printed)
		}
	}
}
