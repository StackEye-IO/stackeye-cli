package telemetry

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/StackEye-IO/stackeye-cli/internal/config"
	sdkconfig "github.com/StackEye-IO/stackeye-go-sdk/config"
)

// stackeye-6984: MarkPrompted used config.Load/Save. config.Load applies
// STACKEYE_CONTEXT, so saving its config wrote the override to disk as
// current_context.
func TestMarkPrompted_DoesNotSaveContextOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := "current_context: a\n" +
		"contexts:\n" +
		"  a:\n" +
		"    api_key: se_a\n" +
		"  b:\n" +
		"    api_key: se_b\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfig, path)
	t.Setenv(config.EnvContext, "b")
	config.ResetManager()
	t.Cleanup(config.ResetManager)

	if err := MarkPrompted(); err != nil {
		t.Fatalf("MarkPrompted: %v", err)
	}

	cfg, err := sdkconfig.LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CurrentContext != "a" {
		t.Fatalf("file current_context = %q, want a (STACKEYE_CONTEXT was saved to disk)", cfg.CurrentContext)
	}
	if cfg.Preferences == nil || !cfg.Preferences.TelemetryPrompted {
		t.Fatalf("preferences = %+v, want telemetry_prompted=true", cfg.Preferences)
	}
}

// The telemetry preference does not depend on the context: an unknown
// STACKEYE_CONTEXT used to make config.Load fail and turn telemetry off.
func TestClientLoadConfig_IgnoresUnknownContextOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := "current_context: a\n" +
		"contexts:\n" +
		"  a:\n" +
		"    api_key: se_a\n" +
		"preferences:\n" +
		"  telemetry_enabled: true\n" +
		"  telemetry_prompted: true\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.EnvConfig, path)
	t.Setenv(config.EnvContext, "missing")
	t.Setenv(EnvTelemetry, "")
	config.ResetManager()
	t.Cleanup(config.ResetManager)

	c := &Client{}
	c.loadConfigLocked()
	if !c.enabled {
		t.Fatal("telemetry disabled: the preference was not read because of the unknown context override")
	}
}
