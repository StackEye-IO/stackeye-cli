package cmd

// stackeye-6984: every command resolves "the current context" the same way:
// --context, then STACKEYE_CONTEXT, then the file's current_context. Before
// this, root ignored STACKEYE_CONTEXT while telemetry, completion and
// `probe deps tree` applied it, telemetry enable/disable saved it to disk as
// current_context, and logout ignored --context. An override selects the
// context for one run and must never be written to the file. Every test runs
// through rootCmd (or the command's own entry point) against loopback only.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/spf13/cobra"

	cliconfig "github.com/StackEye-IO/stackeye-cli/internal/config"
)

// overrideCase selects a context with --context, STACKEYE_CONTEXT, both, or
// neither, and names the context the run must use.
type overrideCase struct {
	name string
	flag string // --context value, "" for none
	env  string // STACKEYE_CONTEXT value, "" for none
	want string // context the command must act on
}

var overrideCases = []overrideCase{
	{name: "none", want: "target"},
	{name: "flag", flag: "other", want: "other"},
	{name: "env", env: "other", want: "other"},
	{name: "flag beats env", flag: "target", env: "other", want: "target"},
}

// unaffected returns the context of writeEditConfig's two that the run must
// leave alone.
func unaffected(want string) string {
	if want == "target" {
		return "other"
	}
	return "target"
}

// runWithOverride runs `stackeye [--context X] <args>` against path with
// STACKEYE_CONTEXT set as tc says.
func runWithOverride(t *testing.T, tc overrideCase, path string, args ...string) error {
	t.Helper()
	prefix := prepareRoot(t, "flag", path)
	if tc.env != "" {
		t.Setenv(cliconfig.EnvContext, tc.env)
	}
	if tc.flag != "" {
		prefix = append(prefix, "--context", tc.flag)
	}
	return execRoot(t, append(prefix, args...))
}

// assertFileCurrentContext fails unless the file's current_context is want:
// an override must never be saved.
func assertFileCurrentContext(t *testing.T, path, want string) {
	t.Helper()
	if got := loadTarget(t, path).CurrentContext; got != want {
		t.Fatalf("file current_context = %q, want %q (a context override was saved to disk)", got, want)
	}
}

// Root used to ignore STACKEYE_CONTEXT, so `stackeye env` documented an
// override that only some commands applied.
func TestContextResolution_RootAppliesPrecedence(t *testing.T) {
	for _, tc := range overrideCases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeEditConfig(t, "http://127.0.0.1:1")

			if err := runWithOverride(t, tc, path, "context", "current"); err != nil {
				t.Fatalf("context current: %v", err)
			}

			cfg := GetConfig()
			if cfg == nil {
				t.Fatal("root did not load a config")
			}
			if cfg.CurrentContext != tc.want {
				t.Fatalf("root resolved context %q, want %q", cfg.CurrentContext, tc.want)
			}
			assertFileCurrentContext(t, path, "target")
		})
	}
}

// An unknown STACKEYE_CONTEXT is an error, as an unknown --context is, and
// the error says where the name came from.
func TestContextResolution_UnknownOverrideFails(t *testing.T) {
	for _, tc := range []struct {
		name    string
		oc      overrideCase
		wantMsg string
	}{
		{"flag", overrideCase{flag: "missing"}, `context "missing" not found in configuration`},
		{"env", overrideCase{env: "missing"}, `context "missing" (from STACKEYE_CONTEXT) not found in configuration; unset STACKEYE_CONTEXT to use the config's current context`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeEditConfig(t, "http://127.0.0.1:1")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			err = runWithOverride(t, tc.oc, path, "context", "current")
			if err == nil {
				t.Fatal("context current succeeded with an unknown context override")
			}
			if err.Error() != tc.wantMsg {
				t.Fatalf("error = %q, want %q", err, tc.wantMsg)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Fatal("config file changed")
			}
		})
	}
}

