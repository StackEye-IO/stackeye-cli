package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/StackEye-IO/stackeye-go-sdk/config"
)

// writeSetupTestConfig writes a one-context config whose API URL is apiURL.
func writeSetupTestConfig(t *testing.T, path, apiURL, apiKey string) {
	t.Helper()
	content := "current_context: test\n" +
		"contexts:\n" +
		"  test:\n" +
		"    api_url: " + apiURL + "\n" +
		"    api_key: " + apiKey + "\n" +
		"    organization_name: Test Org\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

// countingServer returns an httptest server that counts requests to the CLI
// credential-verify endpoint, and records the API key it was sent.
func countingServer(t *testing.T) (*httptest.Server, *atomic.Int32, *atomic.Value) {
	t.Helper()
	return newCountingServer(t, httptest.NewServer)
}

// Exercise the HTTPS flag boundary and real SDK verification. Trust only the
// in-process fixture at its exact origin, with normal certificate checks.
func countingTLSServer(t *testing.T) (*httptest.Server, *atomic.Int32, *atomic.Value) {
	t.Helper()
	srv, hits, key := newCountingServer(t, httptest.NewTLSServer)
	original := newCredentialClient
	t.Cleanup(func() { newCredentialClient = original })
	newCredentialClient = func(apiKey, origin string, opts ...client.Option) *client.Client {
		if origin != srv.URL {
			t.Fatal("unexpected verification origin")
		}
		return original(apiKey, origin, append(opts, client.WithHTTPClient(srv.Client()))...)
	}
	return srv, hits, key
}

func newCountingServer(t *testing.T, start func(http.Handler) *httptest.Server) (*httptest.Server, *atomic.Int32, *atomic.Value) {
	t.Helper()
	var hits atomic.Int32
	var key atomic.Value
	srv := start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/cli-auth/verify" {
			hits.Add(1)
			key.Store(r.Header.Get("X-API-Key"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"valid":true,"auth_type":"api_key","organization_id":"org-acme","organization_name":"Acme"}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &hits, &key
}

// stackeye-6955: `setup --no-input` status must read the --config file, not
// the default config. Before the fix it read the default path and verified
// that context's key against that context's API (in practice: production
// with the developer's real key).
func TestRunNonInteractiveStatus_HonorsConfigFlag(t *testing.T) {
	resetGlobalState()
	t.Cleanup(resetGlobalState)
	noInput = true

	flagSrv, flagHits, flagKey := countingServer(t)
	defaultSrv, defaultHits, _ := countingServer(t)

	// A config at the DEFAULT location stands in for the developer's real
	// config. It must not be read.
	writeSetupTestConfig(t, config.ConfigPath(), defaultSrv.URL, "se_default_should_not_be_used")

	configFile = filepath.Join(t.TempDir(), "flag-config.yaml")
	writeSetupTestConfig(t, configFile, flagSrv.URL, "se_from_config_flag")
	t.Cleanup(func() { _ = os.Remove(config.ConfigPath()) })

	if err := runNonInteractiveStatus(t.Context(), &setupFlags{}); err != nil {
		t.Fatalf("runNonInteractiveStatus() error: %v", err)
	}

	if got := defaultHits.Load(); got != 0 {
		t.Fatalf("default-config API was called %d times; --config was ignored", got)
	}
	if got := flagHits.Load(); got != 1 {
		t.Fatalf("--config API verify calls = %d, want 1", got)
	}
	if got, _ := flagKey.Load().(string); got != "se_from_config_flag" {
		t.Fatalf("verify sent X-API-Key %q, want the --config file's key", got)
	}
}

// With --config pointing at a missing file, status must report "not
// configured" from that (empty) file instead of falling back to the default
// config and calling its API.
func TestRunNonInteractiveStatus_MissingConfigFlagFileDoesNotFallBack(t *testing.T) {
	resetGlobalState()
	t.Cleanup(resetGlobalState)
	noInput = true

	defaultSrv, defaultHits, _ := countingServer(t)
	writeSetupTestConfig(t, config.ConfigPath(), defaultSrv.URL, "se_default_should_not_be_used")
	t.Cleanup(func() { _ = os.Remove(config.ConfigPath()) })

	configFile = filepath.Join(t.TempDir(), "missing.yaml")

	if err := runNonInteractiveStatus(t.Context(), &setupFlags{}); err != nil {
		t.Fatalf("runNonInteractiveStatus() error: %v", err)
	}
	if got := defaultHits.Load(); got != 0 {
		t.Fatalf("default-config API was called %d times; --config was ignored", got)
	}
}

// saveSetupConfig must write to the --config file, not the default path.
func TestSaveSetupConfig_WritesConfigFlagPath(t *testing.T) {
	resetGlobalState()
	t.Cleanup(resetGlobalState)

	configFile = filepath.Join(t.TempDir(), "out.yaml")
	cfg := config.NewConfig()
	cfg.SetContext("test", &config.Context{APIURL: "http://127.0.0.1:1", APIKey: "se_x"})
	cfg.CurrentContext = "test"

	if err := saveSetupConfig(cfg); err != nil {
		t.Fatalf("saveSetupConfig() error: %v", err)
	}
	if _, err := os.Stat(configFile); err != nil {
		t.Fatalf("--config file not written: %v", err)
	}
	if _, err := os.Stat(config.ConfigPath()); !os.IsNotExist(err) {
		t.Fatalf("default config path was written (stat err = %v)", err)
	}
}
