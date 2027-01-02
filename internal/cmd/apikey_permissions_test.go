package cmd

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyPermissionsJSON(t *testing.T) {
	for list, want := range map[string]string{
		"":                                 "",
		"probes:read":                      `{"probes:read":true}`,
		"probes:write, status-pages:write": `{"probes:write":true,"status-pages:write":true}`,
		"alerts:annotate,probes:admin":     `{"alerts:annotate":true,"probes:admin":true}`,
		"api_keys:read,probes:*,*":         `{"*":true,"api_keys:read":true,"probes:*":true}`,
	} {
		got, err := apiKeyPermissionsJSON(list)
		require.NoError(t, err, list)
		assert.Equal(t, want, got, list)
	}
	for _, list := range []string{"read:probes", "probes", "probes:read,", "probes:", "probes:Read", `{"probes:read":true}`} {
		_, err := apiKeyPermissionsJSON(list)
		assert.ErrorContains(t, err, "use resource:action", list)
	}
}

func TestRunAPIKeyCreate_RefusesUnknownForm(t *testing.T) {
	err := runAPIKeyCreate(context.Background(), &apiKeyCreateFlags{name: "CI", permissions: "read:probes"})
	assert.ErrorContains(t, err, "use resource:action")
}
