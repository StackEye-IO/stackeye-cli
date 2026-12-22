package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/StackEye-IO/stackeye-cli/test/e2e/testutil"
	"github.com/StackEye-IO/stackeye-go-sdk/config"
	"gopkg.in/yaml.v3"
)

// Each invocation has a new flag set, API client and config globals.
// It re-runs the test binary as a child. The only endpoint is a loopback server.
func TestWhoami_OutputFormats(t *testing.T) {
	if os.Getenv("WHOAMI_CHILD") == "1" {
		if os.Getenv("WHOAMI_ARGS") == "direct-nil" {
			loadedConfig = nil
			if runWhoami() != nil {
				os.Exit(2)
			}
			os.Exit(0)
		}
		// TestMain replaces STACKEYE_CONFIG, so name the fixture explicitly.
		rootCmd.SetArgs(append([]string{"--config", os.Getenv("WHOAMI_CONFIG")}, strings.Fields(os.Getenv("WHOAMI_ARGS"))...))
		if err := rootCmd.Execute(); err != nil {
			fmt.Fprint(os.Stderr, err)
			os.Exit(2)
		}
		os.Exit(0)
	}
	key := "se_" + strings.Repeat("c", 64)
	for _, c := range []struct{ name, args, pref, want, state string }{
		{"nil", "direct-nil", "", "text", "nil"},
		{"missing", "whoami --output json", "", "json", "missing"},
		{"false_json", "whoami -o json", "", "json", "false"},
		{"false_yaml", "whoami -o yaml", "", "yaml", "false"},
		{"false_text", "whoami", "", "text", "false"},
		{"userinfo_json", "whoami --output json", "", "error", "userinfo"},
		{"userinfo_yaml", "whoami --output yaml", "", "error", "userinfo"},
		{"userinfo_table", "whoami --output table", "", "error", "userinfo"},
		{"query_json", "whoami --output json", "", "error", "query"},
		{"query_yaml", "whoami --output yaml", "", "error", "query"},
		{"query_table", "whoami --output table", "", "error", "query"},
		{"fragment_json", "whoami --output json", "", "error", "fragment"},
		{"fragment_yaml", "whoami --output yaml", "", "error", "fragment"},
		{"fragment_table", "whoami --output table", "", "error", "fragment"},
		{"emptyquery_json", "whoami --output json", "", "error", "emptyquery"},
		{"emptyquery_yaml", "whoami --output yaml", "", "error", "emptyquery"},
		{"emptyquery_table", "whoami --output table", "", "error", "emptyquery"},
		{"default", "whoami", "", "text", "ok"},
		{"table", "whoami --output table", "json", "text", "ok"},
		{"wide", "whoami -o wide", "yaml", "text", "ok"},
		{"json", "whoami --output json", "", "json", "ok"},
		{"yaml", "whoami --output yaml", "", "yaml", "ok"},
		{"short", "-o json whoami", "yaml", "json", "ok"},
		{"configured", "whoami", "json", "json", "ok"},
		{"configured_yaml", "whoami", "yaml", "yaml", "ok"},
		{"flag_override", "whoami --output yaml", "json", "yaml", "ok"},
		{"service", "whoami --output json", "", "json", "service"},
		{"service_yaml", "whoami -o yaml", "", "yaml", "service"},
		{"signed_out", "whoami", "", "text", "empty"},
		{"signed_out_json", "whoami -o json", "", "json", "empty"},
		{"signed_out_yaml", "whoami -o yaml", "", "yaml", "empty"},
		{"no_key", "whoami --output json", "", "json", "nokey"},
		{"no_key_text", "whoami", "", "text", "nokey"},
		{"invalid", "whoami --output bad", "", "error", "badflag"},
		{"unauthorized", "whoami --output json", "", "error", "401"},
		{"malformed", "whoami --output yaml", "", "error", "badbody"},
		{"redirect", "whoami --output json", "", "error", "302"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var calls atomic.Int32
			var invalid atomic.Bool
			profile := map[string]any{"valid": c.state != "false", "organization_id": "00000000-0000-4000-8000-000000000033", "organization_name": "Synthetic : 組", "auth_type": "api_key", "is_platform_admin": c.state != "service"}
			if c.state != "service" {
				profile["user_email"] = "nobody@example.invalid"
				profile["user_name"] = "Synthetic \"Test\""
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) != 1 || r.Method != "GET" || r.URL.RequestURI() != "/v1/cli-auth/verify" || r.Header.Get("X-API-Key") != key || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					invalid.Store(true)
					w.WriteHeader(400)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch c.state {
				case "401":
					w.WriteHeader(401)
					fmt.Fprint(w, key+" forbidden nobody@example.invalid")
					return
				case "badbody":
					fmt.Fprint(w, "malformed "+key)
					return
				case "302":
					w.Header().Set("Location", "/forbidden")
					w.WriteHeader(302)
					return
				}
				data := map[string]any{"private_marker": key}
				for k, v := range profile {
					data[k] = v
				}
				_ = json.NewEncoder(w).Encode(data)
			}))
			defer server.Close()
			dir := t.TempDir()
			cfg := config.NewConfig()
			if cfg.Preferences == nil {
				cfg.Preferences = config.NewPreferences()
			}
			if c.pref != "" {
				cfg.Preferences.OutputFormat = config.OutputFormat(c.pref)
			}
			if c.state != "empty" {
				cred := key
				if c.state == "nokey" {
					cred = ""
				}
				endpoint := server.URL
				switch c.state {
				case "userinfo":
					endpoint = strings.Replace(endpoint, "://", "://fixture:private_marker@", 1)
				case "query":
					endpoint += "?secret=private_marker"
				case "fragment":
					endpoint += "#private_marker"
				case "emptyquery":
					endpoint += "?"
				}
				cfg.SetContext("isolated", &config.Context{APIKey: cred, APIURL: endpoint})
				cfg.CurrentContext = "isolated"
			}
			p := filepath.Join(dir, "config.yaml")
			if err := cfg.SaveTo(p); err != nil {
				t.Fatal("fixture configuration rejected")
			}
			if c.state == "missing" {
				p = filepath.Join(dir, "absent.yaml")
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestWhoami_OutputFormats$")
			cmd.Env = []string{"WHOAMI_CHILD=1", "WHOAMI_ARGS=" + c.args, "HOME=" + dir, "XDG_CONFIG_HOME=" + dir, "WHOAMI_CONFIG=" + p, "NO_COLOR=1", "GOTELEMETRY=off", "GOCOVERDIR=" + dir}
			var out, errs bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &errs
			err := cmd.Run()
			if bytes.Contains(out.Bytes(), []byte(key)) || bytes.Contains(errs.Bytes(), []byte(key)) || strings.Contains(out.String()+errs.String(), "private_marker") || strings.Contains(errs.String(), "nobody@") || strings.Contains(errs.String(), "Synthetic") {
				t.Fatal("sensitive output detected")
			}
			wantCalls := int32(1)
			if c.state == "empty" || c.state == "nokey" || c.state == "badflag" || c.state == "nil" || c.state == "missing" || c.want == "error" && c.state != "401" && c.state != "badbody" && c.state != "302" {
				wantCalls = 0
			}
			if invalid.Load() || calls.Load() != wantCalls {
				t.Fatal("unexpected transport")
			}
			if c.want == "error" {
				if err == nil || out.Len() != 0 || errs.Len() == 0 {
					t.Fatal("failure changed")
				}
				return
			}
			if err != nil || errs.Len() != 0 {
				t.Fatal("unexpected exit or diagnostic")
			}
			if c.want == "text" {
				want := "\nUser:         nobody@example.invalid\nName:         Synthetic \"Test\"\nRole:         Platform Admin\n\nContext:      isolated\nOrganization: Synthetic : 組 (00000000-0000-4000-8000-000000000033)\nAPI URL:      " + server.URL + "\nAuth Type:    api_key\n\n"
				if c.state == "empty" {
					want = "Not logged in.\nNo context configured. Run 'stackeye login' to authenticate.\n"
				}
				if c.state == "nokey" {
					want = "Not logged in.\nNo credentials for context 'isolated'. Run 'stackeye login' to authenticate.\n"
				}
				if c.state == "nil" {
					want = "Not logged in.\nRun 'stackeye login' to authenticate.\n"
				}
				if c.state == "false" {
					want = "Not logged in.\nRun 'stackeye login' to authenticate.\n"
				}
				if out.String() != want {
					t.Fatal("text contract mismatch")
				}
				return
			}
			want := map[string]any{"valid": false}
			if wantCalls == 1 && c.state != "false" {
				want = map[string]any{"context": "isolated", "api_url": server.URL}
				for k, v := range profile {
					want[k] = v
				}
			}
			var got any
			if c.want == "json" {
				// Never send malformed output to an assertion that echoes stdout.
				if !json.Valid(out.Bytes()) {
					t.Fatal("invalid JSON")
				}
				(&testutil.TestEnv{T: t}).AssertJSONOutput(&testutil.RunResult{Stdout: out.String()}, &got)
			} else {
				if json.Valid(out.Bytes()) || yaml.Unmarshal(out.Bytes(), &got) != nil {
					t.Fatal("invalid YAML")
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatal("unexpected structured fields")
			}
		})
	}
}
