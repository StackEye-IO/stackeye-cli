package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	cliinteractive "github.com/StackEye-IO/stackeye-cli/internal/interactive"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/google/uuid"
)

// allowSMSForTest lifts the local coming-soon refusal for sms, as if SMS were
// generally available, for the duration of the test.
func allowSMSForTest(t *testing.T) {
	t.Helper()
	prev := comingSoonChannelTypes[client.ChannelTypeSMS]
	comingSoonChannelTypes[client.ChannelTypeSMS] = false
	t.Cleanup(func() { comingSoonChannelTypes[client.ChannelTypeSMS] = prev })
}

// stubSMSConsentPrompt replaces the terminal check and the prompt. asked counts
// how many times the prompt was shown.
func stubSMSConsentPrompt(t *testing.T, canPrompt bool, answer bool, answerErr error) *int32 {
	t.Helper()
	var asked int32
	prevCan, prevAsk := smsConsentCanPrompt, smsConsentAsk
	smsConsentCanPrompt = func() bool { return canPrompt }
	smsConsentAsk = func(string) (bool, error) {
		atomic.AddInt32(&asked, 1)
		return answer, answerErr
	}
	t.Cleanup(func() { smsConsentCanPrompt, smsConsentAsk = prevCan, prevAsk })
	return &asked
}

// TestSMSConsentText_MatchesBackend guards the approved wording. It must equal
// stackeye pkg/services/sms_optin.go SMSConsentText and stackeye-web
// SMS_CONSENT_TEXT; change it only when those change.
func TestSMSConsentText_MatchesBackend(t *testing.T) {
	const want = "I agree to receive SMS monitoring alerts from StackEye at this number. Message frequency varies. Msg & data rates may apply. Reply HELP for help, STOP to opt out. See our Terms (https://stackeye.io/terms) and Privacy Policy (https://stackeye.io/privacy)."
	if smsConsentText != want {
		t.Fatalf("smsConsentText drifted from the approved wording:\n got: %q\nwant: %q", smsConsentText, want)
	}
}

func TestResolveSMSConsent_FlagSkipsPrompt(t *testing.T) {
	asked := stubSMSConsentPrompt(t, true, false, nil)
	got, err := resolveSMSConsent(true, "+15550100000")
	if err != nil || !got {
		t.Fatalf("expected consent from flag, got %v, %v", got, err)
	}
	if *asked != 0 {
		t.Error("the prompt must not be shown when --sms-consent is given")
	}
}

func TestResolveSMSConsent_NonInteractiveWithoutFlagRefuses(t *testing.T) {
	asked := stubSMSConsentPrompt(t, false, true, nil)
	got, err := resolveSMSConsent(false, "+15550100000")
	if err == nil || got {
		t.Fatalf("expected refusal, got %v, %v", got, err)
	}
	if !strings.Contains(err.Error(), "--sms-consent") || !strings.Contains(err.Error(), smsConsentText) {
		t.Errorf("error must name --sms-consent and show the consent text, got: %v", err)
	}
	if *asked != 0 {
		t.Error("no prompt may be shown without a terminal")
	}
}

// Under go test stdout is not a terminal, so the real check must refuse to prompt.
func TestSMSConsentCanPrompt_FalseWithoutTerminal(t *testing.T) {
	if smsConsentCanPrompt() {
		t.Skip("running attached to a terminal")
	}
}

func TestResolveSMSConsent_PromptAnswers(t *testing.T) {
	t.Run("yes", func(t *testing.T) {
		asked := stubSMSConsentPrompt(t, true, true, nil)
		got, err := resolveSMSConsent(false, "+15550100000")
		if err != nil || !got || *asked != 1 {
			t.Fatalf("expected consent after one prompt, got %v, %v, asked=%d", got, err, *asked)
		}
	})
	t.Run("no", func(t *testing.T) {
		stubSMSConsentPrompt(t, true, false, nil)
		got, err := resolveSMSConsent(false, "+15550100000")
		if !errors.Is(err, errSMSConsentNotGiven) || got {
			t.Fatalf("expected errSMSConsentNotGiven, got %v, %v", got, err)
		}
	})
	t.Run("cancelled", func(t *testing.T) {
		stubSMSConsentPrompt(t, true, false, cliinteractive.ErrCancelled)
		got, err := resolveSMSConsent(false, "+15550100000")
		if !errors.Is(err, cliinteractive.ErrCancelled) || got {
			t.Fatalf("expected ErrCancelled, got %v, %v", got, err)
		}
	})
}

