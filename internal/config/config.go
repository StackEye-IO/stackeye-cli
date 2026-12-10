// Package config provides CLI-specific configuration management.
//
// This package wraps the stackeye-go-sdk/config package to add CLI-specific
// functionality such as environment variable overrides and authentication
// validation helpers. The SDK package handles persistence and context
// management; this package adds runtime configuration concerns.
//
// Environment variables (override config file values):
//
//	STACKEYE_API_KEY    - API key for authentication
//	STACKEYE_API_URL    - API server URL
//	STACKEYE_CONFIG     - Path to config file
//	STACKEYE_CONTEXT    - Context name to use (the --context flag wins)
//
// Usage:
//
//	cfg, err := config.Load()
//	if err != nil {
//	    return err
//	}
//
//	// Get API key with env override
//	apiKey := config.GetAPIKey(cfg)
//
//	// Require valid authentication
//	if err := config.RequireAuth(cfg); err != nil {
//	    return err
//	}
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	sdkconfig "github.com/StackEye-IO/stackeye-go-sdk/config"
)

// Environment variable names for configuration overrides.
const (
	// EnvAPIKey overrides the API key from config.
	EnvAPIKey = "STACKEYE_API_KEY"

	// EnvAPIURL overrides the API URL from config.
	EnvAPIURL = "STACKEYE_API_URL"

	// EnvConfig specifies a custom config file path.
	EnvConfig = "STACKEYE_CONFIG"

	// EnvContext overrides the current context.
	EnvContext = "STACKEYE_CONTEXT"
)

// Re-export SDK types for convenience.
// This allows CLI commands to import only the internal config package.
type (
	// Config is the root configuration structure.
	Config = sdkconfig.Config

	// Context represents a named configuration context.
	Context = sdkconfig.Context

	// Preferences holds user preferences for CLI behavior.
	Preferences = sdkconfig.Preferences

	// OutputFormat specifies the output format for commands.
	OutputFormat = sdkconfig.OutputFormat

	// ColorMode specifies when to use colored output.
	ColorMode = sdkconfig.ColorMode

	// ContextInfo provides display information about a context.
	ContextInfo = sdkconfig.ContextInfo
)

// Re-export SDK constants.
const (
	// Output formats
	OutputFormatTable = sdkconfig.OutputFormatTable
	OutputFormatJSON  = sdkconfig.OutputFormatJSON
	OutputFormatYAML  = sdkconfig.OutputFormatYAML
	OutputFormatWide  = sdkconfig.OutputFormatWide

	// Color modes
	ColorModeAuto   = sdkconfig.ColorModeAuto
	ColorModeAlways = sdkconfig.ColorModeAlways
	ColorModeNever  = sdkconfig.ColorModeNever

	// Default values
	DefaultAPIURL = sdkconfig.DefaultAPIURL
)

// Re-export SDK errors.
var (
	ErrNoCurrentContext = sdkconfig.ErrNoCurrentContext
	ErrContextNotFound  = sdkconfig.ErrContextNotFound
	ErrContextExists    = sdkconfig.ErrContextExists
)

// CLI-specific errors.
var (
	// ErrNotAuthenticated is returned when authentication is required but not configured.
	ErrNotAuthenticated = errors.New("not authenticated: run 'stackeye login' to authenticate")

	// ErrInvalidAPIKey is returned when the API key format is invalid.
	ErrInvalidAPIKey = errors.New("invalid API key format")
)

// Manager provides thread-safe access to configuration.
// Use GetManager() to obtain the singleton instance.
type Manager struct {
	mu     sync.RWMutex
	config *Config
	loaded bool
	// path is the file config was loaded from. Save writes back to it, and
	// Load reloads when ConfigPath() no longer resolves to it.
	path string
	// contextName is the ContextOverride applied to config. Load reloads
	// when the override changes.
	contextName string
}

// configFlagGetter returns the value of the global --config flag. The cmd
// package registers it at init so every read/write path in the CLI, including
// packages that cannot import cmd (telemetry), resolves the same file.
var (
	configFlagMu     sync.RWMutex
	configFlagGetter func() string
)

// SetConfigFlagGetter registers the function that returns the --config flag
// value. Pass nil to clear it.
func SetConfigFlagGetter(fn func() string) {
	configFlagMu.Lock()
	defer configFlagMu.Unlock()
	configFlagGetter = fn
}

func configFlagValue() string {
	configFlagMu.RLock()
	fn := configFlagGetter
	configFlagMu.RUnlock()
	if fn == nil {
		return ""
	}
	return fn()
}

// contextFlagGetter returns the value of the global --context flag. The cmd
// package registers it at init so every place that resolves "the current
// context" (root, logout, telemetry, completion) applies the same precedence.
var (
	contextFlagMu     sync.RWMutex
	contextFlagGetter func() string
)

