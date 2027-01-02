package cmd

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	clierrors "github.com/StackEye-IO/stackeye-cli/internal/errors"
	"github.com/StackEye-IO/stackeye-go-sdk/client"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runHistoryAgainst runs 'probe history' against an API that gives one answer,
// and returns what the command asked for.
func runHistoryAgainst(t *testing.T, flags *probeHistoryFlags, status int, body string) (url.Values, error) {
	t.Helper()
	var asked url.Values
	_, cleanup := setupMockAPIServer(t, func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
	defer cleanup()
	err := runProbeHistory(context.Background(), uuid.NewString(), flags)
	return asked, err
}

func TestRunProbeHistory_AsksForThePeriod(t *testing.T) {
	const empty = `{"results":[],"total":0,"page":1,"limit":20}`

	asked, err := runHistoryAgainst(t, &probeHistoryFlags{limit: 20, page: 1, since: "7d", status: "failure"}, http.StatusOK, empty)
	require.NoError(t, err)
	from, err := time.Parse(time.RFC3339, asked.Get("from"))
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now().Add(-7*24*time.Hour), from, time.Minute)
	assert.Equal(t, "failure", asked.Get("status"))

	asked, err = runHistoryAgainst(t, &probeHistoryFlags{limit: 20, page: 1}, http.StatusOK, empty)
	require.NoError(t, err)
	assert.False(t, asked.Has("from"), "without --since the API chooses the period")
}

func TestRunProbeHistory_PeriodTooLong(t *testing.T) {
	const reason = "This period has more than 45,000 checks. Choose a shorter period."

	_, err := runHistoryAgainst(t, &probeHistoryFlags{limit: 20, page: 1, since: "30d"}, http.StatusUnprocessableEntity,
		`{"error":"probe_history_range_too_large","message":"`+reason+`"}`)

	var shown clierrors.UserFacingError
	require.ErrorAs(t, err, &shown)
	assert.Contains(t, shown.UserMessage(), reason)
	assert.Contains(t, shown.UserMessage(), "--since 24h")
	assert.NotNil(t, client.IsAPIError(err), "the exit code comes from the API's error")
}

func TestChecksAfter(t *testing.T) {
	seen := time.Date(2027, 1, 1, 12, 0, 0, 400_000_000, time.UTC)
	checks := []client.ProbeResult{
		{Region: "new", CheckedAt: seen.Add(time.Minute)},
		{Region: "already printed", CheckedAt: seen},
		{Region: "same second", CheckedAt: seen.Truncate(time.Second)},
	}

	left := checksAfter(seen, checks)

	require.Len(t, left, 1)
	assert.Equal(t, "new", left[0].Region)
}