func TestApplySMSConsentForCreate_NonSMS(t *testing.T) {
	stubSMSConsentPrompt(t, true, true, nil)
	req := &client.CreateChannelRequest{Type: client.ChannelTypeEmail}
	if err := applySMSConsentForCreate(req, false); err != nil || req.SMSConsent {
		t.Fatalf("email without flag: got SMSConsent=%v, err=%v", req.SMSConsent, err)
	}
	if err := applySMSConsentForCreate(req, true); err == nil || !strings.Contains(err.Error(), "only to sms") {
		t.Fatalf("expected --sms-consent refused for email, got %v", err)
	}
}

func TestNewChannelCmds_HaveSMSConsentFlag(t *testing.T) {
	if NewChannelCreateCmd().Flags().Lookup("sms-consent") == nil {
		t.Error("channel create must have --sms-consent")
	}
	if NewChannelUpdateCmd().Flags().Lookup("sms-consent") == nil {
		t.Error("channel update must have --sms-consent")
	}
	if !strings.Contains(NewChannelCreateCmd().Long, smsConsentText) {
		t.Error("channel create help must show the consent text")
	}
}

// channelJSON is a minimal API channel body.
func channelJSON(id uuid.UUID, typ string, config string) map[string]any {
	return map[string]any{"channel": map[string]any{
		"id": id.String(), "organization_id": uuid.New().String(), "name": "n",
		"type": typ, "config": json.RawMessage(config), "enabled": true,
		"created_at": "2026-12-13T00:00:00Z", "updated_at": "2026-12-13T00:00:00Z",
	}}
}

// captureChannelWrites serves GET/POST/PUT /v1/channels and records the raw
// JSON body of each write.
func captureChannelWrites(t *testing.T, existing map[string]any) (*[]map[string]any, *int32) {
	t.Helper()
	var bodies []map[string]any
	var writes int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(existing)
			return
		}
		atomic.AddInt32(&writes, 1)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		bodies = append(bodies, body)
		typ, _ := body["type"].(string)
		if typ == "" {
			typ = "sms"
		}
		_ = json.NewEncoder(w).Encode(channelJSON(uuid.New(), typ, `{"phone_number":"+15550100001"}`))
	})
	_, cleanup := setupMockAPIServer(t, handler)
	t.Cleanup(cleanup)
	return &bodies, &writes
}

func TestRunChannelCreate_SMSWithFlagSendsConsent(t *testing.T) {
	allowSMSForTest(t)
	stubSMSConsentPrompt(t, false, false, nil)
	bodies, writes := captureChannelWrites(t, nil)

	err := runChannelCreate(context.Background(), &channelCreateFlags{
		name: "On-call SMS", channelType: "sms", phoneNumber: "+15550100000", smsConsent: true, enabled: true,
	})
	if err != nil {
		t.Fatalf("runChannelCreate: %v", err)
	}
	if *writes != 1 || (*bodies)[0]["sms_consent"] != true {
		t.Fatalf("expected one POST with sms_consent=true, got %d writes: %v", *writes, *bodies)
	}
}

func TestRunChannelCreate_SMSPromptYesSendsConsent(t *testing.T) {
	allowSMSForTest(t)
	asked := stubSMSConsentPrompt(t, true, true, nil)
	bodies, _ := captureChannelWrites(t, nil)

	err := runChannelCreate(context.Background(), &channelCreateFlags{
		name: "On-call SMS", channelType: "sms", phoneNumber: "+15550100000", enabled: true,
	})
	if err != nil {
		t.Fatalf("runChannelCreate: %v", err)
	}
	if *asked != 1 || (*bodies)[0]["sms_consent"] != true {
		t.Fatalf("expected one prompt and sms_consent=true, asked=%d body=%v", *asked, *bodies)
	}
}

func TestRunChannelCreate_SMSWithoutConsentRefusedBeforeAPI(t *testing.T) {
	allowSMSForTest(t)
	for name, canPrompt := range map[string]bool{"non-interactive": false, "prompt answered no": true} {
		t.Run(name, func(t *testing.T) {
			stubSMSConsentPrompt(t, canPrompt, false, nil)
			_, writes := captureChannelWrites(t, nil)
			err := runChannelCreate(context.Background(), &channelCreateFlags{
				name: "On-call SMS", channelType: "sms", phoneNumber: "+15550100000", enabled: true,
			})
			if err == nil {
				t.Fatal("expected refusal without consent")
			}
			if *writes != 0 {
				t.Fatalf("no request may be sent without consent, got %d", *writes)
			}
		})
	}
}

func TestRunChannelCreate_SMSFromFileWithFlagSendsConsent(t *testing.T) {
	allowSMSForTest(t)
	stubSMSConsentPrompt(t, false, false, nil)
	bodies, _ := captureChannelWrites(t, nil)
	path := writeTestYAML(t, "name: On-call SMS\ntype: sms\nconfig:\n  phone_number: \"+15550100000\"\n")

	if err := runChannelCreate(context.Background(), &channelCreateFlags{fromFile: path, smsConsent: true}); err != nil {
		t.Fatalf("runChannelCreate: %v", err)
	}
	if (*bodies)[0]["sms_consent"] != true {
		t.Fatalf("expected sms_consent=true, got %v", *bodies)
	}
}

