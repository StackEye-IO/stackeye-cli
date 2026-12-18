package cmd

// stackeye-6972: every command that reads or writes the config file must use
// the one resolver (--config, then STACKEYE_CONFIG, then the default path).
//
// Each test plants a DECOY config at the default path. Its contexts point at
// an httptest server that fails the test if it is ever called, and the decoy
// file must be byte-for-byte unchanged afterwards. The real config is given
// with --config or with STACKEYE_CONFIG, and the test asserts the command
// read and wrote that file. Commands run through rootCmd so the --config flag
// wiring is exercised too. Everything stays on loopback (testutil.RunIsolated).

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/StackEye-IO/stackeye-cli/internal/auth"
	cliconfig "github.com/StackEye-IO/stackeye-cli/internal/config"
	"github.com/StackEye-IO/stackeye-cli/internal/telemetry"
	sdkconfig "github.com/StackEye-IO/stackeye-go-sdk/config"
)

const (
	decoyAPIKey  = "se_" + "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	targetAPIKey = "se_" + "1111111111111111111111111111111111111111111111111111111111111111"
	newAPIKey    = "se_" + "2222222222222222222222222222222222222222222222222222222222222222"
)

// decoy is a config planted at the default path that no command may use.
type decoy struct {
	path string
	data []byte
	hits *atomic.Int32
}

// plantDecoy writes the decoy config at the SDK default path. Its current
// context, a second context named "acme" and its telemetry preferences all
// differ from the target config, so reading it changes observable behaviour.
// sameURLAs, when set, is used as the "acme" context's API URL (login uses it
// to make an accidental read of the decoy fail the already-logged-in check).
func plantDecoy(t *testing.T, sameURLAs string) *decoy {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		t.Errorf("decoy default-config API was called: %s %s (config resolver ignored --config/STACKEYE_CONFIG)", r.Method, r.URL.Path)
		http.Error(w, "decoy", http.StatusTeapot)
	}))
	t.Cleanup(srv.Close)

	acmeURL := srv.URL
	if sameURLAs != "" {
		acmeURL = sameURLAs
	}
	content := "current_context: decoy\n" +
		"contexts:\n" +
		"  decoy:\n" +
		"    api_url: " + srv.URL + "\n" +
		"    api_key: " + decoyAPIKey + "\n" +
		"    organization_id: org-decoy\n" +
		"    organization_name: Decoy Org\n" +
		"  acme:\n" +
		"    api_url: " + acmeURL + "\n" +
		"    api_key: " + decoyAPIKey + "\n" +
		"    organization_name: Acme\n" +
		"preferences:\n" +
		"  telemetry_enabled: true\n" +
		"  telemetry_prompted: true\n"

	path := sdkconfig.ConfigPath()
	if path == "" {
		t.Fatal("sdk default config path is empty")
	}
	if root := os.Getenv("HOME"); root == "" || !strings.HasPrefix(path, root) {
		t.Fatalf("default config path %q is not under the isolated HOME %q", path, root)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir decoy dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write decoy: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(path) })
	return &decoy{path: path, data: []byte(content), hits: &hits}
}

// assertUntouched fails if the decoy file changed or its API was called.
func (d *decoy) assertUntouched(t *testing.T) {
	t.Helper()
	got, err := os.ReadFile(d.path)
	if err != nil {
		t.Fatalf("read decoy: %v", err)
	}
	if !bytes.Equal(got, d.data) {
		t.Fatalf("decoy default config was rewritten:\n%s", got)
	}
	if n := d.hits.Load(); n != 0 {
		t.Fatalf("decoy API called %d times", n)
	}
}

// writeTargetConfig writes the config the command is pointed at.
func writeTargetConfig(t *testing.T, path, apiURL string) {
	t.Helper()
	content := "current_context: target\n" +
		"contexts:\n" +
		"  target:\n" +
		"    api_url: " + apiURL + "\n" +
		"    api_key: " + targetAPIKey + "\n" +
		"    organization_id: org-target\n" +
		"    organization_name: Target Org\n" +
		"  other:\n" +
		"    api_url: " + apiURL + "\n" +
		"    api_key: " + targetAPIKey + "\n" +
		"preferences:\n" +
		"  telemetry_enabled: false\n" +
		"  telemetry_prompted: false\n"
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write target config: %v", err)
	}
}

func loadTarget(t *testing.T, path string) *sdkconfig.Config {
	t.Helper()
	cfg, err := sdkconfig.LoadFrom(path)
	if err != nil {
		t.Fatalf("load target config: %v", err)
	}
	return cfg
}

