package testutil

import (
	"os"
	"testing"

	clitestutil "github.com/StackEye-IO/stackeye-cli/internal/testutil"
)

// TestMain isolates this package's tests from the developer's real config,
// API key and the network (stackeye-6955).
func TestMain(m *testing.M) { os.Exit(clitestutil.RunIsolated(m)) }
