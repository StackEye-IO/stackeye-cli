// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/StackEye-IO/stackeye-go-sdk/client/admin"
)

// TestNewAdminWorkerKeyCreateCmd verifies that the worker-key create command is properly constructed.
func TestNewAdminWorkerKeyCreateCmd(t *testing.T) {
	cmd := NewAdminWorkerKeyCreateCmd()

	if cmd.Use != "create" {
		t.Errorf("expected Use='create', got %q", cmd.Use)
	}

	if cmd.Short == "" {
		t.Error("expected Short description to be set")
	}

	if cmd.Short != "Create a new worker key" {
		t.Errorf("expected Short='Create a new worker key', got %q", cmd.Short)
	}
}

// TestNewAdminWorkerKeyCreateCmd_Long verifies the Long description contains key information.
func TestNewAdminWorkerKeyCreateCmd_Long(t *testing.T) {
	cmd := NewAdminWorkerKeyCreateCmd()

	long := cmd.Long

	// Should contain key features
	features := []string{
		"worker key",
		"regional probe",
		"region",
		"authentication",
		"store it securely",
	}
	for _, feature := range features {
		if !strings.Contains(strings.ToLower(long), strings.ToLower(feature)) {
			t.Errorf("expected Long description to mention %q", feature)
		}
	}

	// Should have usage examples
	if !strings.Contains(long, "stackeye admin worker-key create") {
		t.Error("expected Long description to contain example commands")
	}

	// Should mention region flag
	if !strings.Contains(long, "--region") {
		t.Error("expected Long description to mention --region flag")
	}

	// Should mention name flag
	if !strings.Contains(long, "--name") {
		t.Error("expected Long description to mention --name flag")
	}
}

// TestNewAdminWorkerKeyCreateCmd_RunEIsSet verifies that RunE is properly configured.
func TestNewAdminWorkerKeyCreateCmd_RunEIsSet(t *testing.T) {
	cmd := NewAdminWorkerKeyCreateCmd()

	if cmd.RunE == nil {
		t.Error("expected RunE to be set")
	}
}

// TestNewAdminWorkerKeyCreateCmd_RegionFlag verifies that the region flag is registered and required.
func TestNewAdminWorkerKeyCreateCmd_RegionFlag(t *testing.T) {
	cmd := NewAdminWorkerKeyCreateCmd()

	flag := cmd.Flags().Lookup("region")
	if flag == nil {
		t.Fatal("expected --region flag to be registered")
	}

	if flag.Shorthand != "r" {
		t.Errorf("expected region flag shorthand to be 'r', got %q", flag.Shorthand)
	}

	// Check flag usage contains description
	if flag.Usage == "" {
		t.Error("expected region flag to have a usage description")
	}

	// Verify required flag annotation
	// Note: cobra doesn't expose required annotations easily in tests,
	// but we can verify the flag is registered
}

// TestNewAdminWorkerKeyCreateCmd_NameFlag verifies that the name flag is registered.
func TestNewAdminWorkerKeyCreateCmd_NameFlag(t *testing.T) {
	cmd := NewAdminWorkerKeyCreateCmd()

	flag := cmd.Flags().Lookup("name")
	if flag == nil {
		t.Fatal("expected --name flag to be registered")
	}

	if flag.Shorthand != "n" {
		t.Errorf("expected name flag shorthand to be 'n', got %q", flag.Shorthand)
	}

	// Check flag usage contains description
	if flag.Usage == "" {
		t.Error("expected name flag to have a usage description")
	}

	// stackeye-7201: M2M keys have no display name, so --name is kept for
	// compatibility but deprecated (cobra warns and hides it from help).
	if flag.Deprecated == "" {
		t.Error("expected --name flag to be marked deprecated")
	}

	// A deprecated flag must still parse so existing scripts keep working.
	if err := cmd.ParseFlags([]string{"--region", "nyc3", "--name", "Legacy Name"}); err != nil {
		t.Fatalf("expected --name to still parse, got %v", err)
	}
}

