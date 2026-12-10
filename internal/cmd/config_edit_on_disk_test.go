package cmd

// stackeye-6975: commands that edit the config file (context use, context
// delete, org switch) must save the file as it is on disk. Root merges
// --output, --debug, --timeout, --no-color and --context into the config it
// keeps for the run; saving that config wrote those one-run overrides to disk,
// so `stackeye -o json context use x` left output_format: json behind for
// good. org switch must also save to the context whose API key listed the
// organizations. Every test runs through rootCmd against loopback servers.

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	cliconfig "github.com/StackEye-IO/stackeye-cli/internal/config"
)

const otherAPIKey = "se_" + "3333333333333333333333333333333333333333333333333333333333333333"

// writeEditConfig writes a config with explicit preferences and two contexts,
// "target" (current) and "other", each with its own API key.
func writeEditConfig(t *testing.T, apiURL string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := "current_context: target\n" +
		"contexts:\n" +
		"  target:\n" +
		"    api_url: " + apiURL + "\n" +
		"    api_key: " + targetAPIKey + "\n" +
		"    organization_id: org-target\n" +
		"    organization_name: Target Org\n" +
		"  other:\n" +
		"    api_url: " + apiURL + "\n" +
		"    api_key: " + otherAPIKey + "\n" +
		"    organization_id: org-other\n" +
		"    organization_name: Other Org\n" +
		"preferences:\n" +
		"  output_format: table\n" +
		"  color: auto\n" +
		"  default_timeout: 30\n" +
		"  telemetry_prompted: true\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// overrideFlags are root flags whose values root merges into the in-memory
// config. None of them may reach the file.
var overrideFlags = []string{"-o", "json", "--debug", "--timeout", "99", "--no-color"}

// orgServer answers the organization list for org switch and records the API
// key it was called with.
func orgServer(t *testing.T) (*httptest.Server, *atomic.Value) {
	t.Helper()
	var key atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/user/organizations" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		key.Store(r.Header.Get("X-API-Key"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"organizations":[` +
			`{"id":"org-target","name":"Target Org","slug":"target","role":"owner"},` +
			`{"id":"org-new","name":"New Org","slug":"new-org","role":"admin"}],"total":2}`))
	}))
	t.Cleanup(srv.Close)
	return srv, &key
}

func TestConfigEdit_FlagOverridesAreNotSaved(t *testing.T) {
	srv, _ := orgServer(t)
	for _, tc := range []struct {
		name  string
		args  []string
		check func(t *testing.T, path string)
	}{
		{
			name: "context use",
			args: []string{"context", "use", "other"},
			check: func(t *testing.T, path string) {
				if got := loadTarget(t, path).CurrentContext; got != "other" {
					t.Fatalf("current_context = %q, want other", got)
				}
			},
		},
		{
			name: "context delete",
			args: []string{"context", "delete", "other"},
			check: func(t *testing.T, path string) {
				if _, err := loadTarget(t, path).GetContext("other"); err == nil {
					t.Fatal("context \"other\" was not deleted")
				}
			},
		},
		{
			// A guard only: org switch already edited the on-disk file
			// before stackeye-6975, so this case passes on the old code too.
			name: "org switch",
			args: []string{"org", "switch", "new-org"},
			check: func(t *testing.T, path string) {
				ctx, err := loadTarget(t, path).GetContext("target")
				if err != nil || ctx.OrganizationID != "org-new" {
					t.Fatalf("target context = %+v, %v; want organization org-new", ctx, err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeEditConfig(t, srv.URL)
			before := loadTarget(t, path).Preferences

			args := append(append([]string{}, overrideFlags...), tc.args...)
			if err := runRootWithConfig(t, "flag", path, args...); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}

			tc.check(t, path)
			if after := loadTarget(t, path).Preferences; !reflect.DeepEqual(after, before) {
				t.Fatalf("preferences changed on disk:\n got  %+v\n want %+v", after, before)
			}
		})
	}
}

// `--context other context use other` switches the file to "other". It used
// to compare against the --context override and report "Already using"
// without saving.
func TestConfigEdit_ContextUseIgnoresContextFlag(t *testing.T) {
	path := writeEditConfig(t, "http://127.0.0.1:1")

	if err := runRootWithConfig(t, "flag", path, "--context", "other", "context", "use", "other"); err != nil {
		t.Fatalf("context use: %v", err)
	}

	if got := loadTarget(t, path).CurrentContext; got != "other" {
		t.Fatalf("current_context = %q, want other", got)
	}
}

// `--context other context delete other` deletes "other" and keeps the file's
// current_context. It used to save the --context override as the current
// context and then clear it, leaving the file with no current context.
func TestConfigEdit_ContextDeleteIgnoresContextFlag(t *testing.T) {
	path := writeEditConfig(t, "http://127.0.0.1:1")

	if err := runRootWithConfig(t, "flag", path, "--context", "other", "context", "delete", "other"); err != nil {
		t.Fatalf("context delete: %v", err)
	}

	cfg := loadTarget(t, path)
	if _, err := cfg.GetContext("other"); err == nil {
		t.Fatal("context \"other\" was not deleted")
	}
	if cfg.CurrentContext != "target" {
		t.Fatalf("current_context = %q, want target", cfg.CurrentContext)
	}
}

// org switch lists organizations with the resolved context's key and must
// save the switch to that same context, whichever way it was selected.
func TestOrgSwitch_SavesToTheContextThatListedOrgs(t *testing.T) {
	for _, tc := range []struct {
		name      string
		args      []string
		env       string // STACKEYE_CONTEXT
		wantCtx   string
		wantKey   string
		untouched string
	}{
		// STACKEYE_CONTEXT selects "other" for root and the API client
		// alike (stackeye-6984; root used to ignore it).
		{"env", []string{"org", "switch", "new-org"}, "other", "other", otherAPIKey, "target"},
		// --context selects "other". The switch used to land in "target".
		{"flag", []string{"--context", "other", "org", "switch", "new-org"}, "", "other", otherAPIKey, "target"},
		// --context wins over STACKEYE_CONTEXT.
		{"flag beats env", []string{"--context", "target", "org", "switch", "new-org"}, "other", "target", targetAPIKey, "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv, key := orgServer(t)
			path := writeEditConfig(t, srv.URL)
			untouchedBefore, err := loadTarget(t, path).GetContext(tc.untouched)
			if err != nil {
				t.Fatal(err)
			}

			prefix := prepareRoot(t, "flag", path)
			if tc.env != "" {
				t.Setenv(cliconfig.EnvContext, tc.env)
			}
			if err := execRoot(t, append(prefix, tc.args...)); err != nil {
				t.Fatalf("org switch: %v", err)
			}

			if got, _ := key.Load().(string); got != tc.wantKey {
				t.Fatalf("org list sent key %q, want the %s context's key", got, tc.wantCtx)
			}
			cfg := loadTarget(t, path)
			switched, err := cfg.GetContext(tc.wantCtx)
			if err != nil || switched.OrganizationID != "org-new" || switched.OrganizationName != "New Org" {
				t.Fatalf("%s context = %+v, %v; want organization org-new/New Org", tc.wantCtx, switched, err)
			}
			if got, err := cfg.GetContext(tc.untouched); err != nil || !reflect.DeepEqual(got, untouchedBefore) {
				t.Fatalf("%s context changed: got %+v (%v), want %+v", tc.untouched, got, err, untouchedBefore)
			}
		})
	}
}
