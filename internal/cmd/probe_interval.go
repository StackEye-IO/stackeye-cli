package cmd

import "fmt"

// The API accepts any whole number of seconds in this range. The plan sets the
// shortest interval an organization may use, and only the API knows the plan.
const (
	minProbeInterval = 15
	maxProbeInterval = 300
)

// probeIntervalDefault describes what the API does when no interval is sent,
// which is what an interval of 0 means here.
const probeIntervalDefault = "60 seconds, or your plan's minimum if that is longer"

const probeIntervalHelp = "check interval in seconds, 15 to 300 (default: " + probeIntervalDefault + ")"

// checkProbeInterval refuses an interval that no plan allows. label names the
// flag or field in the error. 0 means "not set" and is fine.
func checkProbeInterval(label string, seconds int) error {
	if seconds != 0 && (seconds < minProbeInterval || seconds > maxProbeInterval) {
		return fmt.Errorf("%s must be between %d and %d seconds, got %d", label, minProbeInterval, maxProbeInterval, seconds)
	}
	return nil
}

// probeIntervalText is the interval as shown to the user before the API has
// answered.
func probeIntervalText(seconds int) string {
	if seconds == 0 {
		return probeIntervalDefault
	}
	return fmt.Sprintf("%d seconds", seconds)
}

// probeIntervalChoices are the answers offered by the interactive commands. The
// first one is the default.
var probeIntervalChoices = []struct {
	label   string
	seconds int
}{
	{"Default (" + probeIntervalDefault + ")", 0},
	{"15 seconds", 15},
	{"30 seconds", 30},
	{"1 minute", 60},
	{"2 minutes", 120},
	{"5 minutes", 300},
}

func probeIntervalLabels() []string {
	labels := make([]string, len(probeIntervalChoices))
	for i, choice := range probeIntervalChoices {
		labels[i] = choice.label
	}
	return labels
}

// probeIntervalFromLabel returns the seconds of a chosen label, or 0.
func probeIntervalFromLabel(label string) int {
	for _, choice := range probeIntervalChoices {
		if choice.label == label {
			return choice.seconds
		}
	}
	return 0
}
