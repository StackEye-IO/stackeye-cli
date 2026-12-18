package cmd

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/spf13/cobra"
)

// Do not enter the browser, device or supplied-key workflow for a plaintext
// destination. In particular, a local callback does not make the API local.
func TestCLIAuthFlagsRejectUnsafeOrigin(t *testing.T) {
	resetGlobalState()
	t.Cleanup(resetGlobalState)
	setupTestConfigDir(t)
	old := defaultAuthenticator
	t.Cleanup(func() { defaultAuthenticator = old })
	noInput = true
	configFile = filepath.Join(t.TempDir(), "isolated.yaml")
	srv, hits, _ := countingServer(t)
	for _, url := range []string{srv.URL, "http://api-dev.stackeye.io", "https://marker@api.stackeye.io", "https://api.stackeye.io?device_code=marker", "https://api.stackeye.io/#marker", "https://api.stackeye.io/unexpected"} {
		for _, mode := range []string{"login", "device", "setup"} {
			mock := &mockAuthenticator{err: os.ErrPermission}
			defaultAuthenticator = mock
			args := []string{"--api-url", url}
			var cmd *cobra.Command
			if mode == "setup" {
				cmd = NewSetupCmd()
				// Only the in-process test endpoint receives a synthetic key on a regressed build.
				if url != srv.URL {
					continue
				}
				args = append(args, "--api-key", "se_"+strings.Repeat("1", 64))
			} else {
				cmd = NewLoginCmd()
				args = append(args, "--debug")
				if mode == "device" {
					args = append(args, "--device")
				}
			}
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			cmd.SetArgs(args)
			err := cmd.Execute()
			if err == nil || !strings.Contains(err.Error(), "HTTPS") || strings.Contains(err.Error()+out.String(), "marker") || mock.called || hits.Load() != 0 {
				t.Fatalf("%s did not reject the origin safely before dispatch", mode)
			}
			if _, e := os.Stat(configFile); !os.IsNotExist(e) {
				t.Fatal("unexpected configuration write")
			}
		}
	}
}

func TestSetupRejectsUnverifiedKeyBeforeSave(t *testing.T) {
	resetGlobalState()
	t.Cleanup(resetGlobalState)
	setupTestConfigDir(t)
	configFile = filepath.Join(t.TempDir(), "existing.yaml")
	const existing = "current_context: isolated\ncontexts: {}\n"
	if err := os.WriteFile(configFile, []byte(existing), 0600); err != nil {
		t.Fatal(err)
	}
	for _, v := range []client.CLIVerifyResponse{
		{Valid: false, AuthType: "api_key", OrganizationID: "org"},
		{Valid: true, AuthType: "jwt", OrganizationID: "org"},
		{Valid: true, AuthType: "api_key"},
	} {
		srv := newMockVerifyServer(t, &v, http.StatusOK)
		err := runNonInteractiveAuth(t.Context(), &setupFlags{apiURL: srv.URL}, "se_"+strings.Repeat("2", 64))
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), "credential verification failed") {
			t.Fatal("setup accepted a failed identity check")
		}
		got, err := os.ReadFile(configFile)
		if err != nil || string(got) != existing {
			t.Fatal("existing context changed")
		}
	}
}

func TestCLIAuthFlagsPreserveExplicitDeviceSelection(t *testing.T) {
	resetGlobalState()
	t.Cleanup(resetGlobalState)
	setupTestConfigDir(t)
	const site = "https://api-staging.stackeye.io"
	for _, device := range []bool{true, false} {
		mock := &mockAuthenticator{err: os.ErrPermission}
		defaultAuthenticator = mock
		cmd := NewLoginCmd()
		args := []string{"--api-url", site}
		if device {
			args = append(args, "--device")
		}
		cmd.SetArgs(args)
		var out bytes.Buffer
		cmd.SetErr(&out)
		cmd.SetOut(&out)
		if err := cmd.Execute(); err == nil || !mock.called || mock.opts.Device != device || mock.opts.APIURL != site {
			t.Fatal("did not preserve the explicitly selected login mode")
		}
	}
}
