package cmd

// stackeye-6975: commands that edit the config file (context use, context
// delete, org switch) must save the file as it is on disk. Root merges
// --output, --debug, --timeout, --no-color and --context into the config it
// keeps for the run; saving that config wrote those one-run overrides to disk,
// so `stackeye -o json context use x` left output_format: json behind for
// good. Every test runs through rootCmd against loopback servers.

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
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

func TestConfigEdit_FlagOverridesAreNotSaved(t *testing.T) {
	srv := newKeyServer(t, bothOrgs)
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
			name: "org switch",
			args: []string{"org", "switch", "org-other"},
			check: func(t *testing.T, path string) {
				if got := loadTarget(t, path).CurrentContext; got != "other" {
					t.Fatalf("current_context = %q, want other", got)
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
