package auth

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/StackEye-IO/stackeye-cli/internal/browser"
)

var userCodePattern = regexp.MustCompile(`^[A-HJKMNP-Z2-9]{4}-[A-HJKMNP-Z2-9]{4}$`)

// Pin both origins before starting any request. Never open a server-provided
// redirect, even if its host appears to be a StackEye subdomain.
func verificationPage(apiURL string) (string, error) {
	origin, ok := WebOrigin(apiURL)
	if !ok {
		return "", errors.New("interactive login requires a StackEye production, staging or dev API origin")
	}
	return origin + "/cli-auth", nil
}

// WebOrigin returns the website that belongs to a StackEye API origin.
func WebOrigin(apiURL string) (string, bool) {
	switch strings.TrimRight(apiURL, "/") {
	case DefaultAPIURL:
		return "https://app.stackeye.io", true
	case "https://api-dev.stackeye.io":
		return "https://app-dev.stackeye.io", true
	case "https://api-staging.stackeye.io":
		return "https://app-staging.stackeye.io", true
	}
	return "", false
}

func showApproval(opts Options, page, code string) {
	if opts.OnUserCode != nil {
		opts.OnUserCode(page, code)
	} else {
		fmt.Printf("Visit %s and enter %s\n", page, code)
	}
	if err := browser.Open(page); err != nil {
		fmt.Println("Open the displayed address in a browser to continue.")
	}
	if opts.OnWaiting != nil {
		opts.OnWaiting()
	}
}