// resolverModes selects the config file with --config or STACKEYE_CONFIG.
var resolverModes = []string{"flag", "env"}

// prepareRoot resets global CLI state and every flag in rootCmd's tree, and
// selects target by mode. It returns the args to put before the command (the
// --config flag in "flag" mode).
func prepareRoot(t *testing.T, mode, target string) []string {
	t.Helper()
	reset := func() {
		// Flags first: resetting a flag writes its default into the bound
		// variable, and resetGlobalState then sets the rest of the globals.
		resetCommandFlags(t, rootCmd)
		resetGlobalState()
		cliconfig.ResetManager()
		telemetry.ResetClient()
		rootCmd.SetArgs([]string{})
	}
	reset()
	t.Cleanup(reset)

	switch mode {
	case "flag":
		return []string{"--config", target}
	case "env":
		t.Setenv(cliconfig.EnvConfig, target)
		return nil
	default:
		t.Fatalf("unknown mode %q", mode)
		return nil
	}
}

// execRoot runs `stackeye <args>` through rootCmd. It uses Execute, not
// ExecuteContext(t.Context()): cobra keeps the first context it gives a
// subcommand, so a finished test's cancelled context would leak into the next.
func execRoot(t *testing.T, args []string) error {
	t.Helper()
	rootCmd.SetArgs(args)
	return rootCmd.Execute()
}

// runRootWithConfig runs `stackeye <args>` against target, selected by mode.
func runRootWithConfig(t *testing.T, mode, target string, args ...string) error {
	t.Helper()
	prefix := prepareRoot(t, mode, target)
	return execRoot(t, append(prefix, args...))
}

func TestConfigResolver_Login_IgnoresDefaultConfig(t *testing.T) {
	for _, mode := range resolverModes {
		t.Run(mode, func(t *testing.T) {
			target, hits, key := countingTLSServer(t)
			// If login read the decoy, its "acme" context (same API URL, key
			// set) would make --no-input login fail as already logged in.
			d := plantDecoy(t, target.URL)
			path := filepath.Join(t.TempDir(), "login.yaml")

			prefix := prepareRoot(t, mode, path)
			mock := &mockAuthenticator{result: &auth.Result{APIKey: newAPIKey, OrgID: "org-acme", OrgName: "Acme"}}
			defaultAuthenticator = mock
			if err := execRoot(t, append(prefix, "login", "--no-input", "--api-url", target.URL)); err != nil {
				t.Fatalf("login: %v", err)
			}
			if !mock.called {
				t.Fatal("authenticator was not called")
			}

			d.assertUntouched(t)
			if got := hits.Load(); got != 1 {
				t.Fatalf("verify calls to --api-url = %d, want 1", got)
			}
			if got, _ := key.Load().(string); got != newAPIKey {
				t.Fatalf("verify sent key %q, want the new key", got)
			}
			cfg := loadTarget(t, path)
			if cfg.CurrentContext != "acme" {
				t.Fatalf("current_context = %q, want acme (a -2 suffix means the decoy was read)", cfg.CurrentContext)
			}
			if ctx, err := cfg.GetContext("acme"); err != nil || ctx.APIKey != newAPIKey {
				t.Fatalf("acme context = %+v, %v; want the new key", ctx, err)
			}
		})
	}
}

func TestConfigResolver_Logout_IgnoresDefaultConfig(t *testing.T) {
	for _, mode := range resolverModes {
		t.Run(mode, func(t *testing.T) {
			d := plantDecoy(t, "")
			path := filepath.Join(t.TempDir(), "logout.yaml")
			writeTargetConfig(t, path, "http://127.0.0.1:1")

			if err := runRootWithConfig(t, mode, path, "logout"); err != nil {
				t.Fatalf("logout: %v", err)
			}

			d.assertUntouched(t)
			ctx, err := loadTarget(t, path).GetContext("target")
			if err != nil {
				t.Fatalf("target context: %v", err)
			}
			if ctx.APIKey != "" {
				t.Fatalf("target context still has an API key; logout wrote somewhere else")
			}
		})
	}
}

