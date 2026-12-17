package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/browser"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
)

func TestVerificationPage(t *testing.T) {
	for _, suffix := range []string{"", "-dev", "-staging"} {
		page, err := verificationPage("https://api" + suffix + ".stackeye.io/")
		if err != nil || page != "https://app"+suffix+".stackeye.io/cli-auth" {
			t.Error("wrong verification destination")
		}
	}
	for _, origin := range []string{"http://api.stackeye.io", "https://api.stackeye.io@evil.example", "https://api.stackeye.io.example", "https://api.stackeye.io/?callback=x", "https://api.stackeye.io:443", "https://api.stackeye.io#test"} {
		if _, err := BrowserLogin(Options{APIURL: origin}); err == nil {
			t.Error("untrusted API accepted")
		}
	}
}

func TestDeviceLogin(t *testing.T) {
	const page = "https://app.stackeye.io/cli-auth"
	secret := strings.Repeat("ab", 32)
	key := "se_" + strings.Repeat("c", 64)
	for _, scenario := range []string{"approved", "denied", "expired", "cancel", "wrong-site", "bad-code", "legacy", "bad-key"} {
		t.Run(scenario, func(t *testing.T) {
			polls := 0
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.RawQuery != "" {
					t.Error("unexpected legacy transport")
				}
				switch r.RequestURI {
				case "/v1/cli-auth/device":
					grant := client.CLIDeviceGrant{DeviceCode: secret, UserCode: "ABCD-2345", VerificationURI: page, Interval: 5, ExpiresIn: 900}
					if scenario == "wrong-site" {
						grant.VerificationURI = page + "?callback=evil"
					}
					if scenario == "bad-code" {
						grant.UserCode = secret
					}
					_ = json.NewEncoder(w).Encode(grant)
				case "/v1/cli-auth/status":
					polls++
					body, _ := io.ReadAll(r.Body)
					if string(body) != `{"device_code":"`+secret+`"}` {
						t.Error("bad claim body")
					}
					if scenario == "legacy" {
						http.Error(w, secret, http.StatusMethodNotAllowed)
						return
					}
					if scenario == "approved" && polls == 1 {
						w.WriteHeader(http.StatusTooManyRequests)
						return
					}
					if scenario == "approved" && polls == 2 {
						_ = json.NewEncoder(w).Encode(client.CLIAuthResponse{Status: "pending"})
						return
					}
					res := client.CLIAuthResponse{Status: client.CLIAuthStatus(scenario)}
					if scenario == "approved" || scenario == "bad-key" {
						res.Status = "approved"
						res.APIKey = key
						res.OrganizationID = "org"
						if scenario == "bad-key" {
							res.APIKey = "bad"
						}
					}
					_ = json.NewEncoder(w).Encode(res)
				default:
					t.Error("unexpected request")
				}
			}))
			defer server.Close()
			opened, prompted := 0, 0
			browser.SetOpener(func(url string) error {
				opened++
				if url != page {
					t.Error("unsafe browser URL")
				}
				return nil
			})
			defer browser.SetOpener(nil)
			opts := Options{OnUserCode: func(url, code string) {
				prompted++
				if url != page || code != "ABCD-2345" {
					t.Error("unsafe prompt")
				}
			}}
			var waits []int
			result, err := deviceLogin(t.Context(), opts, client.New("", server.URL, client.WithHTTPClient(server.Client())), page, func(ctx context.Context, d time.Duration) error {
				waits = append(waits, int(d.Seconds()))
				if len(waits) > 3 {
					t.Fatal("unexpected retry")
				}
				if scenario == "cancel" {
					return context.Canceled
				}
				return nil
			})
			server.Close()
			if scenario == "wrong-site" || scenario == "bad-code" {
				if opened != 0 || prompted != 0 || polls != 0 {
					t.Error("unsafe grant presented")
				}
			} else if opened != 1 || prompted != 1 {
				t.Error("expected one prompt")
			}
			if scenario == "approved" {
				if err != nil || result.APIKey != key || result.OrgID != "org" || !slices.Equal(waits, []int{5, 10, 10}) {
					t.Error("approval or backoff failed")
				}
			} else if err == nil || result != nil || strings.Contains(err.Error(), secret) || polls > 1 {
				t.Error("did not fail closed")
			}
		})
	}
}

func TestWaitCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(waitForPoll(ctx, time.Hour), context.Canceled) {
		t.Error("poll ignored cancellation")
	}
}