func TestRunChannelCreate_EmailOmitsConsent(t *testing.T) {
	stubSMSConsentPrompt(t, true, true, nil)
	bodies, _ := captureChannelWrites(t, nil)
	if err := runChannelCreate(context.Background(), &channelCreateFlags{
		name: "Ops", channelType: "email", email: "ops@example.com", enabled: true,
	}); err != nil {
		t.Fatalf("runChannelCreate: %v", err)
	}
	if _, ok := (*bodies)[0]["sms_consent"]; ok {
		t.Fatalf("email channels must not carry sms_consent, got %v", (*bodies)[0])
	}
}

// runUpdate runs `channel update` against the mock server.
func runUpdate(t *testing.T, args ...string) error {
	t.Helper()
	cmd := NewChannelUpdateCmd()
	cmd.SetArgs(args)
	cmd.SetContext(context.Background())
	cmd.SilenceUsage = true
	cmd.SilenceErrors = true
	return cmd.Execute()
}

func TestChannelUpdate_SMSNumberChangeNeedsConsent(t *testing.T) {
	id := uuid.New()
	existing := channelJSON(id, "sms", `{"phone_number":"+15550100000"}`)

	t.Run("flag sends consent", func(t *testing.T) {
		stubSMSConsentPrompt(t, false, false, nil)
		bodies, writes := captureChannelWrites(t, existing)
		if err := runUpdate(t, id.String(), "--phone-number", "+15550100001", "--sms-consent"); err != nil {
			t.Fatalf("update: %v", err)
		}
		if *writes != 1 || (*bodies)[0]["sms_consent"] != true {
			t.Fatalf("expected PUT with sms_consent=true, got %v", *bodies)
		}
	})
	t.Run("no flag non-interactive refused", func(t *testing.T) {
		stubSMSConsentPrompt(t, false, false, nil)
		_, writes := captureChannelWrites(t, existing)
		err := runUpdate(t, id.String(), "--phone-number", "+15550100001")
		if err == nil || !strings.Contains(err.Error(), "--sms-consent") {
			t.Fatalf("expected consent refusal, got %v", err)
		}
		if *writes != 0 {
			t.Fatalf("no PUT may be sent without consent, got %d", *writes)
		}
	})
	t.Run("same number needs no consent", func(t *testing.T) {
		asked := stubSMSConsentPrompt(t, true, true, nil)
		bodies, _ := captureChannelWrites(t, existing)
		if err := runUpdate(t, id.String(), "--phone-number", "+15550100000"); err != nil {
			t.Fatalf("update: %v", err)
		}
		if *asked != 0 {
			t.Error("unchanged number must not prompt")
		}
		if _, ok := (*bodies)[0]["sms_consent"]; ok {
			t.Fatalf("unchanged number must not send sms_consent, got %v", (*bodies)[0])
		}
	})
	t.Run("flag without number change refused", func(t *testing.T) {
		stubSMSConsentPrompt(t, false, false, nil)
		_, writes := captureChannelWrites(t, existing)
		err := runUpdate(t, id.String(), "--name", "x", "--sms-consent")
		if err == nil || !strings.Contains(err.Error(), "phone number changes") {
			t.Fatalf("expected --sms-consent refused, got %v", err)
		}
		if *writes != 0 {
			t.Fatalf("no PUT expected, got %d", *writes)
		}
	})
}

func TestChannelUpdateFromFile_SMSNumberChangeNeedsConsent(t *testing.T) {
	id := uuid.New()
	existing := channelJSON(id, "sms", `{"phone_number":"+15550100000"}`)
	path := writeTestYAML(t, "config:\n  phone_number: \"+15550100001\"\n")

	stubSMSConsentPrompt(t, false, false, nil)
	_, writes := captureChannelWrites(t, existing)
	if err := runUpdate(t, id.String(), "--from-file", path); err == nil {
		t.Fatal("expected consent refusal")
	}
	if *writes != 0 {
		t.Fatalf("no PUT may be sent without consent, got %d", *writes)
	}

	bodies, _ := captureChannelWrites(t, existing)
	if err := runUpdate(t, id.String(), "--from-file", path, "--sms-consent"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if (*bodies)[0]["sms_consent"] != true {
		t.Fatalf("expected sms_consent=true, got %v", *bodies)
	}
}

// writeTestYAML writes content to a temp YAML file and returns its path.
func writeTestYAML(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "channel.yaml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write yaml: %v", err)
	}
	return path
}