// SetContextFlagGetter registers the function that returns the --context flag
// value. Pass nil to clear it.
func SetContextFlagGetter(fn func() string) {
	contextFlagMu.Lock()
	defer contextFlagMu.Unlock()
	contextFlagGetter = fn
}

func contextFlagValue() string {
	contextFlagMu.RLock()
	fn := contextFlagGetter
	contextFlagMu.RUnlock()
	if fn == nil {
		return ""
	}
	return fn()
}

// ContextSourceFlag names the --context flag as a context override source.
const ContextSourceFlag = "--context"

// ContextOverride returns the context name that overrides the config file's
// current_context for this run, and where it came from. This is the CLI's
// single context resolver (stackeye-6984). Precedence:
//
//  1. the --context flag (registered via SetContextFlagGetter)
//  2. the STACKEYE_CONTEXT environment variable
//  3. the file's current_context (ContextOverride returns "", "")
//
// source is ContextSourceFlag or EnvContext.
func ContextOverride() (name, source string) {
	if v := contextFlagValue(); v != "" {
		return v, ContextSourceFlag
	}
	if v := os.Getenv(EnvContext); v != "" {
		return v, EnvContext
	}
	return "", ""
}

// ResolvedContextName returns the name of the context this run uses: the
// ContextOverride if one is set, else cfg's current_context. It does not
// check that the context exists and never modifies cfg, so it is safe on a
// config that will be saved with SaveFile.
func ResolvedContextName(cfg *Config) string {
	if name, _ := ContextOverride(); name != "" {
		return name
	}
	if cfg == nil {
		return ""
	}
	return cfg.CurrentContext
}

// ContextNotFoundError reports a --context or STACKEYE_CONTEXT override that
// names a context the config file does not have.
func ContextNotFoundError(name, source string) error {
	if source == EnvContext {
		return fmt.Errorf("context %q (from %s) not found in configuration; unset %s to use the config's current context",
			name, EnvContext, EnvContext)
	}
	return fmt.Errorf("context %q not found in configuration", name)
}

// ApplyContextOverride sets cfg.CurrentContext to the ContextOverride, if one
// is set, after checking that the context exists. Use it only on a config
// that is kept for the run, never on one written back with SaveFile: the
// override is for this run and must not become the file's current_context.
func ApplyContextOverride(cfg *Config) error {
	name, source := ContextOverride()
	if name == "" {
		return nil
	}
	if _, err := cfg.GetContext(name); err != nil {
		return ContextNotFoundError(name, source)
	}
	cfg.CurrentContext = name
	return nil
}

var (
	manager     *Manager
	managerOnce sync.Once
)

// GetManager returns the singleton configuration manager.
func GetManager() *Manager {
	managerOnce.Do(func() {
		manager = &Manager{}
	})
	return manager
}

// ResetManager resets the singleton manager for testing purposes.
// This should only be used in tests to ensure test isolation.
func ResetManager() {
	managerOnce = sync.Once{}
	manager = nil
}

// Load loads the configuration with the context override applied (--context,
// then STACKEYE_CONTEXT, then the file's current_context), so it resolves the
// same context as the root command. The file is the one ConfigPath()
// resolves (--config, then STACKEYE_CONFIG, then the default location). A
// cached config is reused only while ConfigPath() and the context override
// still resolve as they did when it was loaded.
func (m *Manager) Load() (*Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	path := ConfigPath()
	ctxName, _ := ContextOverride()
	if m.loaded && m.config != nil && m.path == path && m.contextName == ctxName {
		return m.config, nil
	}

	cfg, err := loadConfig(path)
	if err != nil {
		return nil, err
	}

	m.config = cfg
	m.loaded = true
	m.path = path
	m.contextName = ctxName
	return cfg, nil
}

// Get returns the loaded configuration.
// Returns nil if Load() hasn't been called.
func (m *Manager) Get() *Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.config
}

// Reload forces a reload of the configuration from disk.
func (m *Manager) Reload() (*Config, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.loaded = false
	m.config = nil
	m.path = ""
	m.contextName = ""

	path := ConfigPath()
	ctxName, _ := ContextOverride()
	cfg, err := loadConfig(path)
	if err != nil {
		return nil, err
	}

	m.config = cfg
	m.loaded = true
	m.path = path
	m.contextName = ctxName
	return cfg, nil
}

// Save persists the current configuration to the file it was loaded from,
// never to the SDK's default path. The config Load returns carries the
// context override as its current_context, so Save would write that
// override to disk: commands that edit the file use LoadFile and SaveFile
// instead (stackeye-6984).
func (m *Manager) Save() error {
	m.mu.RLock()
	cfg := m.config
	path := m.path
	ctxName := m.contextName
	m.mu.RUnlock()

	if cfg == nil {
		return errors.New("no configuration loaded")
	}
	if ctxName != "" {
		return ErrSaveWithContextOverride
	}

	return cfg.SaveTo(path)
}

