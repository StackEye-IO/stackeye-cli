package cmd

import (
	"strings"
	"testing"
)

func TestCheckProbeInterval(t *testing.T) {
	for _, tt := range []struct {
		seconds int
		wantErr bool
	}{{0, false}, {15, false}, {45, false}, {300, false}, {-1, true}, {14, true}, {301, true}, {3600, true}} {
		err := checkProbeInterval("--interval", tt.seconds)
		if (err != nil) != tt.wantErr {
			t.Errorf("checkProbeInterval(%d) = %v, want error %v", tt.seconds, err, tt.wantErr)
		}
		if err != nil && !strings.Contains(err.Error(), "--interval must be between 15 and 300 seconds") {
			t.Errorf("unexpected message: %v", err)
		}
	}
}

func TestProbeIntervalChoicesAreAccepted(t *testing.T) {
	for _, label := range probeIntervalLabels() {
		if err := checkProbeInterval(label, probeIntervalFromLabel(label)); err != nil {
			t.Error(err)
		}
	}
}

// Without --interval nothing is sent, so the API can use the plan's interval. A
// fixed default would be refused on the plans that do not allow it.
func TestProbeInterval_NotSentByDefault(t *testing.T) {
	flag := NewProbeCreateCmd().Flags().Lookup("interval")
	if flag == nil || flag.DefValue != "0" {
		t.Fatalf("--interval default = %v, want 0", flag)
	}
	if req := buildCreateProbeRequest(&probeCreateFlags{name: "a", url: "https://example.com"}, nil); req.IntervalSeconds != 0 {
		t.Errorf("create sends interval %d", req.IntervalSeconds)
	}
}
