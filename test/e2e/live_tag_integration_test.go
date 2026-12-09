//go:build integration

package e2e

// liveTagged is true only in `-tags=integration` builds, the one build that
// contains the live suite. See TestMain.
const liveTagged = true
