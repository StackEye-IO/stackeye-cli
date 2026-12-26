package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/StackEye-IO/stackeye-go-sdk/config"
)

// The key from the environment works without saved settings, and org switch
// must not touch the settings of a context that it does not belong to.
func TestEnvironmentKey(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-API-Key"); got != "se_env" {
			t.Errorf("%s was called with key %q", r.URL.Path, got)
		}
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"valid":true,"organization_id":"2f6d0c1e-3f0e-4c5e-9a53-0d6a5d0c9b11","organization_name":"Key Org","auth_type":"api_key"}`))
	}))
	t.Cleanup(server.Close)
	t.Setenv("STACKEYE_API_KEY", "se_env")
	t.Setenv("STACKEYE_API_URL", server.URL)

	original := loadedConfig
	t.Cleanup(func() { loadedConfig = original })

	loadedConfig = config.NewConfig()
	if err := runWhoami(); err != nil {
		t.Fatalf("whoami without saved settings: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("whoami called %v, want one call", paths)
	}

	file := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("STACKEYE_CONFIG", file)
	saved := config.NewConfig()
	saved.CurrentContext = "work"
	saved.SetContext("work", &config.Context{APIURL: server.URL, APIKey: "se_saved", OrganizationName: "Work"})
	if err := saved.SaveTo(file); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	loadedConfig = saved
	if err := runOrgSwitch(t.Context(), "other"); err == nil || !strings.Contains(err.Error(), "STACKEYE_API_KEY is set") {
		t.Fatalf("org switch error = %v, want a refusal", err)
	}
	if after, err := os.ReadFile(file); err != nil || string(after) != string(before) {
		t.Fatalf("org switch changed the settings (%v)", err)
	}
	if len(paths) != 1 {
		t.Fatalf("org switch called the API: %v", paths)
	}

	// The dependency tree asks for the organization of the key.
	_ = runProbeDepsTreeCmd(t.Context(), "", "", true)
	if len(paths) != 3 || !strings.Contains(paths[2], "2f6d0c1e-3f0e-4c5e-9a53-0d6a5d0c9b11") {
		t.Fatalf("deps tree called %v, want the organization of the key", paths[1:])
	}
}
