// Package cmd implements the CLI commands for StackEye.
package cmd

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/api"
	"github.com/StackEye-IO/stackeye-cli/internal/auth"
	cliconfig "github.com/StackEye-IO/stackeye-cli/internal/config"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/StackEye-IO/stackeye-go-sdk/config"
	"github.com/spf13/cobra"
)

// Authenticator abstracts the browser-based login so tests can inject fakes.
type Authenticator interface {
	Login(ctx context.Context, opts auth.Options) (*auth.Result, error)
}

// browserAuthenticator is the real implementation that calls auth.BrowserLoginWithContext.
type browserAuthenticator struct{}

func (browserAuthenticator) Login(ctx context.Context, opts auth.Options) (*auth.Result, error) {
	return auth.BrowserLoginWithContext(ctx, opts)
}

// defaultAuthenticator is the authenticator used by runLogin.
// Tests can replace this with a mock implementation.
var defaultAuthenticator Authenticator = browserAuthenticator{}

// loginFlags holds the command flags for the login command.
type loginFlags struct {
	device bool
	apiURL string
	debug  bool
}

// NewLoginCmd creates and returns the login command.
func NewLoginCmd() *cobra.Command {
	flags := &loginFlags{}

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate with your StackEye account",
		Long: `Authenticate with your StackEye account via the web browser.

This command opens your default web browser to the StackEye login page.
Review the organization and scopes before approving. Use --device on a
headless machine and enter the short code on another device.
After approval, the CLI receives and verifies the key directly from the API.

The API key is stored in ~/.config/stackeye/config.yaml with secure
permissions (0600). Use 'stackeye logout' to remove the stored credentials.

Examples:
  # Login to production StackEye
  stackeye login

  # Login to a specific environment
  stackeye login --api-url https://api-dev.stackeye.io`,
		// Override PersistentPreRunE to skip config loading.
		// The login command should work without a valid configuration.
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := validateCLIOrigin(flags.apiURL); err != nil {
				return err
			}
			return runLogin(cmd.Context(), flags)
		},
	}

	cmd.Flags().StringVar(&flags.apiURL, "api-url", auth.DefaultAPIURL, "StackEye API URL")
	cmd.Flags().BoolVar(&flags.device, "device", false, "Show a short approval code for use on another device")
	cmd.Flags().BoolVar(&flags.debug, "debug", false, "Enable debug logging for troubleshooting")

	return cmd
}

// validateCLIOrigin runs before debug output, saved-context prompts or
// credential transport. Loopback HTTP is reserved for the local callback.
// The interactive client also pins the supported StackEye destinations.
func validateCLIOrigin(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		(u.EscapedPath() != "" && u.EscapedPath() != "/") || strings.ContainsAny(raw, "?#") {
		return fmt.Errorf("use an HTTPS API origin without credentials, path, query or fragment")
	}
	return nil
}

// runLogin executes the login flow. Canceling ctx (Ctrl+C) stops it at any step.
func runLogin(ctx context.Context, flags *loginFlags) error {
	// Enable debug logging if requested
	if flags.debug {
		fmt.Println("Debug logging enabled")
	}

	apiURL := flags.apiURL
	if apiURL == "" {
		apiURL = auth.DefaultAPIURL
	}

	if flags.debug {
		fmt.Printf("[debug] Using API URL: %s\n", apiURL)
	}

	// Check if already authenticated to this API URL
	if err := checkExistingAuth(ctx, apiURL); err != nil {
		return err
	}

	// Perform browser-based login using the authenticator
	result, err := defaultAuthenticator.Login(ctx, auth.Options{
		Device:        flags.device,
		APIURL:        apiURL,
		Timeout:       auth.DefaultTimeout,
		OnBrowserOpen: announceBrowser,
		OnUserCode: func(url, code string) {
			fmt.Printf("Visit %s and enter %s to review this login.\n", url, code)
		},
		OnWaiting: func() {
			fmt.Println("Waiting for authentication...")

			fmt.Println()
		},
	})
	if err != nil {
		return fmt.Errorf("login failed: %w", err)
	}

	// Complete login (verify key, save config, print success)
	return completeLogin(ctx, apiURL, result.APIKey, result.OrgID, result.OrgName, flags.debug)
}

