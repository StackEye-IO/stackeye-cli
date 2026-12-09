package e2e

import (
	"os"
	"testing"

	clitestutil "github.com/StackEye-IO/stackeye-cli/internal/testutil"
	"github.com/StackEye-IO/stackeye-cli/test/e2e/testutil"
)

// TestMain isolates the mock-server E2E tests from the developer's real
// config, API key and the network (stackeye-6955). The CLI binary they exec
// inherits the isolated HOME and the guard proxy.
//
// The live suite (STACKEYE_E2E_LIVE=true, -tags=integration) is the one
// deliberate exception: it exists to drive the real API with the developer's
// own config, and it must be opted into explicitly.
func TestMain(m *testing.M) {
	if testutil.IsLiveTestEnabled() {
		os.Exit(m.Run())
	}
	os.Exit(clitestutil.RunIsolated(m))
}
