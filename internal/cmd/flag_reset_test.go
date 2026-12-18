package cmd

// stackeye-6975: tests that run commands through the shared rootCmd must start
// every run with each flag in the tree at its default. pflag never resets a
// value on a later Parse, so `setup --api-key K` in one test left --api-key=K
// (and Changed=true) for the next test that ran `setup` without it. A
// leftover `--help` would even turn a later run into a silent help print.

import (
	"encoding/csv"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// resetCommandFlags puts every local and persistent flag of cmd and its
// subcommands back to its default value and clears Changed.
func resetCommandFlags(t *testing.T, cmd *cobra.Command) {
	t.Helper()
	reset := func(f *pflag.Flag) {
		if sv, ok := f.Value.(pflag.SliceValue); ok {
			// Set appends to a slice flag once it has been set, so put the
			// default back with Replace. A nil default prints as "[]".
			def, err := parseSliceDefault(f.DefValue)
			if err != nil {
				t.Fatalf("reset --%s on %q: parse default %q: %v", f.Name, cmd.CommandPath(), f.DefValue, err)
			}
			if def != nil {
				// pflag keeps its own "changed" bit on slice values, so a
				// later Set would append to a non-empty default. No flag
				// has one today; handle it here before adding one.
				t.Fatalf("reset --%s on %q: non-empty slice default %q is not supported", f.Name, cmd.CommandPath(), f.DefValue)
			}
			if err := sv.Replace(nil); err != nil {
				t.Fatalf("reset --%s on %q: %v", f.Name, cmd.CommandPath(), err)
			}
		} else if err := f.Value.Set(f.DefValue); err != nil {
			t.Fatalf("reset --%s on %q to %q: %v", f.Name, cmd.CommandPath(), f.DefValue, err)
		}
		f.Changed = false
	}
	// LocalFlags holds the command's own flags, persistent ones included.
	cmd.LocalFlags().VisitAll(reset)
	for _, sub := range cmd.Commands() {
		resetCommandFlags(t, sub)
	}
}

// parseSliceDefault parses a slice flag's DefValue ("[a,b]"). "[]" is nil.
func parseSliceDefault(def string) ([]string, error) {
	inner := strings.TrimSuffix(strings.TrimPrefix(def, "["), "]")
	if inner == "" {
		return nil, nil
	}
	return csv.NewReader(strings.NewReader(inner)).Read()
}

// assertFlagsAtDefault fails for any flag in the tree that is marked Changed
// or does not hold its default value.
func assertFlagsAtDefault(t *testing.T, cmd *cobra.Command) {
	t.Helper()
	check := func(f *pflag.Flag) {
		if f.Changed {
			t.Errorf("%s --%s is still marked Changed", cmd.CommandPath(), f.Name)
		}
		if got := f.Value.String(); got != f.DefValue {
			t.Errorf("%s --%s = %q, want default %q", cmd.CommandPath(), f.Name, got, f.DefValue)
		}
	}
	cmd.LocalFlags().VisitAll(check)
	for _, sub := range cmd.Commands() {
		assertFlagsAtDefault(t, sub)
	}
}

// After one run sets subcommand flags, the next run's reset must leave every
// flag in the tree at its default.
func TestPrepareRoot_ResetsSubcommandFlags(t *testing.T) {
	target, _, _ := countingTLSServer(t)
	path := filepath.Join(t.TempDir(), "flags.yaml")

	if err := runRootWithConfig(t, "flag", path,
		"setup", "--no-input", "--api-key", newAPIKey, "--api-url", target.URL, "--probe-interval", "120"); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if !setupCmdFlag(t, "api-key").Changed {
		t.Fatal("precondition: --api-key should be Changed after the first run")
	}

	prepareRoot(t, "env", path)
	assertFlagsAtDefault(t, rootCmd)
}

// A slice flag set in one run must not be carried into (or appended to by)
// the next run.
func TestResetCommandFlags_SliceFlag(t *testing.T) {
	c := &cobra.Command{Use: "x", RunE: func(*cobra.Command, []string) error { return nil }}
	var regions []string
	c.Flags().StringSliceVar(&regions, "regions", nil, "")

	c.SetArgs([]string{"--regions", "a,b"})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	resetCommandFlags(t, c)
	if regions != nil || c.Flags().Lookup("regions").Changed {
		t.Fatalf("after reset regions = %v (changed=%v), want nil/unchanged", regions, c.Flags().Lookup("regions").Changed)
	}

	c.SetArgs([]string{"--regions", "c"})
	if err := c.Execute(); err != nil {
		t.Fatal(err)
	}
	if len(regions) != 1 || regions[0] != "c" {
		t.Fatalf("second run regions = %v, want [c]", regions)
	}
}

// setup --no-input without --api-key must use the config file's key, not the
// --api-key an earlier run passed. Before stackeye-6975 this test had to pass
// `--api-key ""` explicitly to get a clean run.
func TestConfigResolver_SetupFlagsDoNotCarryOver(t *testing.T) {
	first, _, _ := countingTLSServer(t)
	firstPath := filepath.Join(t.TempDir(), "first.yaml")
	if err := runRootWithConfig(t, "flag", firstPath,
		"setup", "--no-input", "--api-key", newAPIKey, "--api-url", first.URL); err != nil {
		t.Fatalf("first setup: %v", err)
	}

	target, hits, key := countingServer(t)
	path := filepath.Join(t.TempDir(), "second.yaml")
	writeTargetConfig(t, path, target.URL)
	if err := runRootWithConfig(t, "flag", path, "setup", "--no-input"); err != nil {
		t.Fatalf("second setup: %v", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("verify calls to the second config's API = %d, want 1", got)
	}
	if got, _ := key.Load().(string); got != targetAPIKey {
		t.Fatalf("second setup sent key %q, want the config file's key (the first run's --api-key leaked)", got)
	}
}

func setupCmdFlag(t *testing.T, name string) *pflag.Flag {
	t.Helper()
	c, _, err := rootCmd.Find([]string{"setup"})
	if err != nil {
		t.Fatalf("find setup: %v", err)
	}
	f := c.Flags().Lookup(name)
	if f == nil {
		t.Fatalf("setup has no --%s flag", name)
	}
	return f
}
