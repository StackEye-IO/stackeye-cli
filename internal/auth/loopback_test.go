package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/browser"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
)

func TestStrictCallback(t *testing.T) {
	state, code := loginNonce(), loginNonce()
	host := "127.0.0.1:1234"
	ch := make(chan string, 1)
	handler := callbackHandler(host, state, ch)
	valid := "/callback?code=" + code + "&state=" + state
	for _, bad := range []string{"?api_key=marker", valid + "&state=" + state, valid + "&code=" + code, valid + "&api_key=x", valid + "x", "/other" + valid, strings.Replace(valid, "callback", "%63allback", 1), strings.Replace(valid, code, "bad", 1), "host", "peer", "method"} {
		path := bad
		if !strings.HasPrefix(path, "/") {
			path = valid
		}
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "127.0.0.1:49821"
		r.Host = host
		switch bad {
		case "host":
			r.Host = "localhost:1234"
		case "peer":
			r.RemoteAddr = "192.0.2.1:2345"
		case "method":
			r.Method = http.MethodPost
		case "?api_key=marker":
			r.URL.RawQuery = "api_key=marker"
		}
		rec := httptest.NewRecorder()
		handler(rec, r)
		if rec.Code != 400 || len(ch) != 0 || rec.Header().Get("Cache-Control") != "private, no-store" || strings.Contains(rec.Body.String(), code) {
			t.Error("accepted or reflected unrelated callback")
		}
	}
}

func TestLoopbackEndToEnd(t *testing.T) {
	const id = "c46236d6-432b-4b7f-9b4f-45282614a101"
	const page = "https://app.stackeye.io/cli-auth"
	code := loginNonce()
	started := make(chan client.CLILoopbackStart, 1)
	var binding client.CLILoopbackStart
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Error("unexpected method")
		}
		switch r.RequestURI {
		case "/v2/cli-auth/start":
			var start client.CLILoopbackStart
			if err := json.NewDecoder(r.Body).Decode(&start); err != nil || start.CodeChallengeMethod != "S256" {
				t.Error("invalid start")
			}
			binding = start
			started <- start
			_ = json.NewEncoder(w).Encode(map[string]string{"request_id": id})
		case "/v2/cli-auth/exchange":
			var claim client.CLILoopbackExchange
			if json.NewDecoder(r.Body).Decode(&claim) != nil {
				t.Error("invalid claim")
			}
			digest := sha256.Sum256([]byte(claim.CodeVerifier))
			if claim.State != binding.State || claim.Code != code || claim.Callback != binding.Callback || claim.State == claim.CodeVerifier || base64.RawURLEncoding.EncodeToString(digest[:]) != binding.CodeChallenge {
				t.Error("unbound claim")
			}
			_ = json.NewEncoder(w).Encode(client.CLIKey{APIKey: "se_" + strings.Repeat("a", 64), OrganizationID: "org"})
		default:
			t.Error("unexpected route")
		}
	}))
	defer srv.Close()
	browser.SetOpener(func(destination string) error {
		if destination != page+"?request_id="+id {
			t.Error("unexpected browser parameters")
		}
		binding := <-started
		for _, state := range []string{loginNonce(), binding.State} {
			response, err := http.Get(binding.Callback + "?" + url.Values{"state": {state}, "code": {code}}.Encode())
			if err != nil {
				return err
			}
			_ = response.Body.Close()
			if (response.StatusCode == 200) != (state == binding.State) || response.Header.Get("Referrer-Policy") != "no-referrer" {
				t.Error("incorrect listener response")
			}
		}
		return nil
	})
	defer browser.SetOpener(nil)
	res, err := loopbackLogin(t.Context(), Options{Timeout: 3 * time.Second}, client.New("", srv.URL, client.WithHTTPClient(srv.Client())), page)
	if err != nil || res.OrgID != "org" {
		t.Fatal("failed loopback login")
	}
}

func TestLoopbackUnavailableNamesDeviceLogin(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":"login_unavailable"}`))
	}))
	defer srv.Close()
	opts := Options{OnBrowserOpen: func(string) { t.Error("browser opened without a login request") }}
	c := client.New("", srv.URL, client.WithHTTPClient(srv.Client()))
	_, err := loopbackLogin(context.Background(), opts, c, "https://app.stackeye.io/cli-auth")
	if err == nil || !strings.Contains(err.Error(), "stackeye login --device") {
		t.Fatalf("want a hint to use device login, got %v", err)
	}
}
