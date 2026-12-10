package testutil

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
	sdkconfig "github.com/StackEye-IO/stackeye-go-sdk/config"
)

func TestMain(m *testing.M) { os.Exit(RunIsolated(m)) }

// The default config path must resolve inside the isolated temp HOME, never
// under the developer's real HOME or XDG_CONFIG_HOME.
func TestRunIsolated_DefaultConfigPathIsNotTheDevelopersConfig(t *testing.T) {
	root := IsolatedRoot()
	if root == "" {
		t.Fatal("RunIsolated is not active")
	}
	path := sdkconfig.ConfigPath()
	if !strings.HasPrefix(path, root+string(os.PathSeparator)) {
		t.Fatalf("sdk config.ConfigPath() = %q, want it under the isolated HOME %q", path, root)
	}
	for _, real := range []string{OriginalHome(), OriginalXDGConfigHome()} {
		if real != "" && strings.HasPrefix(path, real+string(os.PathSeparator)) {
			t.Fatalf("sdk config.ConfigPath() = %q is under the developer's real dir %q", path, real)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected no config at %q in the isolated HOME, stat err = %v", path, err)
	}
}

func TestRunIsolated_StackeyeEnvIsCleared(t *testing.T) {
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "STACKEYE_") && !envKeepStackeye[k] && k != "STACKEYE_NO_UPDATE_CHECK" {
			t.Errorf("%s is still set inside the isolated test process", k)
		}
	}
	if os.Getenv("STACKEYE_NO_UPDATE_CHECK") == "" {
		t.Error("STACKEYE_NO_UPDATE_CHECK must be set so an exec'd CLI binary skips its update check")
	}
}

// A request to the production API through the SDK client (the path that leaked
// the developer's key in stackeye-6955) must be refused before it leaves the
// machine, and recorded.
func TestRunIsolated_RefusesProductionAPI(t *testing.T) {
	defer TakeNetViolations()

	c := client.New("se_"+strings.Repeat("0", 64), sdkconfig.DefaultAPIURL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.VerifyCLICredentials(ctx, c); err == nil {
		t.Fatal("request to the production API succeeded; the network guard is not active")
	}

	got := TakeNetViolations()
	found := false
	for _, v := range got {
		if strings.Contains(v, "api.stackeye.io") {
			found = true
		}
	}
	if !found {
		t.Fatalf("guard did not record the api.stackeye.io request; recorded %v", got)
	}
}

func TestRunIsolated_RefusesDefaultClient(t *testing.T) {
	defer TakeNetViolations()

	resp, err := http.Get("https://api.stackeye.io/health")
	if err == nil {
		resp.Body.Close()
		t.Fatal("http.DefaultClient reached api.stackeye.io; the network guard is not active")
	}
	if got := TakeNetViolations(); len(got) == 0 {
		t.Fatal("guard did not record the http.DefaultClient request")
	}
}

func TestRunIsolated_AllowsLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("loopback request failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusNoContent)
	}
	if got := TakeNetViolations(); len(got) != 0 {
		t.Fatalf("loopback request was recorded as a violation: %v", got)
	}
}

// Every package in this module that has tests must call RunIsolated from its
// TestMain, so a new package cannot silently reintroduce the leak.
func TestEveryTestPackageIsIsolated(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	moduleRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
	if _, err := os.Stat(filepath.Join(moduleRoot, "go.mod")); err != nil {
		t.Fatalf("module root %q has no go.mod: %v", moduleRoot, err)
	}

	hasTests := map[string]bool{}
	isolated := map[string]bool{}
	err := filepath.WalkDir(moduleRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != moduleRoot && (strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		dir := filepath.Dir(path)
		hasTests[dir] = true
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(src), "RunIsolated(m)") {
			isolated[dir] = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", moduleRoot, err)
	}
	if len(hasTests) == 0 {
		t.Fatal("found no test packages; the walk is broken")
	}
	for dir := range hasTests {
		if !isolated[dir] {
			rel, _ := filepath.Rel(moduleRoot, dir)
			t.Errorf("%s has tests but no TestMain calling testutil.RunIsolated(m) (stackeye-6955)", rel)
		}
	}
}
