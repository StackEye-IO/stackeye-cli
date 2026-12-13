package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	cliinteractive "github.com/StackEye-IO/stackeye-cli/internal/interactive"
	"github.com/StackEye-IO/stackeye-cli/internal/output"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	sdkinteractive "github.com/StackEye-IO/stackeye-go-sdk/interactive"
	"github.com/mattn/go-isatty"
)

// smsConsentText is the SMS opt-in consent wording (stackeye-6876, stackeye-7104).
// It must match the backend's services.SMSConsentText (recorded with each
// consent) and stackeye-web's SMS_CONSENT_TEXT word for word. Do not edit it
// here: it is approved legal text, and a change starts in the backend.
const smsConsentText = "I agree to receive SMS monitoring alerts from StackEye at this number. " +
	"Message frequency varies. Msg & data rates may apply. Reply HELP for help, STOP to opt out. " +
	"See our Terms (https://stackeye.io/terms) and Privacy Policy (https://stackeye.io/privacy)."

// smsConsentFlagUsage is the help text for the --sms-consent flag.
const smsConsentFlagUsage = "confirm the owner of the phone number agreed to the SMS consent terms (required for sms channels when not prompted)"

// errSMSConsentNotGiven is returned when the user answers No at the consent prompt.
var errSMSConsentNotGiven = errors.New("SMS consent not given: the channel was not saved")

// smsConsentCanPrompt reports whether the consent prompt may be shown. It is a
// variable so tests can force either path. --no-input, a piped stdout or a
// non-terminal stdin all mean no prompt.
var smsConsentCanPrompt = func() bool {
	if !output.IsInteractive() {
		return false
	}
	fd := os.Stdin.Fd()
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}

// smsConsentAsk shows the consent text and asks the user to agree. It is a
// variable so tests can answer without a terminal. The default answer is No.
var smsConsentAsk = func(phoneNumber string) (bool, error) {
	fmt.Fprintf(os.Stderr, "\nSMS consent for %s:\n\n  %s\n\n", phoneNumber, smsConsentText)
	fmt.Fprintln(os.Stderr, "StackEye sends one confirmation SMS to this number. It receives no alerts until it replies YES.")
	agreed, err := sdkinteractive.AskConfirm(&sdkinteractive.ConfirmPromptOptions{
		Message: "Does the owner of this number agree to these terms?",
		Default: false,
	})
	if err != nil {
		if errors.Is(err, sdkinteractive.ErrPromptCancelled) {
			return false, cliinteractive.ErrCancelled
		}
		return false, fmt.Errorf("failed to prompt for SMS consent: %w", err)
	}
	return agreed, nil
}

// resolveSMSConsent returns true only when consent is explicit: the
// --sms-consent flag, or a Yes at the interactive prompt. --no-input and
// --yes never imply consent. Without a terminal and without the flag it fails
// and shows the consent text, so the user knows what the flag confirms.
func resolveSMSConsent(flagGiven bool, phoneNumber string) (bool, error) {
	if flagGiven {
		return true, nil
	}
	if !smsConsentCanPrompt() {
		return false, fmt.Errorf("SMS channels need the phone owner's consent. "+
			"Re-run with --sms-consent to confirm the owner of %s agreed to:\n\n  %s", phoneNumber, smsConsentText)
	}
	agreed, err := smsConsentAsk(phoneNumber)
	if err != nil {
		return false, err
	}
	if !agreed {
		return false, errSMSConsentNotGiven
	}
	return true, nil
}

// smsPhoneNumber reads phone_number from an SMS channel config. A config that
// does not parse gives "".
func smsPhoneNumber(config json.RawMessage) string {
	var c client.SMSChannelConfig
	if err := json.Unmarshal(config, &c); err != nil {
		return ""
	}
	return strings.TrimSpace(c.PhoneNumber)
}

// applySMSConsentForUpdate sets req.SMSConsent when an update changes an SMS
// channel's phone number, which the API requires (stackeye-6876). It refuses
// --sms-consent when the update does not change the number.
func applySMSConsentForUpdate(req *client.UpdateChannelRequest, channel *client.Channel, flagGiven bool) error {
	numberChanged := channel != nil && channel.Type == client.ChannelTypeSMS && req.Config != nil &&
		smsPhoneNumber(req.Config) != smsPhoneNumber(channel.Config)
	if !numberChanged {
		if flagGiven {
			return fmt.Errorf("--sms-consent applies only when an sms channel's phone number changes")
		}
		return nil
	}
	consent, err := resolveSMSConsent(flagGiven, smsPhoneNumber(req.Config))
	if err != nil {
		return err
	}
	req.SMSConsent = consent
	return nil
}

// applySMSConsentForCreate sets req.SMSConsent for a new SMS channel, which the
// API requires (stackeye-6876). It refuses --sms-consent for other types.
func applySMSConsentForCreate(req *client.CreateChannelRequest, flagGiven bool) error {
	if req.Type != client.ChannelTypeSMS {
		if flagGiven {
			return fmt.Errorf("--sms-consent applies only to sms channels")
		}
		return nil
	}
	consent, err := resolveSMSConsent(flagGiven, smsPhoneNumber(req.Config))
	if err != nil {
		return err
	}
	req.SMSConsent = consent
	return nil
}
