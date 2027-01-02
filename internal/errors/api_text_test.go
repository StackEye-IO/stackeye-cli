package errors

import (
	"strings"
	"testing"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
)

func TestHandleError_ExplainsRefusals(t *testing.T) {
	const login, website = "stackeye login", "website"
	for _, tc := range []struct {
		name          string
		status        int
		code, message string
		want          []string
		wantNot       []string
	}{
		{"key refused", 401, "invalid_api_key", "Invalid or expired API key", []string{"Error: Invalid or expired API key\n", login}, nil},
		{"no key", 401, "missing_authorization", "Authorization header is required", []string{"Authorization header is required", login}, nil},
		{"401 without a reason", 401, "unauthorized", unknownAPIMessage, []string{"Authentication required.", login}, []string{unknownAPIMessage}},
		{"401 with a good key", 401, "unauthorized", "User context not found", []string{"Error: User context not found\n"}, []string{login}},
		{"access needs a website key", 403, "insufficient_permissions", "Missing required permission: org:write", []string{"Missing required permission: org:write", website, "set-key"}, []string{login}},
		{"everyday permission", 403, "insufficient_permissions", "Missing required permission: labels:write", []string{"labels:write", login, website}, nil},
		{"team list with an older login", 403, "insufficient_permissions", "Missing required permission: org:read", []string{"org:read", "Sign in again", login, website}, nil},
		{"enrollment-key list with an older login", 403, "insufficient_permissions", "Missing required permission: stations:read", []string{"stations:read", "Sign in again", login, website}, nil},
		{"login never changes stations", 403, "insufficient_permissions", "Missing required permission: stations:write", []string{website}, []string{login}},
		{"login never pays", 403, "insufficient_permissions", "Missing required permission: billing:write", []string{website}, []string{login}},
		{"needs a session", 403, "jwt_required", "This action requires an authenticated user session (not an API key)", []string{"user session", website}, []string{login}},
		{"other refusal", 403, "forbidden", "Only a signed-in owner or admin can invite an admin.", []string{"Permission denied: Only a signed-in owner or admin can invite an admin."}, []string{login}},
		{"403 without a reason", 403, "forbidden", unknownAPIMessage, []string{"Permission denied."}, []string{unknownAPIMessage}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf := setupTest()
			HandleError(&client.APIError{StatusCode: tc.status, Code: client.ErrorCode(tc.code), Message: tc.message})
			for _, s := range tc.want {
				if !strings.Contains(buf.String(), s) {
					t.Errorf("output lacks %q:\n%s", s, buf.String())
				}
			}
			for _, s := range tc.wantNot {
				if strings.Contains(buf.String(), s) {
					t.Errorf("output should not say %q:\n%s", s, buf.String())
				}
			}
		})
	}
}

// Text from the API reaches the terminal as one plain line, never with a key.
func TestHandleError_APITextIsPlainAndHidesKeys(t *testing.T) {
	key := "se_" + strings.Repeat("0a", 32)
	hostile := "Bad\x1b[31m key\x07\r\nError: fake " + key + " \u202eevil\u200b \x9b2J se_\x00" + key[3:]
	for _, status := range []int{400, 401, 402, 403, 404, 418} {
		buf := setupTest()
		HandleError(&client.APIError{StatusCode: status, Code: "x", Message: hostile})
		out := buf.String()
		if strings.Contains(out, key[3:]) {
			t.Errorf("status %d prints the key: %q", status, out)
		}
		if strings.ContainsAny(out, "\x00\x07\x1b\r\u009b\u202e\u200b") || strings.Contains(out, "\nError: fake") {
			t.Errorf("status %d prints control characters or a second line: %q", status, out)
		}
		if !strings.Contains(out, "[API key]") {
			t.Errorf("status %d does not show the reason: %q", status, out)
		}
	}
	if got := apiText(strings.Repeat("é", 1000)); len([]rune(got)) != maxAPIText+3 {
		t.Errorf("long text has %d characters", len([]rune(got)))
	}
}
