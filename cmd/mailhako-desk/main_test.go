package main

import (
	"math"
	"strconv"
	"testing"
	"time"
)

func TestParseAgo(t *testing.T) {
	maxDays := math.MaxInt64 / int64(24*time.Hour)
	overflowDays := strconv.FormatInt(maxDays+1, 10) + "d"

	tests := []struct {
		name    string
		input   string
		expect  time.Duration
		wantErr bool
	}{
		{"days", "3d", 72 * time.Hour, false},
		{"leading plus", "+3d", 72 * time.Hour, false},
		{"hours", "12h", 12 * time.Hour, false},
		{"minutes", "45m", 45 * time.Minute, false},
		{"uppercase", "2D", 48 * time.Hour, false},
		{"invalid unit", "10x", 0, true},
		{"invalid format", "d", 0, true},
		{"negative", "-1h", 0, true},
		{"overflow", "9223372036854775808d", 0, true},
		{"days overflow", overflowDays, 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dur, err := parseAgo(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error for input %q", tt.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseAgo(%q) returned error: %v", tt.input, err)
			}
			if dur != tt.expect {
				t.Fatalf("parseAgo(%q) = %v, want %v", tt.input, dur, tt.expect)
			}
		})
	}
}

func TestNormalizeArgs(t *testing.T) {
	args := []string{"--verbose", "pull", "-vv", "--config", "path"}
	expected := []string{"-v", "pull", "-v", "-v", "--config", "path"}

	got := normalizeArgs(args)
	if len(got) != len(expected) {
		t.Fatalf("normalized args length mismatch: got %v want %v", got, expected)
	}
	for i := range expected {
		if got[i] != expected[i] {
			t.Fatalf("normalized args[%d] = %q, want %q", i, got[i], expected[i])
		}
	}
}
