package cmd

import (
	"strconv"
	"testing"
)

// Package-level isolation comes from TestMain in main_test.go
// (testutil.RunIsolated).

func TestParseStatusPageID(t *testing.T) {
	tests := []struct {
		name    string
		arg     string
		want    uint
		wantErr bool
	}{
		{name: "valid", arg: "42", want: 42},
		{name: "zero is accepted, callers check it", arg: "0", want: 0},
		{name: "non-numeric", arg: "abc", wantErr: true},
		{name: "negative", arg: "-1", wantErr: true},
		{name: "decimal", arg: "1.5", wantErr: true},
		{name: "empty", arg: "", wantErr: true},
		{name: "above MaxUint64", arg: "18446744073709551616", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseStatusPageID(tt.arg)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseStatusPageID(%q) = %d, want error", tt.arg, got)
				}
				want := `invalid status page ID "` + tt.arg + `": must be a positive integer`
				if err.Error() != want {
					t.Errorf("error = %q, want %q", err.Error(), want)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseStatusPageID(%q) unexpected error: %v", tt.arg, err)
			}
			if got != tt.want {
				t.Errorf("parseStatusPageID(%q) = %d, want %d", tt.arg, got, tt.want)
			}
		})
	}
}

// TestParseStatusPageID_NoTruncationAboveUint32 is the stackeye-6568 regression:
// an ID one past math.MaxUint32 must never come back as a smaller ID. On a
// 64-bit build it is a valid ID and round-trips exactly; on a 32-bit build it
// must be rejected rather than wrap to 1 (which would act on status page 1).
func TestParseStatusPageID_NoTruncationAboveUint32(t *testing.T) {
	const arg = "4294967297" // math.MaxUint32 + 2

	got, err := parseStatusPageID(arg)
	if strconv.IntSize == 32 {
		if err == nil {
			t.Fatalf("32-bit: parseStatusPageID(%q) = %d, want range error", arg, got)
		}
		return
	}
	if err != nil {
		t.Fatalf("64-bit: parseStatusPageID(%q) unexpected error: %v", arg, err)
	}
	if strconv.FormatUint(uint64(got), 10) != arg {
		t.Fatalf("parseStatusPageID(%q) = %d, value was altered", arg, got)
	}
}
