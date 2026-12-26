package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// setup only accepts an HTTPS API address, so the end-to-end tests, whose mock
// API uses HTTP, can't cover the probe it creates. This calls that step itself.
func TestCreateNonInteractiveProbe_Owner(t *testing.T) {
	const serviceID = "5b0c9f0e-8a57-4c55-9a39-6b2f2c5d7e11"

	for _, tt := range []struct {
		name        string
		refuseProbe bool
		want        string // requests that change something, in order
	}{
		{"creates a service for the probe", false, "POST /v1/services, POST /v1/probes"},
		{"deletes that service when the probe is refused", true, "POST /v1/services, POST /v1/probes, DELETE /v1/services/" + serviceID},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var calls []string
			var probe map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					calls = append(calls, r.Method+" "+r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "GET /v1/services":
					_, _ = w.Write([]byte(`{"status":"success","data":{"services":[]}}`))
				case "POST /v1/services":
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"status":"success","data":{"service":{"id":"` + serviceID + `","name":"New"}}}`))
				case "POST /v1/probes":
					if err := json.NewDecoder(r.Body).Decode(&probe); err != nil {
						t.Errorf("probe request: %v", err)
					}
					if tt.refuseProbe {
						w.WriteHeader(http.StatusForbidden)
						_, _ = w.Write([]byte(`{"error":"plan_limit_exceeded","message":"limit reached"}`))
						return
					}
					w.WriteHeader(http.StatusCreated)
					_, _ = w.Write([]byte(`{"status":"success","data":{"id":"5b0c9f0e-8a57-4c55-9a39-6b2f2c5d7e12","name":"New"}}`))
				case "DELETE /v1/services/" + serviceID:
					w.WriteHeader(http.StatusNoContent)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			err := createNonInteractiveProbe(context.Background(),
				&setupFlags{apiURL: srv.URL, probeName: "New", probeURL: "https://example.com"}, "se_test")

			if (err != nil) != tt.refuseProbe {
				t.Fatalf("error = %v, want an error: %v", err, tt.refuseProbe)
			}
			if got := strings.Join(calls, ", "); got != tt.want {
				t.Errorf("requests = %s, want %s", got, tt.want)
			}
			if probe["service_id"] != serviceID || probe["device_id"] != nil {
				t.Errorf("probe owner = service %v, device %v, want only service %s", probe["service_id"], probe["device_id"], serviceID)
			}
		})
	}
}