// telemetry enable/disable used config.Load/Save: config.Load applied
// STACKEYE_CONTEXT, so `STACKEYE_CONTEXT=other stackeye telemetry enable`
// wrote current_context: other to disk.
func TestTelemetryEnableDisable_DoNotSaveContextOverride(t *testing.T) {
	for _, sub := range []struct {
		cmd         string
		wantEnabled bool
	}{
		{"enable", true},
		{"disable", false},
	} {
		for _, tc := range overrideCases {
			t.Run(sub.cmd+"/"+tc.name, func(t *testing.T) {
				path := writeEditConfig(t, "http://127.0.0.1:1")
				contextsBefore := loadTarget(t, path).Contexts

				if err := runWithOverride(t, tc, path, "telemetry", sub.cmd); err != nil {
					t.Fatalf("telemetry %s: %v", sub.cmd, err)
				}

				cfg := loadTarget(t, path)
				if cfg.CurrentContext != "target" {
					t.Fatalf("file current_context = %q, want target (the context override was saved)", cfg.CurrentContext)
				}
				if !reflect.DeepEqual(cfg.Contexts, contextsBefore) {
					t.Fatalf("contexts changed on disk:\n got  %+v\n want %+v", cfg.Contexts, contextsBefore)
				}
				if cfg.Preferences == nil || cfg.Preferences.TelemetryEnabled != sub.wantEnabled || !cfg.Preferences.TelemetryPrompted {
					t.Fatalf("preferences = %+v, want telemetry_enabled=%v telemetry_prompted=true", cfg.Preferences, sub.wantEnabled)
				}
			})
		}
	}
}

// logout skips root's config loading and used the file's current_context
// whatever --context said, so `stackeye --context other logout` logged out
// of "target".
func TestLogout_HonoursContextOverride(t *testing.T) {
	for _, tc := range overrideCases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeEditConfig(t, "http://127.0.0.1:1")
			keep := unaffected(tc.want)
			keptBefore, err := loadTarget(t, path).GetContext(keep)
			if err != nil {
				t.Fatal(err)
			}

			if err := runWithOverride(t, tc, path, "logout"); err != nil {
				t.Fatalf("logout: %v", err)
			}

			cfg := loadTarget(t, path)
			if ctx, err := cfg.GetContext(tc.want); err != nil || ctx.APIKey != "" {
				t.Fatalf("context %q = %+v, %v; want its API key cleared", tc.want, ctx, err)
			}
			if got, err := cfg.GetContext(keep); err != nil || !reflect.DeepEqual(got, keptBefore) {
				t.Fatalf("context %q changed: got %+v (%v), want %+v", keep, got, err, keptBefore)
			}
			assertFileCurrentContext(t, path, "target")
		})
	}
}

// An unknown --context or STACKEYE_CONTEXT fails logout instead of logging
// out of the file's current context.
func TestLogout_UnknownContextOverrideFails(t *testing.T) {
	for _, tc := range []overrideCase{
		{name: "flag", flag: "missing"},
		{name: "env", env: "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeEditConfig(t, "http://127.0.0.1:1")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}

			err = runWithOverride(t, tc, path, "logout")
			if err == nil || !strings.Contains(err.Error(), `context "missing"`) {
				t.Fatalf("logout error = %v, want context \"missing\" not found", err)
			}
			if after, _ := os.ReadFile(path); string(after) != string(before) {
				t.Fatalf("config file changed:\n%s", after)
			}
		})
	}
}

