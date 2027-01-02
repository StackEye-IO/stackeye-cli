// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-cli/internal/dryrun"
	"github.com/StackEye-IO/stackeye-cli/internal/output"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/spf13/cobra"
)

// probeUpdateTimeout is the maximum time to wait for the API response.
const probeUpdateTimeout = 30 * time.Second

// probeUpdateFlags holds the flag values for the probe update command.
// All fields are pointers to support partial updates (nil = not specified).
type probeUpdateFlags struct {
	// Basic configuration
	name            *string
	url             *string
	method          *string
	intervalSeconds *int
	timeoutSeconds  *int
	regions         []string // Empty slice means not specified
	regionsSet      bool     // Track if --regions was explicitly provided

	// HTTP configuration
	headers             *string
	body                *string
	expectedStatusCodes *string
	followRedirects     *bool
	maxRedirects        *int

	// Content validation
	keywordCheck     *string
	keywordCheckType *string
	jsonPathCheck    *string
	jsonPathExpected *string
	consequenceNote  *string

	// SSL
	sslCheckEnabled        *bool
	sslExpiryThresholdDays *int
}

// NewProbeUpdateCmd creates and returns the probe update subcommand.
func NewProbeUpdateCmd() *cobra.Command {
	flags := &probeUpdateFlags{}

	cmd := &cobra.Command{
		Use:               "update <id>",
		Short:             "Update an existing monitoring probe",
		ValidArgsFunction: ProbeCompletion(),
		Long: `Update an existing monitoring probe configuration.

Only the specified flags will be updated; all other fields remain unchanged.
This allows for partial updates without needing to specify the entire configuration.

The probe can be specified by UUID or by name. If the name matches multiple
probes, you'll be prompted to use the UUID instead.

Examples:
  # Update probe by name
  stackeye probe update "Production API" --name "New Name"

  # Update probe by UUID
  stackeye probe update 550e8400-e29b-41d4-a716-446655440000 --name "New Name"

  # Update check interval and timeout
  stackeye probe update "Production API" \
    --interval 120 --timeout 15

  # Update monitoring regions
  stackeye probe update "Production API" \
    --regions us-east-1,eu-west-1

  # Update URL and add keyword check
  stackeye probe update "Production API" \
    --url https://api.example.com/v2/health \
    --keyword-check "healthy" --keyword-check-type contains

  # Disable SSL monitoring
  stackeye probe update "Production API" \
    --ssl-check-enabled=false

  # Clear keyword check (set to empty)
  stackeye probe update "Production API" \
    --keyword-check ""`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			// Track which flags were explicitly set
			if cmd.Flags().Changed("regions") {
				flags.regionsSet = true
			}
			return runProbeUpdate(cmd, args[0], flags)
		},
	}

	registerProbeUpdateFlags(cmd, flags)

	return cmd
}

