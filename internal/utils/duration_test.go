package utils

import (
	"testing"
	"time"
)

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		input time.Duration
		want  string
	}{
		{30 * time.Second, "less than 1 minute"},
		{1 * time.Minute, "1 minute"},
		{5 * time.Minute, "5 minutes"},
		{1 * time.Hour, "1 hour"},
		{2 * time.Hour, "2 hours"},
		{1*time.Hour + 30*time.Minute, "1 hour 30 minutes"},
		{2*time.Hour + 15*time.Minute, "2 hours 15 minutes"},
	}

	for _, tt := range tests {
		got := FormatDuration(tt.input)
		if got != tt.want {
			t.Errorf("FormatDuration(%v) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestParseDuration(t *testing.T) {
	tests := []struct {
		input string
		want  time.Duration
		err   bool
	}{
		{"1h", 1 * time.Hour, false},
		{"30m", 30 * time.Minute, false},
		{"1h30m", 1*time.Hour + 30*time.Minute, false},
		{"2h", 2 * time.Hour, false},
		{"", 0, true},
	}

	for _, tt := range tests {
		got, err := ParseDuration(tt.input)
		if (err != nil) != tt.err {
			t.Errorf("ParseDuration(%q) error = %v, wantErr %v", tt.input, err, tt.err)
			continue
		}
		if !tt.err && got != tt.want {
			t.Errorf("ParseDuration(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func TestValidateDuration(t *testing.T) {
	min := 30 * time.Minute
	max := 3 * time.Hour

	tests := []struct {
		input time.Duration
		err   bool
	}{
		{30 * time.Minute, false},
		{1 * time.Hour, false},
		{3 * time.Hour, false},
		{15 * time.Minute, true},  // below min
		{4 * time.Hour, true},     // above max
		{45 * time.Minute, true},  // not 30-minute interval
	}

	for _, tt := range tests {
		err := ValidateDuration(tt.input, min, max)
		if (err != nil) != tt.err {
			t.Errorf("ValidateDuration(%v) error = %v, wantErr %v", tt.input, err, tt.err)
		}
	}
}