// `config set-key` without its own --context set the key on the file's
// current context even when STACKEYE_CONTEXT selected another one.
func TestConfigSetKey_HonoursEnvContext(t *testing.T) {
	for _, tc := range []overrideCase{
		{name: "none", want: "target"},
		{name: "env", env: "other", want: "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeEditConfig(t, "http://127.0.0.1:1")
			keep := unaffected(tc.want)
			keptBefore, err := loadTarget(t, path).GetContext(keep)
			if err != nil {
				t.Fatal(err)
			}

			if err := runWithOverride(t, tc, path, "config", "set-key", newAPIKey); err != nil {
				t.Fatalf("config set-key: %v", err)
			}

			cfg := loadTarget(t, path)
			if ctx, err := cfg.GetContext(tc.want); err != nil || ctx.APIKey != newAPIKey {
				t.Fatalf("context %q = %+v, %v; want the new key", tc.want, ctx, err)
			}
			if got, err := cfg.GetContext(keep); err != nil || !reflect.DeepEqual(got, keptBefore) {
				t.Fatalf("context %q changed: got %+v (%v), want %+v", keep, got, err, keptBefore)
			}
			assertFileCurrentContext(t, path, "target")
		})
	}
}

// set-key's local --context shadows root's, so root saw only
// STACKEYE_CONTEXT and rejected the run when it named an unknown context,
// even though set-key's own --context named a valid one, and set-key could
// never create the context STACKEYE_CONTEXT names (review of stackeye-6984).
func TestConfigSetKey_LocalContextFlagAndNewEnvContext(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  string
		args []string
		want string
	}{
		{"local flag beats stale env", "stale", []string{"config", "set-key", "--context", "other", newAPIKey}, "other"},
		{"env names a new context", "fresh", []string{"config", "set-key", newAPIKey}, "fresh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeEditConfig(t, "http://127.0.0.1:1")
			targetBefore, err := loadTarget(t, path).GetContext("target")
			if err != nil {
				t.Fatal(err)
			}

			if err := runWithOverride(t, overrideCase{env: tc.env}, path, tc.args...); err != nil {
				t.Fatalf("config set-key: %v", err)
			}

			cfg := loadTarget(t, path)
			if ctx, err := cfg.GetContext(tc.want); err != nil || ctx.APIKey != newAPIKey {
				t.Fatalf("context %q = %+v, %v; want the new key", tc.want, ctx, err)
			}
			if got, err := cfg.GetContext("target"); err != nil || !reflect.DeepEqual(got, targetBefore) {
				t.Fatalf("target context changed: got %+v (%v), want %+v", got, err, targetBefore)
			}
			assertFileCurrentContext(t, path, "target")
		})
	}
}

// An unknown override fails `setup --no-input` status, as it fails root and
// logout, instead of reporting "Not authenticated" (review of stackeye-6984).
func TestSetupStatus_UnknownContextOverrideFails(t *testing.T) {
	for _, tc := range []overrideCase{
		{name: "flag", flag: "missing"},
		{name: "env", env: "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, hits, _ := countingServer(t)
			path := writeEditConfig(t, srv.URL)

			err := runWithOverride(t, tc, path, "setup", "--no-input")
			if err == nil || !strings.Contains(err.Error(), `context "missing"`) {
				t.Fatalf("setup --no-input error = %v, want context \"missing\" not found", err)
			}
			if got := hits.Load(); got != 0 {
				t.Fatalf("verify calls = %d, want 0", got)
			}
		})
	}
}

// `setup --no-input` skips root's config loading; its status check verified
// the file's current context whatever --context or STACKEYE_CONTEXT said.
func TestSetupStatus_HonoursContextOverride(t *testing.T) {
	for _, tc := range overrideCases {
		t.Run(tc.name, func(t *testing.T) {
			srv, hits, key := countingServer(t)
			path := writeEditConfig(t, srv.URL)

			if err := runWithOverride(t, tc, path, "setup", "--no-input"); err != nil {
				t.Fatalf("setup --no-input: %v", err)
			}

			wantKey := targetAPIKey
			if tc.want == "other" {
				wantKey = otherAPIKey
			}
			if got := hits.Load(); got != 1 {
				t.Fatalf("verify calls = %d, want 1", got)
			}
			if got, _ := key.Load().(string); got != wantKey {
				t.Fatalf("verify sent the key of the wrong context; want the %q context's key", tc.want)
			}
			assertFileCurrentContext(t, path, "target")
		})
	}
}

