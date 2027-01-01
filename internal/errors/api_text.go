package errors

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/StackEye-IO/stackeye-go-sdk/client"
)

// maxAPIText keeps a broken or hostile answer from filling the terminal.
const maxAPIText = 300

// unknownAPIMessage is what the SDK fills in when the API gave no message.
const unknownAPIMessage = "An unknown error occurred"

const missingPermission = "Missing required permission: "

var apiKeyPattern = regexp.MustCompile(`(?i)\bse_\w{6,}`)

// apiText makes text from the API safe to print: one line without control or
// invisible formatting characters, and never an API key.
func apiText(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	s = apiKeyPattern.ReplaceAllString(s, "[API key]")
	if r := []rune(s); len(r) > maxAPIText {
		s = string(r[:maxAPIText]) + "..."
	}
	return s
}

// apiReason is the reason the API gave, or "" when it gave none.
func apiReason(e *client.APIError) string {
	if e.Message == unknownAPIMessage {
		return ""
	}
	return apiText(e.Message)
}

// keyRefused reports whether a 401 is about the key itself, so that signing in
// again helps. With a good key the API also answers 401 when a route needs
// something the key does not carry.
func keyRefused(e *client.APIError) bool {
	switch strings.ToLower(string(e.Code)) {
	case "invalid_api_key", "expired_token", "invalid_token", "token_revoked", "session_invalid",
		"missing_authorization", "invalid_authorization", "missing_token":
		return true
	}
	return apiReason(e) == ""
}

// loginPermissions are the kinds of permission that 'stackeye login' hands out.
// The others give access to people or machines and need a key made on the website.
var loginPermissions = map[string]bool{
	"alerts": true, "billing": true, "channels": true, "groups": true, "labels": true,
	"probes": true, "results": true, "status-pages": true,
}

// loginReadPermissions are handed out by 'stackeye login' for reading only, for
// 'team list' and 'enrollment-key list'. Logins from before lack them.
var loginReadPermissions = map[string]bool{"org:read": true, "stations:read": true}

func forbiddenHint(e *client.APIError, reason string) string {
	if strings.EqualFold(string(e.Code), "jwt_required") {
		return GetSuggestion("jwt_required")
	}
	permission, ok := strings.CutPrefix(reason, missingPermission)
	if !ok {
		return GetSuggestion("forbidden")
	}
	if loginReadPermissions[permission] {
		return GetSuggestion("login_again")
	}
	kind, _, _ := strings.Cut(permission, ":")
	if loginPermissions[kind] && permission != "billing:write" {
		return GetSuggestion("missing_login_permission")
	}
	return GetSuggestion("missing_permission")
}
