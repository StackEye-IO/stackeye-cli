//go:build !integration

package e2e

// liveTagged is false outside `-tags=integration` builds. See TestMain.
const liveTagged = false
