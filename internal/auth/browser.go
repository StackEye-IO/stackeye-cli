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
	switch strings.TrimRight(apiURL, "/") {
	case DefaultAPIURL:
		return "https://app.stackeye.io/cli-auth", nil
	case "https://api-dev.stackeye.io":
		return "https://app-dev.stackeye.io/cli-auth", nil
	case "https://api-staging.stackeye.io":
		return "https://app-staging.stackeye.io/cli-auth", nil
	default:
		return "", errors.New("interactive login requires a StackEye production, staging or dev API origin")
	}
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
