package cmd

import (
	"fmt"
	"strconv"
)

// parseStatusPageID parses a status page ID argument into the uint the SDK
// expects.
//
// It parses with bitSize 0 (the platform's uint width) rather than 64, so the
// uint result can never be truncated: on a 32-bit build an ID above
// math.MaxUint32 is rejected here instead of silently wrapping to a different,
// smaller ID and acting on the wrong status page (stackeye-6568, CodeQL
// go/incorrect-integer-conversion). On 64-bit builds the accepted range is
// unchanged.
//
// Zero is accepted here; callers keep their own zero checks and messages.
func parseStatusPageID(idArg string) (uint, error) {
	id, err := strconv.ParseUint(idArg, 10, 0)
	if err != nil {
		return 0, fmt.Errorf("invalid status page ID %q: must be a positive integer", idArg)
	}
	return uint(id), nil
}
