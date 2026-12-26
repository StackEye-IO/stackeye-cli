package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// --probe-id takes the ID or the full name. Part of a name never reaches
// another probe, because these commands silence alerts or publish a status.
func TestProbeIDFlag_TakesNames(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	var writes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Path == "/v1/probes" {
			probes := `{"id":"` + id + `","name":"Website"}`
			if !strings.Contains("website", strings.ToLower(r.URL.Query().Get("search"))) {
				probes = ""
			}
			_, _ = w.Write([]byte(`{"probes":[` + probes + `],"total":1}`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		writes = append(writes, r.Method+" "+r.URL.Path+" "+string(body))
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		out, _ := json.Marshal(map[string]any{"id": id, "organization_id": id, "created_by": id, "scope_type": "probe", "probe_id": id, "is_active": true})
		if strings.HasPrefix(r.URL.Path, "/v1/status-pages/") {
			out, _ = json.Marshal(map[string]any{"probe_id": id})
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(out)
	}))
	t.Cleanup(srv.Close)
	path := writeEditConfig(t, srv.URL)

	for name, args := range map[string][]string{
		"mute create":              {"mute", "create", "--scope", "probe", "--duration", "10"},
		"maintenance create":       {"maintenance", "create", "--name", "n", "--duration", "10"},
		"status-page add-probe":    {"status-page", "add-probe", "7"},
		"status-page remove-probe": {"status-page", "remove-probe", "7", "--yes"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, probe := range []string{id, "website"} {
				writes = nil
				var err error
				captureOutput(t, func() {
					err = runRootWithConfig(t, "flag", path, append(args[:len(args):len(args)], "--probe-id", probe)...)
				})
				if err != nil {
					t.Fatalf("--probe-id %s: %v", probe, err)
				}
				if len(writes) != 1 || !strings.Contains(writes[0], id) {
					t.Errorf("--probe-id %s sent %q, want one request with %s", probe, writes, id)
				}
			}
			for _, probe := range []string{"web", "missing"} {
				writes = nil
				err := runRootWithConfig(t, "flag", path, append(args[:len(args):len(args)], "--probe-id", probe)...)
				if err == nil || !strings.Contains(err.Error(), "not found") || len(writes) != 0 {
					t.Errorf("--probe-id %s = %v and sent %q, want \"not found\" and nothing sent", probe, err, writes)
				}
			}
		})
	}
}
