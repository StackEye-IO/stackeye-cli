package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
var errSMSConsentNotGiven = errors.New("SMS consent not given: nothing was changed")

// smsConsentNotice writes informational notices; a variable so tests can capture it.
var smsConsentNotice io.Writer = os.Stderr

// noteUnusedSMSConsent tells the user --sms-consent had no effect. It is not an
// error, so re-running the same update stays idempotent.
func noteUnusedSMSConsent(flagGiven bool) {
	if flagGiven {
		fmt.Fprintln(smsConsentNotice, "Note: --sms-consent ignored: the sms phone number is not changing.")
	}
}

// smsConsentCanPrompt reports whether the consent prompt may be shown. It is a
// variable so tests can force either path. --no-input, a piped stdout or a
// non-terminal stdin all mean no prompt.
var smsConsentCanPrompt = func() bool {
	return canPromptOn(output.IsInteractive(), os.Stdin.Fd())
}

// canPromptOn is the testable core of smsConsentCanPrompt: the output side must
// be interactive and stdinFd must be a terminal.
func canPromptOn(interactive bool, stdinFd uintptr) bool {
	if !interactive {
		return false
	}
	return isatty.IsTerminal(stdinFd) || isatty.IsCygwinTerminal(stdinFd)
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
// channel's phone number, which the API requires (stackeye-6876). When the
// number does not change, --sms-consent is ignored with a notice.
func applySMSConsentForUpdate(req *client.UpdateChannelRequest, channel *client.Channel, flagGiven bool) error {
	numberChanged := channel != nil && channel.Type == client.ChannelTypeSMS && req.Config != nil &&
		smsPhoneNumber(req.Config) != smsPhoneNumber(channel.Config)
	if !numberChanged {
		noteUnusedSMSConsent(flagGiven)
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

// smsConsentDryRunNote describes, for --dry-run, how SMS consent would be given.
func smsConsentDryRunNote(flagGiven bool) string {
	switch {
	case flagGiven:
		return "given via --sms-consent"
	case smsConsentCanPrompt():
		return "would be asked at a prompt"
	default:
		return "missing: pass --sms-consent (the real run would be refused)"
	}
}

// smsNotAvailableMessage is shown when the API refuses SMS as not available.
const smsNotAvailableMessage = "SMS is not available yet on this StackEye account"

// smsUnavailableCode is the API's 503 code when SMS sending is not set up.
const smsUnavailableCode client.ErrorCode = "sms_unavailable"

// friendlyAPIError shows msg instead of the API's generic text, both from
// Error() and at the top-level error handler (clierrors.UserFacingError), and
// still unwraps to the API error so its code and exit code are kept.
type friendlyAPIError struct {
	msg    string
	apiErr error
}

func (e *friendlyAPIError) Error() string       { return e.msg }
func (e *friendlyAPIError) UserMessage() string { return e.msg }
func (e *friendlyAPIError) Unwrap() error       { return e.apiErr }

// smsNotAvailableError returns a friendlyAPIError with smsNotAvailableMessage when err is the API saying
// SMS is not available: 400 channel_type_not_available (SMS not GA yet) or
// 503 sms_unavailable (no SMS sender wired). Otherwise it returns nil.
func smsNotAvailableError(err error) error {
	code := client.GetErrorCode(err)
	if client.IsChannelTypeNotAvailable(err) || code == client.ErrorCodeChannelTypeNotAvailable || code == smsUnavailableCode {
		return &friendlyAPIError{msg: smsNotAvailableMessage, apiErr: err}
	}
	return nil
}

// smsWriteContext makes an SMS create or renumber (a request carrying consent)
// a single attempt. A retried 5xx would hide the API's 503 sms_unavailable
// behind "giving up after N attempts", and a retried write that the server had
// already applied could send the number a second confirmation SMS.
func smsWriteContext(ctx context.Context, carriesConsent bool) context.Context {
	if carriesConsent {
		return client.WithoutRetry(ctx)
	}
	return ctx
}