// TestCreateWorkerKey_UsesM2MKeyEndpoint verifies that worker-key create mints
// a regional M2M key through POST /v1/admin/m2m-keys instead of the retired
// POST /v1/admin/worker-keys endpoint (stackeye-7201).
func TestCreateWorkerKey_UsesM2MKeyEndpoint(t *testing.T) {
	var gotMethod, gotPath string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"status":"success","data":{"id":"550e8400-e29b-41d4-a716-446655440000","region":"nyc3","key_prefix":"se_m2m_nyc3","key_type":"m2m","key":"se_m2m_nyc3_plaintext","is_active":true,"created_at":"2026-12-14T10:00:00Z"}}`))
	}))
	defer server.Close()

	c := client.New("test-api-key", server.URL, client.WithHTTPClient(server.Client()))

	response, err := createWorkerKey(context.Background(), c, "nyc3")
	if err != nil {
		t.Fatalf("createWorkerKey returned error: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Errorf("expected POST, got %s", gotMethod)
	}
	if gotPath != "/v1/admin/m2m-keys" {
		t.Errorf("expected POST /v1/admin/m2m-keys, got %s", gotPath)
	}
	if gotBody["region"] != "nyc3" {
		t.Errorf("expected request region nyc3, got %v", gotBody["region"])
	}
	if _, ok := gotBody["name"]; ok {
		t.Errorf("expected no name in the M2M key request, got %v", gotBody["name"])
	}

	if response.Data.Key != "se_m2m_nyc3_plaintext" {
		t.Errorf("expected plaintext key in response, got %q", response.Data.Key)
	}
	if response.Data.Region != "nyc3" || response.Data.KeyType != "m2m" {
		t.Errorf("unexpected key data: region=%q type=%q", response.Data.Region, response.Data.KeyType)
	}
}

// TestNewAdminWorkerKeyCreateCmd_RejectsBlankRegion verifies that an empty or
// whitespace-only --region fails before the dry-run and the API call. cobra's
// MarkFlagRequired only checks that the flag was passed, and a blank region
// would otherwise mint a global M2M key (stackeye-7201).
func TestNewAdminWorkerKeyCreateCmd_RejectsBlankRegion(t *testing.T) {
	for _, arg := range []string{"--region=", "--region=   "} {
		t.Run(arg, func(t *testing.T) {
			cmd := NewAdminWorkerKeyCreateCmd()
			cmd.SetArgs([]string{arg})
			cmd.SilenceUsage = true
			cmd.SilenceErrors = true

			err := cmd.Execute()
			if err == nil {
				t.Fatal("expected an error for a blank --region")
			}
			// The validation error, not an API-client error, proves the
			// command stopped before api.GetClient and any request.
			if !strings.Contains(err.Error(), "--region must not be empty") {
				t.Errorf("expected blank-region validation error, got %v", err)
			}
		})
	}
}

// TestCreateWorkerKey_RejectsBlankRegion verifies that createWorkerKey never
// sends a request with a blank region, whose omitempty body ({}) the API would
// read as a global key.
func TestCreateWorkerKey_RejectsBlankRegion(t *testing.T) {
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	c := client.New("test-api-key", server.URL, client.WithHTTPClient(server.Client()))

	for _, region := range []string{"", "  \t"} {
		if _, err := createWorkerKey(context.Background(), c, region); err == nil {
			t.Errorf("expected an error for region %q", region)
		}
	}
	if requests != 0 {
		t.Errorf("expected no request for a blank region, got %d", requests)
	}
}

// TestCreateWorkerKey_TrimsRegion verifies that surrounding whitespace is not
// sent to the API.
func TestCreateWorkerKey_TrimsRegion(t *testing.T) {
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"status":"success","data":{"id":"550e8400-e29b-41d4-a716-446655440000","region":"fra1","key_prefix":"se_m2m_fra1","key_type":"m2m","key":"se_m2m_fra1_plaintext","is_active":true,"created_at":"2026-12-14T10:00:00Z"}}`))
	}))
	defer server.Close()

	c := client.New("test-api-key", server.URL, client.WithHTTPClient(server.Client()))

	if _, err := createWorkerKey(context.Background(), c, " fra1 "); err != nil {
		t.Fatalf("createWorkerKey returned error: %v", err)
	}
	if gotBody["region"] != "fra1" {
		t.Errorf("expected trimmed region fra1, got %v", gotBody["region"])
	}
}