func TestConfigResolver_OrgSwitch_IgnoresDefaultConfig(t *testing.T) {
	for _, mode := range resolverModes {
		t.Run(mode, func(t *testing.T) {
			var orgHits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/user/organizations" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				if got := r.Header.Get("X-API-Key"); got != targetAPIKey {
					t.Errorf("org list sent X-API-Key %q, want the target config's key", got)
				}
				orgHits.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"organizations":[` +
					`{"id":"org-target","name":"Target Org","slug":"target","role":"owner","is_current":true},` +
					`{"id":"org-new","name":"New Org","slug":"new-org","role":"admin"}],"total":2}`))
			}))
			t.Cleanup(srv.Close)

			d := plantDecoy(t, "")
			path := filepath.Join(t.TempDir(), "org.yaml")
			writeTargetConfig(t, path, srv.URL)

			if err := runRootWithConfig(t, mode, path, "org", "switch", "new-org", "-o", "json"); err != nil {
				t.Fatalf("org switch: %v", err)
			}

			d.assertUntouched(t)
			if got := orgHits.Load(); got != 1 {
				t.Fatalf("org list calls = %d, want 1", got)
			}
			ctx, err := loadTarget(t, path).GetContext("target")
			if err != nil {
				t.Fatalf("target context: %v", err)
			}
			if ctx.OrganizationID != "org-new" || ctx.OrganizationName != "New Org" {
				t.Fatalf("target context org = %q/%q, want org-new/New Org", ctx.OrganizationID, ctx.OrganizationName)
			}
		})
	}
}

func TestConfigResolver_TelemetryEnableDisable_IgnoresDefaultConfig(t *testing.T) {
	for _, mode := range resolverModes {
		for _, tc := range []struct {
			cmd         string
			wantEnabled bool
		}{
			{"enable", true},
			{"disable", false},
		} {
			t.Run(mode+"/"+tc.cmd, func(t *testing.T) {
				d := plantDecoy(t, "")
				path := filepath.Join(t.TempDir(), "telemetry.yaml")
				writeTargetConfig(t, path, "http://127.0.0.1:1")

				if err := runRootWithConfig(t, mode, path, "telemetry", tc.cmd); err != nil {
					t.Fatalf("telemetry %s: %v", tc.cmd, err)
				}

				d.assertUntouched(t)
				prefs := loadTarget(t, path).Preferences
				if prefs == nil {
					t.Fatal("target config has no preferences after telemetry " + tc.cmd)
				}
				if prefs.TelemetryEnabled != tc.wantEnabled || !prefs.TelemetryPrompted {
					t.Fatalf("target telemetry enabled=%v prompted=%v, want %v/true",
						prefs.TelemetryEnabled, prefs.TelemetryPrompted, tc.wantEnabled)
				}
			})
		}
	}
}

func TestConfigResolver_TelemetryStatus_IgnoresDefaultConfig(t *testing.T) {
	for _, mode := range resolverModes {
		t.Run(mode, func(t *testing.T) {
			// The decoy enables telemetry; the target disables it.
			d := plantDecoy(t, "")
			path := filepath.Join(t.TempDir(), "telemetry.yaml")
			writeTargetConfig(t, path, "http://127.0.0.1:1")

			if err := runRootWithConfig(t, mode, path, "telemetry", "status"); err != nil {
				t.Fatalf("telemetry status: %v", err)
			}

			d.assertUntouched(t)
			if telemetry.GetClient().IsEnabled() {
				t.Fatal("telemetry client is enabled: it read the decoy default config")
			}
			cfg, err := cliconfig.Load()
			if err != nil {
				t.Fatalf("cliconfig.Load: %v", err)
			}
			if cfg.Preferences != nil && cfg.Preferences.TelemetryEnabled {
				t.Fatal("cliconfig.Load returned the decoy's telemetry preference")
			}
		})
	}
}

func TestConfigResolver_SetupStatus_IgnoresDefaultConfig(t *testing.T) {
	for _, mode := range resolverModes {
		t.Run(mode, func(t *testing.T) {
			target, hits, key := countingServer(t)
			d := plantDecoy(t, "")
			path := filepath.Join(t.TempDir(), "setup.yaml")
			writeTargetConfig(t, path, target.URL)

			if err := runRootWithConfig(t, mode, path, "setup", "--no-input"); err != nil {
				t.Fatalf("setup --no-input: %v", err)
			}

			d.assertUntouched(t)
			if got := hits.Load(); got != 1 {
				t.Fatalf("verify calls to the target API = %d, want 1", got)
			}
			if got, _ := key.Load().(string); got != targetAPIKey {
				t.Fatalf("verify sent key %q, want the target config's key", got)
			}
		})
	}
}

func TestConfigResolver_SetupWithAPIKey_IgnoresDefaultConfig(t *testing.T) {
	for _, mode := range resolverModes {
		t.Run(mode, func(t *testing.T) {
			target, hits, _ := countingTLSServer(t)
			d := plantDecoy(t, "")
			path := filepath.Join(t.TempDir(), "setup.yaml")

			if err := runRootWithConfig(t, mode, path,
				"setup", "--no-input", "--api-key", newAPIKey, "--api-url", target.URL); err != nil {
				t.Fatalf("setup --no-input --api-key: %v", err)
			}

			d.assertUntouched(t)
			if got := hits.Load(); got != 1 {
				t.Fatalf("verify calls = %d, want 1", got)
			}
			cfg := loadTarget(t, path)
			ctx, err := cfg.GetCurrentContext()
			if err != nil {
				t.Fatalf("target current context: %v", err)
			}
			if ctx.APIKey != newAPIKey {
				t.Fatalf("target context key = %q, want the new key", ctx.APIKey)
			}
			if _, err := cfg.GetContext("decoy"); err == nil {
				t.Fatal("target config contains the decoy context: setup read the default config")
			}
		})
	}
}

func TestConfigResolver_ConfigSetKey_IgnoresDefaultConfig(t *testing.T) {
	for _, mode := range resolverModes {
		t.Run(mode, func(t *testing.T) {
			d := plantDecoy(t, "")
			path := filepath.Join(t.TempDir(), "setkey.yaml")
			writeTargetConfig(t, path, "http://127.0.0.1:1")

			if err := runRootWithConfig(t, mode, path, "config", "set-key", newAPIKey); err != nil {
				t.Fatalf("config set-key: %v", err)
			}

			d.assertUntouched(t)
			ctx, err := loadTarget(t, path).GetContext("target")
			if err != nil {
				t.Fatalf("target context: %v", err)
			}
			if ctx.APIKey != newAPIKey {
				t.Fatalf("target key = %q, want the new key", ctx.APIKey)
			}
		})
	}
}

func TestConfigResolver_ContextUse_IgnoresDefaultConfig(t *testing.T) {
	for _, mode := range resolverModes {
		t.Run(mode, func(t *testing.T) {
			d := plantDecoy(t, "")
			path := filepath.Join(t.TempDir(), "ctx.yaml")
			writeTargetConfig(t, path, "http://127.0.0.1:1")

			if err := runRootWithConfig(t, mode, path, "context", "use", "other"); err != nil {
				t.Fatalf("context use: %v", err)
			}

			d.assertUntouched(t)
			if got := loadTarget(t, path).CurrentContext; got != "other" {
				t.Fatalf("target current_context = %q, want other", got)
			}
		})
	}
}

func TestConfigResolver_ContextDelete_IgnoresDefaultConfig(t *testing.T) {
	for _, mode := range resolverModes {
		t.Run(mode, func(t *testing.T) {
			d := plantDecoy(t, "")
			path := filepath.Join(t.TempDir(), "ctx.yaml")
			writeTargetConfig(t, path, "http://127.0.0.1:1")

			if err := runRootWithConfig(t, mode, path, "context", "delete", "other"); err != nil {
				t.Fatalf("context delete: %v", err)
			}

			d.assertUntouched(t)
			if _, err := loadTarget(t, path).GetContext("other"); err == nil {
				t.Fatal("context \"other\" is still in the target file; delete wrote somewhere else")
			}
		})
	}
}

// --config wins over STACKEYE_CONFIG, and both win over the default path.
func TestConfigResolver_FlagBeatsEnv(t *testing.T) {
	d := plantDecoy(t, "")
	envPath := filepath.Join(t.TempDir(), "env.yaml")
	flagPath := filepath.Join(t.TempDir(), "flag.yaml")
	writeTargetConfig(t, envPath, "http://127.0.0.1:1")
	envBefore, err := os.ReadFile(envPath)
	if err != nil {
		t.Fatal(err)
	}
	writeTargetConfig(t, flagPath, "http://127.0.0.1:1")

	t.Setenv(cliconfig.EnvConfig, envPath)
	if err := runRootWithConfig(t, "flag", flagPath, "logout"); err != nil {
		t.Fatalf("logout: %v", err)
	}

	d.assertUntouched(t)
	if after, _ := os.ReadFile(envPath); !bytes.Equal(after, envBefore) {
		t.Fatal("STACKEYE_CONFIG file was written although --config was given")
	}
	ctx, err := loadTarget(t, flagPath).GetContext("target")
	if err != nil || ctx.APIKey != "" {
		t.Fatalf("--config file was not logged out: %+v, %v", ctx, err)
	}
}