// registerProbeUpdateFlags wires probeUpdateFlags onto cmd's flag set. Split
// out from NewProbeUpdateCmd so tests can build an isolated *cobra.Command
// with production flag definitions and exercise buildUpdateProbeRequest's
// cmd.Flags().Changed() gating directly, without a live API client.
//
// All flags are optional for partial updates. Using custom functions to
// handle nil vs zero-value distinction.
func registerProbeUpdateFlags(cmd *cobra.Command, flags *probeUpdateFlags) {
	// Basic configuration flags
	cmd.Flags().StringVar(stringPtrVar(&flags.name), "name", "", "probe name")
	cmd.Flags().StringVar(stringPtrVar(&flags.url), "url", "", "target URL or host to monitor")
	cmd.Flags().StringVar(stringPtrVar(&flags.method), "method", "", "HTTP method: GET, POST, PUT, DELETE, PATCH, HEAD, OPTIONS")
	cmd.Flags().IntVar(intPtrVar(&flags.intervalSeconds), "interval", 0, "check interval in seconds, 15 to 300 (your plan sets the shortest)")
	cmd.Flags().IntVar(intPtrVar(&flags.timeoutSeconds), "timeout", 0, "request timeout in seconds (1-60)")
	cmd.Flags().StringSliceVar(&flags.regions, "regions", nil, "monitoring regions (comma-separated)")

	// HTTP configuration flags
	cmd.Flags().StringVar(stringPtrVar(&flags.headers), "headers", "", "custom headers as JSON object")
	cmd.Flags().StringVar(stringPtrVar(&flags.body), "body", "", "request body for POST/PUT methods")
	cmd.Flags().StringVar(stringPtrVar(&flags.expectedStatusCodes), "expected-status-codes", "", "expected HTTP status codes (comma-separated)")
	cmd.Flags().BoolVar(boolPtrVar(&flags.followRedirects), "follow-redirects", false, "follow HTTP redirects")
	cmd.Flags().IntVar(intPtrVar(&flags.maxRedirects), "max-redirects", 0, "maximum redirects to follow (0-20)")

	// Content validation flags
	cmd.Flags().StringVar(stringPtrVar(&flags.keywordCheck), "keyword-check", "", "keyword to search in response body (empty to clear)")
	cmd.Flags().StringVar(stringPtrVar(&flags.keywordCheckType), "keyword-check-type", "", "keyword check type: contains, not_contains")
	cmd.Flags().StringVar(stringPtrVar(&flags.jsonPathCheck), "json-path-check", "", "JSONPath expression to evaluate (empty to clear)")
	cmd.Flags().StringVar(stringPtrVar(&flags.jsonPathExpected), "json-path-expected", "", "expected value from JSONPath")
	cmd.Flags().StringVar(stringPtrVar(&flags.consequenceNote), "consequence-note", "", "operator-facing note appended to the down-alert message (empty to clear)")

	// SSL flags
	cmd.Flags().BoolVar(boolPtrVar(&flags.sslCheckEnabled), "ssl-check-enabled", false, "enable SSL certificate monitoring")
	cmd.Flags().IntVar(intPtrVar(&flags.sslExpiryThresholdDays), "ssl-expiry-threshold-days", 0, "alert when SSL expires within N days (1-365)")
}

// Helper functions to work with pointer flags
func stringPtrVar(p **string) *string {
	*p = new(string)
	return *p
}

func intPtrVar(p **int) *int {
	*p = new(int)
	return *p
}

func boolPtrVar(p **bool) *bool {
	*p = new(bool)
	return *p
}

