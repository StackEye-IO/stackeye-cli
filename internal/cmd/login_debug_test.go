package cmd

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

// Package-level isolation comes from TestMain in main_test.go
// (testutil.RunIsolated).

// TestPrintLoginDebug_NeverWritesKeyMaterial is the stackeye-6568 regression
// for CodeQL go/clear-text-logging: --debug used to print the first 10
// characters of the API key, and the whole key when it was 10 characters or
// shorter.
func TestPrintLoginDebug_NeverWritesKeyMaterial(t *testing.T) {
	tests := []struct {
		name       string
		apiKey     string
		wantPrefix bool
	}{
		{
			name:       "full-length se_ key",
			apiKey:     "se_" + strings.Repeat("a1b2c3d4", 8),
			wantPrefix: true,
		},
		{name: "short key", apiKey: "se_x9z", wantPrefix: true},
		{name: "short key without prefix", apiKey: "q7w8e9", wantPrefix: false},
		{name: "empty key", apiKey: "", wantPrefix: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			printLoginDebug(&buf, "https://api.example.test", tt.apiKey, "org-id-1", "Org One")
			out := buf.String()

			// No secret character of the key may appear. Strip the public
			// "se_" marker first so the check is on the secret part only.
			secret := strings.TrimPrefix(tt.apiKey, "se_")
			for i := 0; i+3 <= len(secret); i++ {
				if sub := secret[i : i+3]; strings.Contains(out, sub) {
					t.Fatalf("debug output contains key substring %q:\n%s", sub, out)
				}
			}
			if tt.apiKey != "" && strings.Contains(out, tt.apiKey) {
				t.Fatalf("debug output contains the whole key:\n%s", out)
			}

			for _, want := range []string{
				"[debug] API URL: https://api.example.test\n",
				"[debug] API Key length: " + strconv.Itoa(len(tt.apiKey)) + "\n",
				"[debug] Org ID from callback: org-id-1\n",
				"[debug] Org Name from callback: Org One\n",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("debug output missing %q:\n%s", want, out)
				}
			}
			wantPrefixLine := "[debug] API Key has se_ prefix: false\n"
			if tt.wantPrefix {
				wantPrefixLine = "[debug] API Key has se_ prefix: true\n"
			}
			if !strings.Contains(out, wantPrefixLine) {
				t.Errorf("debug output missing %q:\n%s", wantPrefixLine, out)
			}
		})
	}
}