// TestCreateWorkerKey_PropagatesAPIError verifies that an API failure surfaces
// as a worker-key creation error.
func TestCreateWorkerKey_PropagatesAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"forbidden","message":"Platform admin role required"}`))
	}))
	defer server.Close()

	c := client.New("test-api-key", server.URL, client.WithHTTPClient(server.Client()))

	_, err := createWorkerKey(context.Background(), c, "nyc3")
	if err == nil {
		t.Fatal("expected an error for a 403 response")
	}
	if !strings.Contains(err.Error(), "failed to create worker key") {
		t.Errorf("expected wrapped worker-key error, got %v", err)
	}
}

// TestTruncateWorkerKeyField verifies worker key field truncation.
func TestTruncateWorkerKeyField(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		maxLen   int
		expected string
	}{
		{"shorter than max", "hello", 10, "hello"},
		{"exact length", "hello", 5, "hello"},
		{"longer truncated", "hello world", 8, "hello..."},
		{"very short max", "hello", 3, "hel"},
		{"empty string", "", 10, ""},
		{"single char max", "hello", 1, "h"},
		{"uuid length", "550e8400-e29b-41d4-a716-446655440000", 36, "550e8400-e29b-41d4-a716-446655440000"},
		{"uuid truncated", "550e8400-e29b-41d4-a716-446655440000", 20, "550e8400-e29b-41d..."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := truncateWorkerKeyField(tt.input, tt.maxLen)
			if result != tt.expected {
				t.Errorf("truncateWorkerKeyField(%q, %d) = %q, want %q", tt.input, tt.maxLen, result, tt.expected)
			}
		})
	}
}

// TestFormatWorkerKeyTime verifies worker key time formatting.
func TestFormatWorkerKeyTime(t *testing.T) {
	tests := []struct {
		name     string
		input    time.Time
		contains string
	}{
		{"zero time", time.Time{}, "Unknown"},
		{"valid time", time.Date(2026, 1, 15, 10, 30, 0, 0, time.UTC), "2026-01-15"},
		{"with timezone", time.Date(2026, 6, 1, 14, 0, 0, 0, time.UTC), "2026-06-01 14:00:00"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := formatWorkerKeyTime(tt.input)
			if !strings.Contains(result, tt.contains) {
				t.Errorf("formatWorkerKeyTime(%v) = %q, expected to contain %q", tt.input, result, tt.contains)
			}
		})
	}
}

// TestPrintWorkerKeyCreated_DoesNotPanic verifies that printWorkerKeyCreated doesn't panic with various inputs.
func TestPrintWorkerKeyCreated_DoesNotPanic(t *testing.T) {
	now := time.Now()

	tests := []struct {
		name     string
		response *admin.CreateM2MKeyResponse
	}{
		{
			name: "minimal response",
			response: &admin.CreateM2MKeyResponse{
				Status: "success",
				Data: admin.M2MKey{
					ID:        "550e8400-e29b-41d4-a716-446655440000",
					Region:    "nyc3",
					KeyPrefix: "se_m2m_nyc3_abc12345",
					KeyType:   "m2m",
					Key:       "se_m2m_nyc3_abc12345_fulllongkeyvalue",
					IsActive:  true,
					CreatedAt: now,
				},
			},
		},
		{
			name: "with all fields",
			response: &admin.CreateM2MKeyResponse{
				Status: "success",
				Data: admin.M2MKey{
					ID:         "550e8400-e29b-41d4-a716-446655440001",
					Region:     "lon1",
					KeyPrefix:  "se_m2m_lon1_xyz98765",
					KeyType:    "m2m",
					Key:        "se_m2m_lon1_xyz98765_anotherfulllongkeyvalue",
					IsActive:   true,
					LastSeenAt: &now,
					CreatedAt:  now,
				},
			},
		},
		{
			name: "with very long key",
			response: &admin.CreateM2MKeyResponse{
				Status: "success",
				Data: admin.M2MKey{
					ID:        "550e8400-e29b-41d4-a716-446655440002",
					Region:    "fra1",
					KeyPrefix: "se_m2m_fra1_longlonglonglonglongprefix12345",
					KeyType:   "m2m",
					Key:       "se_m2m_fra1_longlonglonglonglongprefix12345_verylongkeyvaluethatexceedsnormallength1234567890abcdefghijklmnop",
					IsActive:  true,
					CreatedAt: now,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("printWorkerKeyCreated panicked: %v", r)
				}
			}()
			printWorkerKeyCreated(tt.response)
		})
	}
}

// TestNewAdminWorkerKeyCmd verifies that the worker-key parent command is properly constructed.
func TestNewAdminWorkerKeyCmd(t *testing.T) {
	cmd := NewAdminWorkerKeyCmd()

	if cmd.Use != "worker-key" {
		t.Errorf("expected Use='worker-key', got %q", cmd.Use)
	}

	if cmd.Short == "" {
		t.Error("expected Short description to be set")
	}
}

// TestNewAdminWorkerKeyCmd_Aliases verifies that aliases are set correctly.
func TestNewAdminWorkerKeyCmd_Aliases(t *testing.T) {
	cmd := NewAdminWorkerKeyCmd()

	if len(cmd.Aliases) == 0 {
		t.Error("expected aliases to be set")
	}

	// Should have "wk" alias
	foundWK := false
	for _, alias := range cmd.Aliases {
		if alias == "wk" {
			foundWK = true
			break
		}
	}
	if !foundWK {
		t.Error("expected 'wk' alias")
	}
}

// TestNewAdminWorkerKeyCmd_HasCreateSubcommand verifies that create subcommand is registered.
func TestNewAdminWorkerKeyCmd_HasCreateSubcommand(t *testing.T) {
	cmd := NewAdminWorkerKeyCmd()

	subcommands := cmd.Commands()
	if len(subcommands) == 0 {
		t.Error("expected worker-key command to have at least 1 subcommand (create)")
	}

	// Verify create subcommand is registered
	found := false
	for _, sub := range subcommands {
		if sub.Use == "create" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected 'create' subcommand to be registered")
	}
}

// TestNewAdminCmd verifies that the admin parent command is properly constructed.
func TestNewAdminCmd(t *testing.T) {
	cmd := NewAdminCmd()

	if cmd.Use != "admin" {
		t.Errorf("expected Use='admin', got %q", cmd.Use)
	}

	if cmd.Short == "" {
		t.Error("expected Short description to be set")
	}
}

// TestNewAdminCmd_Aliases verifies that aliases are set correctly.
func TestNewAdminCmd_Aliases(t *testing.T) {
	cmd := NewAdminCmd()

	if len(cmd.Aliases) == 0 {
		t.Error("expected aliases to be set")
	}

	// Should have "adm" alias
	foundAdm := false
	for _, alias := range cmd.Aliases {
		if alias == "adm" {
			foundAdm = true
			break
		}
	}
	if !foundAdm {
		t.Error("expected 'adm' alias")
	}
}

// TestNewAdminCmd_HasWorkerKeySubcommand verifies that worker-key subcommand is registered.
func TestNewAdminCmd_HasWorkerKeySubcommand(t *testing.T) {
	cmd := NewAdminCmd()

	subcommands := cmd.Commands()
	if len(subcommands) == 0 {
		t.Error("expected admin command to have at least 1 subcommand (worker-key)")
	}

	// Verify worker-key subcommand is registered
	found := false
	for _, sub := range subcommands {
		if sub.Use == "worker-key" {
			found = true
			break
		}
	}
	if !found {
		t.Error("expected 'worker-key' subcommand to be registered")
	}
}
