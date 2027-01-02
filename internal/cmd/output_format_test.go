package cmd

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/StackEye-IO/stackeye-go-sdk/config"
)

// These commands choose between a table and JSON themselves, and used to print
// the table whatever --output said.
func TestJSONOutput(t *testing.T) {
	const id = "2f6d0c1e-3f0e-4c5e-9a53-0d6a5d0c9b11"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"` + id + `","name":"ci"}`))
	}))
	t.Cleanup(server.Close)
	t.Setenv("STACKEYE_API_KEY", "se_env")
	t.Setenv("STACKEYE_API_URL", server.URL)

	original := loadedConfig
	t.Cleanup(func() { loadedConfig = original })
	loadedConfig = config.NewConfig()
	loadedConfig.Preferences = &config.Preferences{OutputFormat: "json"}

	for name, run := range map[string]func() error{
		"api-key create":  func() error { return runAPIKeyCreate(t.Context(), &apiKeyCreateFlags{name: "ci"}) },
		"probe deps list": func() error { return runProbeDepsListCmd(t.Context(), id) },
		"probe deps tree": func() error { return runProbeDepsTreeCmd(t.Context(), id, "", true) },
	} {
		t.Run(name, func(t *testing.T) {
			got := captureOutput(t, func() {
				if err := run(); err != nil {
					t.Error(err)
				}
			})
			if !json.Valid([]byte(got)) {
				t.Fatalf("output is not JSON:\n%s", got)
			}
		})
	}
}

// captureOutput returns what run prints on standard output.
func captureOutput(t *testing.T, run func()) string {
	t.Helper()
	stdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() { os.Stdout = stdout }()
	run()
	_ = w.Close()
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}
