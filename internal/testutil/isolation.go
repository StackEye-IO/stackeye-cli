package testutil

// Test isolation for every test package in this module (stackeye-6955).
//
// Before this existed, `go test ./...` read the developer's real
// ~/.config/stackeye/config.yaml and, through `setup --no-input`, sent the
// developer's real API key to https://api.stackeye.io. Every package with tests
// must call RunIsolated from its TestMain; TestEveryTestPackageIsIsolated
// enforces that.

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// envKeepStackeye lists STACKEYE_* variables that are safe to inherit:
// they point at local build artifacts, never at an API or a credential.
var envKeepStackeye = map[string]bool{
	"STACKEYE_CLI_BINARY": true,
}

var (
	guardMu         sync.Mutex
	guardViolations []string

	originalHome          string
	originalXDGConfigHome string
	isolatedRoot          string
)

// RunIsolated runs the package's tests with no route to the developer's real
// configuration or to any non-loopback host. Use it from TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(testutil.RunIsolated(m)) }
//
// It:
//   - points HOME and every XDG_* base directory at a fresh temp dir, so the
//     default config path (~/.config/stackeye/config.yaml) is empty;
//   - unsets every STACKEYE_* variable (API key, URL, config path, context,
//     telemetry...) except the ones in envKeepStackeye, then sets
//     STACKEYE_NO_UPDATE_CHECK=1;
//   - routes all HTTP(S) through a guard proxy and wraps http.DefaultTransport,
//     so any request to a non-loopback host (api.stackeye.io included) is
//     refused and recorded. httptest servers on 127.0.0.1 are unaffected.
//
// If any request was refused and not consumed by TakeNetViolations, the test
// binary fails after m.Run, even when every test passed.
func RunIsolated(m *testing.M) int {
	root, err := os.MkdirTemp("", "stackeye-cli-test-home-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "testutil.RunIsolated: create temp home: %v\n", err)
		return 1
	}
	defer os.RemoveAll(root)

	originalHome = os.Getenv("HOME")
	originalXDGConfigHome = os.Getenv("XDG_CONFIG_HOME")
	isolatedRoot = root

	for k, v := range map[string]string{
		"HOME":            root,
		"USERPROFILE":     root,
		"XDG_CONFIG_HOME": root + "/.config",
		"XDG_CACHE_HOME":  root + "/.cache",
		"XDG_DATA_HOME":   root + "/.local/share",
		"XDG_STATE_HOME":  root + "/.local/state",
	} {
		if err := os.Setenv(k, v); err != nil {
			fmt.Fprintf(os.Stderr, "testutil.RunIsolated: set %s: %v\n", k, err)
			return 1
		}
	}

	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "STACKEYE_") && !envKeepStackeye[k] {
			_ = os.Unsetenv(k)
		}
	}
	// A versioned CLI binary (make build) exec'd by the E2E tests would
	// otherwise start a background update check against api.github.com.
	_ = os.Setenv("STACKEYE_NO_UPDATE_CHECK", "1")

	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := r.Host
		if r.Method != http.MethodConnect && r.URL != nil && r.URL.Host != "" {
			target = r.URL.Host
		}
		recordViolation(r.Method + " " + target)
		http.Error(w, "blocked by stackeye-cli test network guard (stackeye-6955)", http.StatusForbidden)
	}))
	defer proxy.Close()

	// Loopback is never proxied by net/http, so httptest servers keep working.
	for _, k := range []string{"NO_PROXY", "no_proxy", "ALL_PROXY", "all_proxy"} {
		_ = os.Unsetenv(k)
	}
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		_ = os.Setenv(k, proxy.URL)
	}

	// Transports built from http.DefaultTransport (http.DefaultClient, any
	// http.Client with a nil Transport) are refused before dialing. It is
	// never restored: the process exits right after m.Run, and restoring it
	// would race with goroutines a test left in flight (go test -race).
	http.DefaultTransport = &guardTransport{next: http.DefaultTransport}

	code := m.Run()

	if leaked := TakeNetViolations(); len(leaked) > 0 {
		fmt.Fprintln(os.Stderr, "FAIL: tests tried to reach the network outside loopback (stackeye-6955).")
		fmt.Fprintln(os.Stderr, "Point the client at an httptest server instead:")
		for _, v := range leaked {
			fmt.Fprintf(os.Stderr, "  %s\n", v)
		}
		if code == 0 {
			code = 1
		}
	}
	return code
}

// TakeNetViolations returns the requests the guard refused since the last call
// and clears the list. Only tests of the guard itself should call this.
func TakeNetViolations() []string {
	guardMu.Lock()
	defer guardMu.Unlock()
	out := guardViolations
	guardViolations = nil
	return out
}

// OriginalHome returns HOME as it was before RunIsolated replaced it.
func OriginalHome() string { return originalHome }

// OriginalXDGConfigHome returns XDG_CONFIG_HOME as it was before RunIsolated
// replaced it.
func OriginalXDGConfigHome() string { return originalXDGConfigHome }

// IsolatedRoot returns the temp dir RunIsolated uses as HOME, or "" when
// RunIsolated is not active.
func IsolatedRoot() string { return isolatedRoot }

func recordViolation(v string) {
	guardMu.Lock()
	guardViolations = append(guardViolations, v)
	guardMu.Unlock()
	fmt.Fprintf(os.Stderr, "stackeye-cli test network guard: refused %s\n", v)
}

type guardTransport struct{ next http.RoundTripper }

func (g *guardTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !isLoopbackHost(req.URL.Hostname()) {
		v := req.Method + " " + req.URL.Host
		recordViolation(v)
		return nil, fmt.Errorf("stackeye-cli test network guard: refused %s (stackeye-6955): use an httptest server", v)
	}
	return g.next.RoundTrip(req)
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