// ErrSaveWithContextOverride is returned by Save when the config was loaded
// with a --context or STACKEYE_CONTEXT override: saving it would write the
// override to disk as current_context (stackeye-6984).
var ErrSaveWithContextOverride = errors.New(
	"config: refusing to save a config loaded with a context override; use LoadFile and SaveFile")

// loadConfig loads configuration from path and applies the context override.
func loadConfig(path string) (*Config, error) {
	// An empty path (no home directory) loads as an empty config, as the
	// SDK's Load does; saving it then fails with ErrConfigPathEmpty.
	cfg, err := sdkconfig.LoadFrom(path)
	if err != nil {
		return nil, fmt.Errorf("failed to load config: %w", err)
	}

	if err := ApplyContextOverride(cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}

// Load loads configuration using the default manager.
// This is a convenience function for simple use cases.
func Load() (*Config, error) {
	return GetManager().Load()
}

// Save saves configuration using the default manager.
func Save() error {
	return GetManager().Save()
}

// LoadFile reads the config file ConfigPath() resolves, without the context
// override (--context, STACKEYE_CONTEXT) or the manager cache. Commands that load, edit
// and save the file (login, logout, setup, org switch, context, config) use
// this with SaveFile so they never fall back to the SDK's default path.
// A missing file yields an empty config, as with the SDK's LoadFrom.
func LoadFile() (*Config, error) {
	return sdkconfig.LoadFrom(ConfigPath())
}

// SaveFile writes cfg to the file ConfigPath() resolves.
func SaveFile(cfg *Config) error {
	return cfg.SaveTo(ConfigPath())
}

// GetAPIKey returns the effective API key, checking environment first.
// Returns empty string if no API key is configured.
func GetAPIKey(cfg *Config) string {
	// Environment variable takes precedence
	if envKey := os.Getenv(EnvAPIKey); envKey != "" {
		return envKey
	}

	// Fall back to config
	if cfg == nil {
		return ""
	}

	ctx, err := cfg.GetCurrentContext()
	if err != nil || ctx == nil {
		return ""
	}

	return ctx.APIKey
}

// GetAPIURL returns the effective API URL, checking environment first.
// Returns DefaultAPIURL if no URL is configured.
func GetAPIURL(cfg *Config) string {
	// Environment variable takes precedence
	if envURL := os.Getenv(EnvAPIURL); envURL != "" {
		return envURL
	}

	// Fall back to config
	if cfg == nil {
		return DefaultAPIURL
	}

	ctx, err := cfg.GetCurrentContext()
	if err != nil || ctx == nil {
		return DefaultAPIURL
	}

	if ctx.APIURL != "" {
		return ctx.APIURL
	}

	return DefaultAPIURL
}

// IsAuthenticated returns true if valid authentication is configured.
// Checks both environment variables and config file.
func IsAuthenticated(cfg *Config) bool {
	apiKey := GetAPIKey(cfg)
	return apiKey != ""
}

// RequireAuth returns an error if no valid authentication is configured.
// Use this at the start of commands that require authentication.
func RequireAuth(cfg *Config) error {
	if !IsAuthenticated(cfg) {
		return ErrNotAuthenticated
	}
	return nil
}

// EnsureConfigDir creates the configuration directory if it doesn't exist.
// Returns the path to the config directory.
func EnsureConfigDir() (string, error) {
	dir := ConfigDir()
	if dir == "" {
		return "", sdkconfig.ErrConfigPathEmpty
	}

	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("failed to create config directory: %w", err)
	}

	return dir, nil
}

// ConfigPath is the CLI's single config-file resolver. Every config read and
// write goes through it. Resolution order:
//
//  1. the --config flag (registered via SetConfigFlagGetter)
//  2. the STACKEYE_CONFIG environment variable
//  3. the SDK default ($XDG_CONFIG_HOME/stackeye/config.yaml, ...)
//
// Returns "" only when no override is set and the home directory is unknown.
func ConfigPath() string {
	if p := configFlagValue(); p != "" {
		return p
	}
	if p := os.Getenv(EnvConfig); p != "" {
		return p
	}
	return sdkconfig.ConfigPath()
}

// ConfigDir returns the directory containing the file ConfigPath() resolves.
func ConfigDir() string {
	p := ConfigPath()
	if p == "" {
		return ""
	}
	return filepath.Dir(p)
}

// NewConfig creates a new empty configuration.
func NewConfig() *Config {
	return sdkconfig.NewConfig()
}

// NewContext creates a new context with default values.
func NewContext() *Context {
	return sdkconfig.NewContext()
}

// NewPreferences creates new preferences with default values.
func NewPreferences() *Preferences {
	return sdkconfig.NewPreferences()
}

// ValidateContextName checks if a context name is valid.
func ValidateContextName(name string) error {
	return sdkconfig.ValidateContextName(name)
}
