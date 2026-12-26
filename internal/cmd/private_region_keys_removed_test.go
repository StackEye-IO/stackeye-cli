package cmd

import (
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRemovedRegionKeyCommands(t *testing.T) {
	for args, want := range map[[3]string]string{
		{"rotate-key", "--id", "prv-nyc-office"}: "stackeye enrollment-key rotate",
		{"rotate", "--id", "prv-nyc-office"}:     "stackeye enrollment-key rotate",
		{"revoke", "--key-id", "some-key"}:       "stackeye enrollment-key revoke",
	} {
		cmd := NewPrivateRegionCmd()
		cmd.SetOut(io.Discard)
		cmd.SetErr(io.Discard)
		cmd.SetArgs(args[:])
		assert.ErrorContains(t, cmd.Execute(), want)
	}
}