// announceBrowser says what to do when no page opens. Over SSH it may open on
// the other machine or not at all, and nothing fails.
func announceBrowser(string) {
	fmt.Println("Opening your browser. If no page opens on this computer, press Ctrl+C and run 'stackeye login --device'.")
}

// generateContextName creates a context name from the organization name and environment.
func generateContextName(orgName, apiURL string) string {
	// Sanitize org name for use as context name
	name := sanitizeContextName(orgName)

	// Determine environment suffix from API URL
	env := extractEnvironment(apiURL)
	if env != "" && env != "prod" {
		name = name + "-" + env
	}

	return name
}

// sanitizeContextName converts an organization name to a valid context name.
// Converts to lowercase, replaces spaces/special chars with hyphens.
func sanitizeContextName(name string) string {
	// Convert to lowercase
	name = strings.ToLower(name)

	// Replace spaces and underscores with hyphens
	name = strings.ReplaceAll(name, " ", "-")
	name = strings.ReplaceAll(name, "_", "-")

	// Remove any characters that aren't alphanumeric or hyphens
	re := regexp.MustCompile(`[^a-z0-9-]`)
	name = re.ReplaceAllString(name, "")

	// Remove consecutive hyphens
	re = regexp.MustCompile(`-+`)
	name = re.ReplaceAllString(name, "-")

	// Trim leading/trailing hyphens
	name = strings.Trim(name, "-")

	// If empty after sanitization, use default
	if name == "" {
		name = "default"
	}

	return name
}

// extractEnvironment extracts the environment from an API URL.
// Returns "dev", "stg", or "" for production.
func extractEnvironment(apiURL string) string {
	u, err := url.Parse(apiURL)
	if err != nil {
		return ""
	}

	host := u.Host

	// Check for common environment patterns. StackEye's real hostnames are
	// hyphenated (api-dev.stackeye.io, api-staging.stackeye.io) — *.stackeye.io
	// is a single-label wildcard that does not cover the dotted form
	// (api.dev.stackeye.io), so the dotted checks below are legacy/defensive
	// only and must not be removed without confirming no config still uses them.
	if strings.Contains(host, "-dev.") || strings.Contains(host, ".dev.") || strings.HasPrefix(host, "dev.") {
		return "dev"
	}
	if strings.Contains(host, "-stg.") || strings.Contains(host, ".stg.") || strings.HasPrefix(host, "stg.") {
		return "stg"
	}
	if strings.Contains(host, "-staging.") || strings.Contains(host, ".staging.") || strings.HasPrefix(host, "staging.") {
		return "stg"
	}

	// Production has no suffix
	return ""
}

// printLoginDebug writes the --debug diagnostics for completeLogin.
//
// It never writes any character of the API key: only its length and whether
// it carries the expected "se_" prefix. Debug output is routinely pasted into
// tickets and captured in CI logs, and even a 10-character prefix of an
// se_<64 hex> key discloses part of a live secret (stackeye-6568, CodeQL
// go/clear-text-logging).
func printLoginDebug(w io.Writer, apiURL, apiKey, orgID, orgName string) {
	fmt.Fprintf(w, "[debug] API URL: %s\n", apiURL)
	fmt.Fprintf(w, "[debug] API Key length: %d\n", len(apiKey))
	fmt.Fprintf(w, "[debug] API Key has se_ prefix: %t\n", strings.HasPrefix(apiKey, "se_"))
	fmt.Fprintf(w, "[debug] Org ID from claim: %s\n", orgID)
	fmt.Fprintf(w, "[debug] Org Name from claim: %s\n", orgName)
}

// newCredentialClient lets isolated command tests trust only their local
// verification server. Runtime clients use the standard SDK trust store.
var newCredentialClient = client.New