// runProbeUpdate executes the probe update command logic.
// buildUpdateProbeRequest builds the update request from only the flags that
// were explicitly set (cmd.Flags().Changed), so an omitted flag never
// overwrites the existing value with a zero value. Returns an error if no
// update flags were provided, or if a provided flag fails validation.
func buildUpdateProbeRequest(cmd *cobra.Command, flags *probeUpdateFlags) (*client.UpdateProbeRequest, error) {
	req := &client.UpdateProbeRequest{}
	hasUpdates := false

	// Check each flag and add to request only if it was explicitly set
	if cmd.Flags().Changed("name") {
		if *flags.name == "" {
			return nil, fmt.Errorf("--name cannot be empty")
		}
		req.Name = flags.name
		hasUpdates = true
	}

	if cmd.Flags().Changed("url") {
		if *flags.url == "" {
			return nil, fmt.Errorf("--url cannot be empty")
		}
		if err := validateProbeURL(*flags.url); err != nil {
			return nil, err
		}
		req.URL = flags.url
		hasUpdates = true
	}

	if cmd.Flags().Changed("method") {
		upperMethod := strings.ToUpper(*flags.method)
		if err := validateHTTPMethod(upperMethod); err != nil {
			return nil, err
		}
		req.Method = &upperMethod
		hasUpdates = true
	}

	if cmd.Flags().Changed("interval") {
		if *flags.intervalSeconds == 0 {
			return nil, fmt.Errorf("--interval must be between %d and %d seconds, got 0", minProbeInterval, maxProbeInterval)
		}
		if err := checkProbeInterval("--interval", *flags.intervalSeconds); err != nil {
			return nil, err
		}
		req.IntervalSeconds = flags.intervalSeconds
		hasUpdates = true
	}

	if cmd.Flags().Changed("timeout") {
		if *flags.timeoutSeconds < 1 || *flags.timeoutSeconds > 60 {
			return nil, fmt.Errorf("--timeout must be between 1 and 60 seconds, got %d", *flags.timeoutSeconds)
		}
		timeoutMs := *flags.timeoutSeconds * 1000
		req.TimeoutMs = &timeoutMs
		hasUpdates = true
	}

	if flags.regionsSet {
		req.Regions = flags.regions
		// A monitor that runs in all regions ignores a list without this.
		if len(flags.regions) > 0 {
			mode := "specific"
			req.RegionMode = &mode
		}
		hasUpdates = true
	}

	if cmd.Flags().Changed("headers") {
		req.Headers = flags.headers
		hasUpdates = true
	}

	if cmd.Flags().Changed("body") {
		req.Body = flags.body
		hasUpdates = true
	}

	if cmd.Flags().Changed("expected-status-codes") {
		codes, err := parseStatusCodes(*flags.expectedStatusCodes)
		if err != nil {
			return nil, fmt.Errorf("invalid --expected-status-codes: %w", err)
		}
		req.ExpectedStatusCodes = codes
		hasUpdates = true
	}

	if cmd.Flags().Changed("follow-redirects") {
		req.FollowRedirects = flags.followRedirects
		hasUpdates = true
	}

	if cmd.Flags().Changed("max-redirects") {
		if *flags.maxRedirects < 0 || *flags.maxRedirects > 20 {
			return nil, fmt.Errorf("--max-redirects must be between 0 and 20, got %d", *flags.maxRedirects)
		}
		req.MaxRedirects = flags.maxRedirects
		hasUpdates = true
	}

	if cmd.Flags().Changed("keyword-check") {
		req.KeywordCheck = flags.keywordCheck
		hasUpdates = true
	}

	if cmd.Flags().Changed("keyword-check-type") {
		if err := validateKeywordCheckType(*flags.keywordCheckType); err != nil {
			return nil, err
		}
		req.KeywordCheckType = flags.keywordCheckType
		hasUpdates = true
	}

	if cmd.Flags().Changed("json-path-check") {
		req.JSONPathCheck = flags.jsonPathCheck
		hasUpdates = true
	}

	if cmd.Flags().Changed("json-path-expected") {
		req.JSONPathExpected = flags.jsonPathExpected
		hasUpdates = true
	}

	if cmd.Flags().Changed("consequence-note") {
		req.ConsequenceNote = flags.consequenceNote
		hasUpdates = true
	}

	if cmd.Flags().Changed("ssl-check-enabled") {
		req.SSLCheckEnabled = flags.sslCheckEnabled
		hasUpdates = true
	}

	if cmd.Flags().Changed("ssl-expiry-threshold-days") {
		if *flags.sslExpiryThresholdDays < 1 || *flags.sslExpiryThresholdDays > 365 {
			return nil, fmt.Errorf("--ssl-expiry-threshold-days must be between 1 and 365, got %d", *flags.sslExpiryThresholdDays)
		}
		req.SSLExpiryThresholdDays = flags.sslExpiryThresholdDays
		hasUpdates = true
	}

	// Require at least one update flag
	if !hasUpdates {
		return nil, fmt.Errorf("no update flags specified; use --help to see available options")
	}

	return req, nil
}

func runProbeUpdate(cmd *cobra.Command, idArg string, flags *probeUpdateFlags) error {
	// Build request with only the changed fields
	req, err := buildUpdateProbeRequest(cmd, flags)
	if err != nil {
		return err
	}

	// Dry-run check: print what would happen and exit without making API calls
	if GetDryRun() {
		details := []string{"Probe", idArg}
		if cmd.Flags().Changed("name") {
			details = append(details, "Name", *flags.name)
		}
		if cmd.Flags().Changed("url") {
			details = append(details, "URL", *flags.url)
		}
		if cmd.Flags().Changed("interval") {
			details = append(details, "Interval", fmt.Sprintf("%ds", *flags.intervalSeconds))
		}
		if cmd.Flags().Changed("timeout") {
			details = append(details, "Timeout", fmt.Sprintf("%ds", *flags.timeoutSeconds))
		}
		if flags.regionsSet {
			details = append(details, "Regions", strings.Join(flags.regions, ", "))
		}
		dryrun.PrintAction("update", "probe", details...)
		return nil
	}

	// Get authenticated API client
	apiClient, err := api.GetClient()
	if err != nil {
		return fmt.Errorf("failed to initialize API client: %w", err)
	}

	// Resolve probe ID (accepts UUID or name)
	probeID, err := ResolveProbeID(cmd.Context(), apiClient, idArg)
	if err != nil {
		return err
	}

	// Call SDK to update probe with timeout
	ctx, cancel := context.WithTimeout(cmd.Context(), probeUpdateTimeout)
	defer cancel()

	probe, err := client.UpdateProbe(ctx, apiClient, probeID, req)
	if err != nil {
		return fmt.Errorf("failed to update probe: %w", err)
	}

	// Print the updated probe using the configured output format
	return output.Print(probe)
}
