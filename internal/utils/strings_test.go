package utils

import "testing"

func TestTitleCase(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"hello world", "Hello World"},
		{"HELLO WORLD", "Hello World"},
		{"test-env", "Test-env"},
		{"", ""},
		{"single", "Single"},
		{"already Title Case", "Already Title Case"},
		{"  extra   spaces  ", "Extra Spaces"},
	}

	for _, tt := range tests {
		got := TitleCase(tt.input)
		if got != tt.want {
			t.Errorf("TitleCase(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}
