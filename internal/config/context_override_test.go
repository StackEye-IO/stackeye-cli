package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// stackeye-6984: the context is resolved in one place, with the precedence
// --context, then STACKEYE_CONTEXT, then the file's current_context.

func setContextFlag(t *testing.T, v string) {
	t.Helper()
	SetContextFlagGetter(func() string { return v })
	t.Cleanup(func() { SetContextFlagGetter(nil) })
}

// writeTwoContexts writes a config whose current context is "a" and selects
// it with STACKEYE_CONFIG.
func writeTwoContexts(t *testing.T) string {
	t.Helper()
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
	t.Setenv(EnvConfig, path)
	SetConfigFlagGetter(nil)
	ResetManager()
	t.Cleanup(ResetManager)
	return path
}

func TestContextOverride_Precedence(t *testing.T) {
	t.Setenv(EnvContext, "")
	SetContextFlagGetter(nil)
	cfg := &Config{CurrentContext: "file"}

	if name, src := ContextOverride(); name != "" || src != "" {
		t.Fatalf("no override: ContextOverride() = %q, %q; want empty", name, src)
	}
	if got := ResolvedContextName(cfg); got != "file" {
		t.Fatalf("no override: ResolvedContextName = %q, want file", got)
	}

	t.Setenv(EnvContext, "env")
	if name, src := ContextOverride(); name != "env" || src != EnvContext {
		t.Fatalf("env: ContextOverride() = %q, %q; want env, %s", name, src, EnvContext)
	}
	if got := ResolvedContextName(cfg); got != "env" {
		t.Fatalf("env: ResolvedContextName = %q, want env", got)
	}

	setContextFlag(t, "flag")
	if name, src := ContextOverride(); name != "flag" || src != ContextSourceFlag {
		t.Fatalf("flag and env: ContextOverride() = %q, %q; want flag, %s", name, src, ContextSourceFlag)
	}
	if got := ResolvedContextName(cfg); got != "flag" {
		t.Fatalf("flag and env: ResolvedContextName = %q, want flag", got)
	}
	if cfg.CurrentContext != "file" {
		t.Fatalf("ResolvedContextName modified cfg.CurrentContext to %q", cfg.CurrentContext)
	}
}

// config.Load (telemetry's org hash, e2e helpers) resolves the same context
// as root: it applied STACKEYE_CONTEXT but ignored --context.
func TestManagerLoad_AppliesContextFlagOverEnv(t *testing.T) {
	writeTwoContexts(t)
	t.Setenv(EnvContext, "a")
	setContextFlag(t, "b")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.CurrentContext != "b" {
		t.Fatalf("Load current context = %q, want b (--context beats STACKEYE_CONTEXT)", cfg.CurrentContext)
	}
}

// The manager's cache is keyed on the override too, so a changed override
// is never answered with the config resolved for the old one.
func TestManagerLoad_ReloadsWhenOverrideChanges(t *testing.T) {
	writeTwoContexts(t)
	t.Setenv(EnvContext, "")
	SetContextFlagGetter(nil)

	cfg, err := Load()
	if err != nil || cfg.CurrentContext != "a" {
		t.Fatalf("Load = %v, %v; want current context a", cfg, err)
	}

	t.Setenv(EnvContext, "b")
	cfg, err = Load()
	if err != nil || cfg.CurrentContext != "b" {
		t.Fatalf("after STACKEYE_CONTEXT=b: Load = %+v, %v; want current context b", cfg, err)
	}
}

// Save refuses a config loaded with an override: it would write the override
// to disk as current_context.
func TestManagerSave_RefusesContextOverride(t *testing.T) {
	path := writeTwoContexts(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvContext, "b")

	if _, err := Load(); err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := Save(); !errors.Is(err, ErrSaveWithContextOverride) {
		t.Fatalf("Save error = %v, want ErrSaveWithContextOverride", err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatalf("config file changed:\n%s", after)
	}
}

func TestApplyContextOverride_UnknownContext(t *testing.T) {
	for _, tc := range []struct {
		name, flag, env, want string
	}{
		{"flag", "missing", "", `context "missing" not found in configuration`},
		{"env", "", "missing", `context "missing" (from STACKEYE_CONTEXT) not found in configuration; unset STACKEYE_CONTEXT to use the config's current context`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvContext, tc.env)
			setContextFlag(t, tc.flag)
			cfg := &Config{CurrentContext: "a", Contexts: map[string]*Context{"a": {}}}

			err := ApplyContextOverride(cfg)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("ApplyContextOverride error = %v, want %q", err, tc.want)
			}
			if cfg.CurrentContext != "a" {
				t.Fatalf("current context changed to %q on error", cfg.CurrentContext)
			}
		})
	}
}
