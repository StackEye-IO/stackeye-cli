// Package auth handles interactive device authorization for the CLI.
package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/version"
	sdkauth "github.com/StackEye-IO/stackeye-go-sdk/auth"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
)

const (
	DefaultTimeout = 15 * time.Minute
	DefaultAPIURL  = client.DefaultBaseURL
)

// Options controls how the terminal presents the manual approval step.
type Options struct {
	Device        bool
	OnBrowserOpen func(string)
	APIURL        string
	Timeout       time.Duration
	OnUserCode    func(verificationURL, userCode string)
	OnWaiting     func()
}

// Result is private to the CLI until verification and storage.
type Result struct {
	APIKey  string
	OrgID   string
	OrgName string
}

// BrowserLogin works on a headless machine too. The user can open the same
// public verification page on another device and enter the short code.
func BrowserLogin(opts Options) (*Result, error) {
	return BrowserLoginWithContext(context.Background(), opts)
}

func BrowserLoginWithContext(ctx context.Context, opts Options) (*Result, error) {
	if opts.APIURL == "" {
		opts.APIURL = DefaultAPIURL
	}
	page, err := verificationPage(opts.APIURL)
	if err != nil {
		return nil, err
	}
	c := client.New("", opts.APIURL)
	if opts.Device {
		return deviceLogin(ctx, opts, c, page, waitForPoll)
	}
	return loopbackLogin(ctx, opts, c, page)
}

func waitForPoll(ctx context.Context, interval time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(interval):
		return nil
	}
}

func deviceLogin(ctx context.Context, opts Options, c *client.Client, page string, wait func(context.Context, time.Duration) error) (*Result, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	started := time.Now()
	grant, err := client.StartCLIDevice(ctx, c, "stackeye-cli/"+version.Version)
	if err != nil {
		return nil, fmt.Errorf("could not start device login: %w", err)
	}
	if grant.VerificationURI != page || !userCodePattern.MatchString(grant.UserCode) || grant.ExpiresIn > int(DefaultTimeout.Seconds()) {
		return nil, errors.New("unexpected device verification details")
	}
	ctx, expire := context.WithDeadline(ctx, started.Add(time.Duration(grant.ExpiresIn)*time.Second))
	defer expire()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	showApproval(opts, page, grant.UserCode)
	interval := time.Duration(grant.Interval) * time.Second
	for {
		if err := wait(ctx, interval); err != nil {
			return nil, err
		}
		response, err := client.AuthorizeCLI(ctx, c, grant.DeviceCode)
		if errors.Is(err, client.ErrRateLimited) {
			interval += 5 * time.Second
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("device poll failed, restart login: %w", err)
		}
		switch response.Status {
		case client.CLIAuthStatusPending:
			continue
		case client.CLIAuthStatusDenied:
			return nil, errors.New("device authorization denied")
		case client.CLIAuthStatusExpired:
			return nil, errors.New("device authorization expired")
		case client.CLIAuthStatusApproved:
			if !sdkauth.ValidateAPIKey(response.APIKey) || response.OrganizationID == "" {
				return nil, errors.New("invalid device credentials")
			}
			return &Result{APIKey: response.APIKey, OrgID: response.OrganizationID, OrgName: response.OrganizationName}, nil
		default:
			return nil, errors.New("unexpected device authorization status")
		}
	}
}
