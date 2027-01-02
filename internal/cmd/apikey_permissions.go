package cmd

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

const apiKeyPermissionsHelp = "comma-separated permissions as resource:action (e.g., probes:read,probes:write); without any, the key can do almost nothing"

// apiKeyPermission matches resource:action, resource:* and *.
var apiKeyPermission = regexp.MustCompile(`^(\*|[a-z][a-z_-]*:([a-z][a-z_-]*|\*))$`)

// apiKeyPermissionSwapped matches action:resource, a common slip.
var apiKeyPermissionSwapped = regexp.MustCompile(`^(read|write|delete|admin|annotate):`)

// apiKeyPermissionsJSON turns "probes:read,probes:write" into the JSON object
// the API expects, {"probes:read":true,"probes:write":true}. The API decides
// which permissions exist and which ones the caller may grant.
func apiKeyPermissionsJSON(list string) (string, error) {
	if strings.TrimSpace(list) == "" {
		return "", nil
	}
	permissions := map[string]bool{}
	for _, p := range strings.Split(list, ",") {
		p = strings.TrimSpace(p)
		if !apiKeyPermission.MatchString(p) || apiKeyPermissionSwapped.MatchString(p) {
			return "", fmt.Errorf("invalid --permissions value %q: use resource:action, for example probes:read,alerts:read", p)
		}
		permissions[p] = true
	}
	data, err := json.Marshal(permissions)
	return string(data), err
}
