package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/StackEye-IO/stackeye-cli/internal/browser"
	"github.com/StackEye-IO/stackeye-cli/internal/version"
	sdkauth "github.com/StackEye-IO/stackeye-go-sdk/auth"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
)

func loginNonce() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func callbackHandler(host, state string, accepted chan<- string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		remote, _, err := net.SplitHostPort(r.RemoteAddr)
		query, parseErr := url.ParseQuery(r.URL.RawQuery)
		code := query.Get("code")
		decoded, decodeErr := base64.RawURLEncoding.Strict().DecodeString(code)
		if err != nil || remote != "127.0.0.1" || r.Method != http.MethodGet || r.Host != host || r.URL.IsAbs() ||
			r.URL.EscapedPath() != "/callback" || parseErr != nil || len(query) != 2 || len(query["state"]) != 1 || len(query["code"]) != 1 ||
			subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(state)) != 1 || len(code) != 43 || decodeErr != nil || len(decoded) != 32 {
			http.Error(w, "Invalid login callback", http.StatusBadRequest)
			return
		}
		select {
		case accepted <- code:
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("Return to your terminal to finish signing in."))
		default:
			http.Error(w, "Login already received", http.StatusGone)
		}
	}
}

func loopbackLogin(ctx context.Context, opts Options, c *client.Client, page string) (*Result, error) {
	if opts.Timeout <= 0 || opts.Timeout > 5*time.Minute {
		opts.Timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("could not start local login listener")
	}
	defer func() { _ = ln.Close() }()
	host := ln.Addr().String()
	callback := "http://" + host + "/callback"
	verifier, state := loginNonce(), loginNonce()
	digest := sha256.Sum256([]byte(verifier))
	clientID := "stackeye-cli/" + version.Version
	id, err := client.StartCLILoopback(ctx, c, client.CLILoopbackStart{ClientID: clientID, Callback: callback, State: state, CodeChallenge: base64.RawURLEncoding.EncodeToString(digest[:]), CodeChallengeMethod: "S256"})
	if err != nil {
		return nil, fmt.Errorf("browser login is unavailable on this server, try stackeye login --device: %w", err)
	}
	accepted := make(chan string, 1)
	server := &http.Server{Handler: callbackHandler(host, state, accepted), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 3 * time.Second, MaxHeaderBytes: 4096}
	defer func() { _ = server.Close() }()
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(ln) }()
	destination := page + "?request_id=" + id
	if opts.OnBrowserOpen != nil {
		opts.OnBrowserOpen(destination)
	}
	if err := browser.Open(destination); err != nil {
		return nil, errors.New("could not open the browser, use stackeye login --device on headless systems")
	}
	if opts.OnWaiting != nil {
		opts.OnWaiting()
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-stopped:
		return nil, errors.New("local login listener stopped")
	case code := <-accepted:
		_ = ln.Close()
		key, err := client.ExchangeCLILoopback(ctx, c, client.CLILoopbackExchange{Code: code, Callback: callback, State: state, CodeVerifier: verifier, ClientID: clientID})
		if err != nil {
			return nil, fmt.Errorf("login exchange failed, start a new login: %w", err)
		}
		if !sdkauth.ValidateAPIKey(key.APIKey) {
			return nil, errors.New("invalid CLI credential")
		}
		return &Result{APIKey: key.APIKey, OrgID: key.OrganizationID, OrgName: key.OrganizationName}, nil
	}
}
