package cmd

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/StackEye-IO/stackeye-go-sdk/interactive"
)

// keyServer answers the way the API does for API keys: every key belongs to
// one organization, /v1/user refuses keys, and unknown keys are refused.
type keyServer struct {
	*httptest.Server
	mu    sync.Mutex
	paths []string
}

func newKeyServer(t *testing.T, orgs map[string][2]string) *keyServer {
	t.Helper()
	ks := &keyServer{}
	ks.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ks.mu.Lock()
		ks.paths = append(ks.paths, r.URL.Path)
		ks.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		org, known := orgs[r.Header.Get("X-API-Key")]
		switch {
		case !known:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"Invalid API key","code":"invalid_api_key"}`))
		case r.URL.Path == "/v1/cli-auth/verify":
			_, _ = w.Write([]byte(`{"valid":true,"auth_type":"api_key","organization_id":"` + org[0] + `","organization_name":"` + org[1] + `"}`))
		case strings.HasPrefix(r.URL.Path, "/v1/user/"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"This endpoint needs a signed-in user","code":"jwt_required"}`))
		default:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"Permission denied","code":"permission_denied"}`))
		}
	}))
	t.Cleanup(ks.Close)
	return ks
}

func (ks *keyServer) assertNoUserRoutes(t *testing.T) {
	t.Helper()
	ks.mu.Lock()
	defer ks.mu.Unlock()
	for _, p := range ks.paths {
		if strings.HasPrefix(p, "/v1/user/") {
			t.Errorf("%s was called, which refuses every API key", p)
		}
	}
}

var bothOrgs = map[string][2]string{
	targetAPIKey: {"org-target", "Target Org"},
	otherAPIKey:  {"org-other", "Other Org"},
}

func TestOrgListAndGet(t *testing.T) {
	ks := newKeyServer(t, bothOrgs)
	path := writeEditConfig(t, ks.URL)

	out := captureOutput(t, func() {
		if err := runRootWithConfig(t, "flag", path, "org", "list", "-o", "json"); err != nil {
			t.Error(err)
		}
	})
	for _, want := range []string{`"id": "org-target"`, `"id": "org-other"`, `"context": "other"`, `"is_current": true`} {
		if !strings.Contains(out, want) {
			t.Errorf("org list misses %s:\n%s", want, out)
		}
	}
	if len(ks.paths) != 0 {
		t.Errorf("org list called %v, want no calls", ks.paths)
	}

	// The key has no billing:read, and the organization is shown all the same.
	out = captureOutput(t, func() {
		if err := runRootWithConfig(t, "flag", path, "org", "get", "-o", "json"); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, `"name": "Target Org"`) || strings.Contains(out, "monitor_limit") {
		t.Errorf("org get printed:\n%s", out)
	}
	if err := runRootWithConfig(t, "flag", path, "org", "get", "target org"); err != nil {
		t.Errorf("org get by name: %v", err)
	}
	if err := runRootWithConfig(t, "flag", path, "org", "get", "org-other"); err == nil || !strings.Contains(err.Error(), "org switch") {
		t.Errorf("org get of another organization = %v, want a hint to switch", err)
	}
	ks.assertNoUserRoutes(t)
}

func TestOrgSwitch(t *testing.T) {
	for _, tc := range []struct {
		name, identifier string
		orgs             map[string][2]string
		wantErr          string // empty: switched to "other"
	}{
		{"by ID", "org-other", bothOrgs, ""},
		{"by name", "other org", bothOrgs, ""},
		{"by context", "other", bothOrgs, ""},
		{"not logged in", "org-new", bothOrgs, "stackeye login"},
		{"key of another organization", "org-other", map[string][2]string{otherAPIKey: {"org-new", "New Org"}}, "belongs to organization"},
		{"refused key", "org-other", map[string][2]string{}, "cannot switch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ks := newKeyServer(t, tc.orgs)
			path := writeEditConfig(t, ks.URL)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			err = runRootWithConfig(t, "flag", path, "org", "switch", tc.identifier)
			ks.assertNoUserRoutes(t)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("error = %v, want %q", err, tc.wantErr)
				}
				if after, _ := os.ReadFile(path); string(after) != string(before) {
					t.Errorf("a failed switch changed the settings:\n%s", after)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			cfg := loadTarget(t, path)
			if cfg.CurrentContext != "other" {
				t.Errorf("current context = %q, want other", cfg.CurrentContext)
			}
			target, err := cfg.GetContext("target")
			if err != nil || target.APIKey != targetAPIKey || target.OrganizationID != "org-target" {
				t.Errorf("the context left behind changed: %v", err)
			}
		})
	}
}

// The saved organization is corrected when the key belongs to another one.
func TestOrgSwitch_CorrectsSavedOrganization(t *testing.T) {
	ks := newKeyServer(t, map[string][2]string{otherAPIKey: {"org-new", "New Org"}})
	path := writeEditConfig(t, ks.URL)
	if err := runRootWithConfig(t, "flag", path, "org", "switch", "other"); err != nil {
		t.Fatal(err)
	}
	saved, err := loadTarget(t, path).GetContext("other")
	if err != nil || saved.OrganizationID != "org-new" || saved.OrganizationName != "New Org" {
		t.Fatalf("saved organization = %q/%q (%v), want org-new/New Org", saved.OrganizationID, saved.OrganizationName, err)
	}
}

func TestSetKey_SavesOnlyTheOrganizationOfTheKey(t *testing.T) {
	ks := newKeyServer(t, bothOrgs)

	path := writeEditConfig(t, ks.URL)
	if err := runRootWithConfig(t, "flag", path, "config", "set-key", "--verify", otherAPIKey); err != nil {
		t.Fatalf("a good key was refused: %v", err)
	}
	saved, _ := loadTarget(t, path).GetContext("target")
	if saved.APIKey != otherAPIKey || saved.OrganizationID != "org-other" || saved.OrganizationName != "Other Org" {
		t.Errorf("saved organization = %q/%q, want the one of the new key", saved.OrganizationID, saved.OrganizationName)
	}

	bad := "se_" + strings.Repeat("9", 64)
	if err := runRootWithConfig(t, "flag", path, "config", "set-key", "--verify", bad); err == nil {
		t.Error("a bad key was accepted")
	}
	if saved, _ := loadTarget(t, path).GetContext("target"); saved.APIKey != otherAPIKey {
		t.Error("a bad key was saved")
	}

	path = writeEditConfig(t, ks.URL)
	if err := runRootWithConfig(t, "flag", path, "config", "set-key", otherAPIKey); err != nil {
		t.Fatal(err)
	}
	if saved, _ := loadTarget(t, path).GetContext("target"); saved.OrganizationID != "" || saved.OrganizationName != "" {
		t.Errorf("the old organization %q was kept for an unchecked key", saved.OrganizationID)
	}
	ks.assertNoUserRoutes(t)
}

// Setup uses a saved login only if its key works, and takes the organization
// of the key.
func TestSetup_UsesSavedLogin(t *testing.T) {
	for _, tc := range []struct {
		name     string
		orgs     map[string][2]string
		want     bool
		wantOrg  string
		wantName string
	}{
		{"current context", bothOrgs, true, "org-target", "target"},
		{"current key refused", map[string][2]string{otherAPIKey: {"org-new", "New Org"}}, true, "org-new", "other"},
		{"no key works", map[string][2]string{}, false, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetGlobalState()
			t.Cleanup(resetGlobalState)
			ks := newKeyServer(t, tc.orgs)
			configFile = writeEditConfig(t, ks.URL)
			wiz := interactive.NewWizard(&interactive.WizardOptions{Title: "Test Wizard"})
			wiz.SetData("apiURL", ks.URL)
			var got bool
			out := captureOutput(t, func() { got = skipIfAuthenticated(wiz) })
			if got != tc.want {
				t.Fatalf("skipIfAuthenticated = %v, want %v", got, tc.want)
			}
			if n := strings.Count(out, "context target cannot be used"); n > 1 {
				t.Errorf("the current context was reported %d times:\n%s", n, out)
			}
			if got := wiz.GetDataString("orgID"); got != tc.wantOrg {
				t.Errorf("organization = %q, want %q", got, tc.wantOrg)
			}
			if got := wiz.GetDataString("contextName"); got != tc.wantName {
				t.Errorf("context = %q, want %q", got, tc.wantName)
			}
			ks.assertNoUserRoutes(t)
		})
	}
}

// The whole wizard finishes with only an API key.
func TestSetup_WizardFinishesWithAPIKey(t *testing.T) {
	ks := newKeyServer(t, bothOrgs)
	resetGlobalState()
	t.Cleanup(resetGlobalState)
	configFile = writeEditConfig(t, ks.URL)
	out := captureOutput(t, func() {
		if err := runSetup(t.Context(), &setupFlags{apiURL: ks.URL, skipProbe: true}); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "Setup Complete!") || !strings.Contains(out, "Organization: Target Org") {
		t.Errorf("setup printed:\n%s", out)
	}
	ks.assertNoUserRoutes(t)
}