// `probe deps tree` authenticated with root's context but read the
// organization from config.Load, which ignored --context: with
// `--context other` it asked for target's organization with other's key.
func TestProbeDepsTree_UsesResolvedContextOrganization(t *testing.T) {
	const (
		targetOrg = "11111111-1111-4111-8111-111111111111"
		otherOrg  = "22222222-2222-4222-8222-222222222222"
	)
	for _, tc := range overrideCases {
		t.Run(tc.name, func(t *testing.T) {
			var gotPath, gotKey atomic.Value
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/v1/cli-auth/verify" {
					org := targetOrg
					if r.Header.Get("X-API-Key") == otherAPIKey {
						org = otherOrg
					}
					_, _ = w.Write([]byte(`{"valid":true,"auth_type":"api_key","organization_id":"` + org + `"}`))
					return
				}
				gotPath.Store(r.URL.Path)
				gotKey.Store(r.Header.Get("X-API-Key"))
				_, _ = w.Write([]byte(`{"nodes":[],"edges":[],"root_probes":[],"orphan_probes":[]}`))
			}))
			t.Cleanup(srv.Close)

			path := filepath.Join(t.TempDir(), "config.yaml")
			content := "current_context: target\n" +
				"contexts:\n" +
				"  target:\n" +
				"    api_url: " + srv.URL + "\n" +
				"    api_key: " + targetAPIKey + "\n" +
				"    organization_id: " + targetOrg + "\n" +
				"  other:\n" +
				"    api_url: " + srv.URL + "\n" +
				"    api_key: " + otherAPIKey + "\n" +
				"    organization_id: " + otherOrg + "\n"
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}

			if err := runWithOverride(t, tc, path, "probe", "deps", "tree", "-o", "json"); err != nil {
				t.Fatalf("probe deps tree: %v", err)
			}

			wantOrg, wantKey := targetOrg, targetAPIKey
			if tc.want == "other" {
				wantOrg, wantKey = otherOrg, otherAPIKey
			}
			if got, _ := gotPath.Load().(string); got != "/v1/organizations/"+wantOrg+"/dependency-tree" {
				t.Fatalf("requested %q, want the %q context's organization %s", got, tc.want, wantOrg)
			}
			if got, _ := gotKey.Load().(string); got != wantKey {
				t.Fatalf("sent the key of the wrong context; want the %q context's key", tc.want)
			}
		})
	}
}

// Completion marks the context the run would use as [current], and an
// unknown STACKEYE_CONTEXT no longer hides every context (config.Load
// failed on it, so completion offered nothing).
func TestContextCompletion_FollowsContextOverride(t *testing.T) {
	for _, tc := range []struct {
		name        string
		flag, env   string
		wantCurrent string // "" when no listed context is current
	}{
		{name: "none", wantCurrent: "target"},
		{name: "flag", flag: "other", wantCurrent: "other"},
		{name: "env", env: "other", wantCurrent: "other"},
		{name: "flag beats env", flag: "target", env: "other", wantCurrent: "target"},
		{name: "unknown env", env: "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeEditConfig(t, "http://127.0.0.1:1")
			resetGlobalState()
			cliconfig.ResetManager()
			t.Cleanup(func() {
				resetGlobalState()
				cliconfig.ResetManager()
			})
			t.Setenv(cliconfig.EnvConfig, path)
			if tc.env != "" {
				t.Setenv(cliconfig.EnvContext, tc.env)
			}
			contextOverride = tc.flag

			completions, _ := ContextCompletion()(&cobra.Command{Use: "test"}, nil, "")

			if len(completions) != 2 {
				t.Fatalf("completions = %v, want both contexts", completions)
			}
			for _, c := range completions {
				name, desc, _ := strings.Cut(c, "\t")
				isCurrent := strings.Contains(desc, "[current]")
				if isCurrent != (name == tc.wantCurrent) {
					t.Fatalf("completion %q: [current] = %v, want it only on %q", c, isCurrent, tc.wantCurrent)
				}
			}
		})
	}
}