// completeLogin verifies the API key, saves the configuration, and prints success.
func completeLogin(ctx context.Context, apiURL, apiKey, orgID, orgName string, debug bool) error {
	// Verify API key works by calling /v1/cli-auth/verify
	// This endpoint works with API keys (unlike /v1/user/me which requires JWT)
	fmt.Print("Verifying credentials...")

	// Debug: show what we're about to verify
	if debug {
		fmt.Println()
		printLoginDebug(os.Stdout, apiURL, apiKey, orgID, orgName)
	}

	// Create client with verbosity options
	// Use global verbosity flag, or if local debug flag is set, use verbosity 6
	var opts []client.Option
	if GetVerbosity() > 0 {
		opts = api.GetClientOptions()
	} else if debug {
		// Local --debug flag is shorthand for --v=6
		opts = append(opts, client.WithVerbosity(6, os.Stderr))
	}
	c := newCredentialClient(apiKey, apiURL, opts...)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	verifyResp, err := client.VerifyCLICredentials(ctx, c)
	if err != nil {
		fmt.Println(" failed")
		return fmt.Errorf("failed to verify API key: %w", err)
	}
	fmt.Println(" done")

	if err := checkLoginOrganization(verifyResp, orgID); err != nil {
		return err
	}
	orgID, orgName = verifyResp.OrganizationID, verifyResp.OrganizationName

	// Fallback to "default" if still no org name
	if orgName == "" {
		orgName = "default"
	}

	// Generate context name
	contextName := generateContextName(orgName, apiURL)

	// Load or create config (--config, STACKEYE_CONFIG, or the default path)
	cfg, err := cliconfig.LoadFile()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	// Create new context
	newCtx := &config.Context{
		APIURL:           apiURL,
		OrganizationID:   orgID,
		OrganizationName: orgName,
		APIKey:           apiKey,
	}

	// Check if context already exists and handle naming conflicts
	existingContextName := contextName
	suffix := 1
	for {
		if _, err := cfg.GetContext(contextName); err != nil {
			// Context doesn't exist, we can use this name
			break
		}
		// Context exists, try with suffix
		suffix++
		contextName = fmt.Sprintf("%s-%d", existingContextName, suffix)
	}

	// Save context
	cfg.SetContext(contextName, newCtx)
	cfg.CurrentContext = contextName

	if err := cliconfig.SaveFile(cfg); err != nil {
		return fmt.Errorf("failed to save config: %w", err)
	}

	// Print success message
	fmt.Println()
	fmt.Printf("Successfully logged in!\n")
	fmt.Printf("  Organization: %s\n", orgName)
	fmt.Printf("  Context:      %s\n", contextName)
	fmt.Printf("  API URL:      %s\n", apiURL)
	fmt.Println()
	fmt.Println("Credentials saved to:", cliconfig.ConfigPath())

	return nil
}

// checkExistingAuth checks if user is already authenticated to this API URL.
// If so, prompts for confirmation before proceeding.
func checkExistingAuth(ctx context.Context, apiURL string) error {
	cfg, err := cliconfig.LoadFile()
	if err != nil {
		// No config or load error, proceed with login
		return nil
	}

	// Check if any context uses this API URL
	for name, saved := range cfg.Contexts {
		if saved.APIURL == apiURL && saved.APIKey != "" {
			fmt.Printf("You are already logged in to %s as context '%s'.\n", apiURL, name)
			fmt.Print("Do you want to create a new login? [y/N]: ")

			// Check if non-interactive mode
			if GetNoInput() {
				return fmt.Errorf("already logged in to %s (use --no-input=false to proceed interactively)", apiURL)
			}

			// Read user input
			response, err := readAnswer(ctx, os.Stdin)
			if err != nil {
				return err
			}

			if response != "y" && response != "yes" {
				return fmt.Errorf("login cancelled")
			}

			fmt.Println()
			break
		}
	}

	return nil
}

// readAnswer reads one word from in, or stops when ctx is canceled. The read
// itself cannot be interrupted, so it is left behind for the exiting process.
func readAnswer(ctx context.Context, in io.Reader) (string, error) {
	answer := make(chan string, 1)
	go func() {
		var response string
		_, _ = fmt.Fscanln(in, &response)
		answer <- strings.TrimSpace(strings.ToLower(response))
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case response := <-answer:
		return response, nil
	}
}

func checkLoginOrganization(v *client.CLIVerifyResponse, claimed string) error {
	if v == nil || !v.Valid || v.AuthType != "api_key" || strings.TrimSpace(v.OrganizationID) == "" || (claimed != "" && claimed != v.OrganizationID) {
		return fmt.Errorf("credential verification failed: invalid key or organization mismatch")
	}
	return nil
}
