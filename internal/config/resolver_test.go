package config

import (
	"os"
	"path/filepath"
	"testing"

	sdkconfig "github.com/StackEye-IO/stackeye-go-sdk/config"
)

// stackeye-6972: ConfigPath resolves --config, then STACKEYE_CONFIG, then the
// SDK default, and every load/save helper follows it.

func setFlag(t *testing.T, v string) {
	t.Helper()
	SetConfigFlagGetter(func() string { return v })
	t.Cleanup(func() { SetConfigFlagGetter(nil) })
}

func TestConfigPath_ResolutionOrder(t *testing.T) {
	ResetManager()
	t.Cleanup(ResetManager)
	t.Setenv(EnvConfig, "")
	SetConfigFlagGetter(nil)

	def := sdkconfig.ConfigPath()
	if got := ConfigPath(); got != def {
		t.Fatalf("no overrides: ConfigPath() = %q, want SDK default %q", got, def)
	}

	envPath := filepath.Join(t.TempDir(), "env.yaml")
	t.Setenv(EnvConfig, envPath)
	if got := ConfigPath(); got != envPath {
		t.Fatalf("STACKEYE_CONFIG set: ConfigPath() = %q, want %q", got, envPath)
	}

	flagPath := filepath.Join(t.TempDir(), "flag.yaml")
	setFlag(t, flagPath)
	if got := ConfigPath(); got != flagPath {
		t.Fatalf("--config and STACKEYE_CONFIG set: ConfigPath() = %q, want --config %q", got, flagPath)
	}
	if got := ConfigDir(); got != filepath.Dir(flagPath) {
		t.Fatalf("ConfigDir() = %q, want %q", got, filepath.Dir(flagPath))
	}

	// An empty flag value falls through to the environment.
	setFlag(t, "")
	if got := ConfigPath(); got != envPath {
		t.Fatalf("empty --config: ConfigPath() = %q, want %q", got, envPath)
	}
}

func TestLoadFileSaveFile_UseResolvedPath(t *testing.T) {
	flagPath := filepath.Join(t.TempDir(), "flag.yaml")
	setFlag(t, flagPath)

	cfg, err := LoadFile()
	if err != nil {
		t.Fatalf("LoadFile() on a missing file: %v", err)
	}
	cfg.SetContext("x", &Context{APIURL: "http://127.0.0.1:1", APIKey: "se_x"})
	cfg.CurrentContext = "x"
	if err := SaveFile(cfg); err != nil {
		t.Fatalf("SaveFile(): %v", err)
	}
	if _, err := os.Stat(flagPath); err != nil {
		t.Fatalf("--config file not written: %v", err)
	}
	if _, err := os.Stat(sdkconfig.ConfigPath()); !os.IsNotExist(err) {
		t.Fatalf("SDK default path was written (stat err = %v)", err)
	}

	again, err := LoadFile()
	if err != nil || again.CurrentContext != "x" {
		t.Fatalf("LoadFile() after save = %+v, %v", again, err)
	}
}

// The manager must not serve a config cached from another path, and Save
// must write back to the file the config was loaded from.
func TestManager_FollowsResolvedPath(t *testing.T) {
	ResetManager()
	t.Cleanup(ResetManager)

	a := filepath.Join(t.TempDir(), "a.yaml")
	b := filepath.Join(t.TempDir(), "b.yaml")
	for path, name := range map[string]string{a: "ctx-a", b: "ctx-b"} {
		c := NewConfig()
		c.SetContext(name, &Context{APIURL: "http://127.0.0.1:1"})
		c.CurrentContext = name
		if err := c.SaveTo(path); err != nil {
			t.Fatal(err)
		}
	}

	setFlag(t, a)
	cfg, err := Load()
	if err != nil || cfg.CurrentContext != "ctx-a" {
		t.Fatalf("Load() with --config a = %+v, %v", cfg, err)
	}

	setFlag(t, b)
	cfg, err = Load()
	if err != nil || cfg.CurrentContext != "ctx-b" {
		t.Fatalf("Load() after switching to b returned a stale config: %+v, %v", cfg, err)
	}

	cfg.Preferences = NewPreferences()
	cfg.Preferences.TelemetryPrompted = true
	// Resolution moves back to a before Save: Save must still write to b,
	// the file this config came from.
	setFlag(t, a)
	if err := Save(); err != nil {
		t.Fatalf("Save(): %v", err)
	}
	saved, err := sdkconfig.LoadFrom(b)
	if err != nil || saved.Preferences == nil || !saved.Preferences.TelemetryPrompted {
		t.Fatalf("Save() did not write to b: %+v, %v", saved, err)
	}
	if untouched, _ := sdkconfig.LoadFrom(a); untouched.Preferences != nil && untouched.Preferences.TelemetryPrompted {
		t.Fatal("Save() wrote to a")
	}
	if _, err := os.Stat(sdkconfig.ConfigPath()); !os.IsNotExist(err) {
		t.Fatalf("SDK default path was written (stat err = %v)", err)
	}
}
