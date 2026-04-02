package main

import (
	"testing"

	"github.com/slack-go/slack"
)

func TestExtractEnvironment(t *testing.T) {
	tests := []struct {
		callbackID string
		want       string
	}{
		{"join_step2_test2_ca", "test2-ca"},
		{"join_step2_staging", "staging"},
		{"join_queue_step2_prod", "prod"},
		{"join_queue_modal", ""},
		{"", ""},
	}

	for _, tt := range tests {
		got := extractEnvironment(tt.callbackID)
		if got != tt.want {
			t.Errorf("extractEnvironment(%q) = %q, want %q", tt.callbackID, got, tt.want)
		}
	}
}

func TestExtractTags(t *testing.T) {
	// Multi-select with selected options
	values := map[string]map[string]slack.BlockAction{
		"tag_select_block": {
			"tag_select_action": {
				SelectedOptions: []slack.OptionBlockObject{
					{Value: "tag-1"},
					{Value: "tag-2"},
				},
			},
		},
	}
	tags := extractTags(values)
	if len(tags) != 2 || tags[0] != "tag-1" || tags[1] != "tag-2" {
		t.Errorf("extractTags(multi-select) = %v, want [tag-1, tag-2]", tags)
	}

	// Empty values
	emptyValues := map[string]map[string]slack.BlockAction{}
	tags = extractTags(emptyValues)
	if len(tags) != 0 {
		t.Errorf("extractTags(empty) = %v, want []", tags)
	}

	// Fallback to old text input
	oldValues := map[string]map[string]slack.BlockAction{
		"tag_input_block": {
			"tag_action": {Value: "  my-tag  "},
		},
	}
	tags = extractTags(oldValues)
	if len(tags) != 1 || tags[0] != "my-tag" {
		t.Errorf("extractTags(old input) = %v, want [my-tag]", tags)
	}
}

func TestExtractDuration(t *testing.T) {
	// With duration selected
	values := map[string]map[string]slack.BlockAction{
		"duration_input_block": {
			"duration_action": {
				SelectedOption: slack.OptionBlockObject{Value: "2h"},
			},
		},
	}
	got := extractDuration(values, "1h")
	if got != "2h" {
		t.Errorf("extractDuration(selected) = %q, want %q", got, "2h")
	}

	// Default fallback
	emptyValues := map[string]map[string]slack.BlockAction{}
	got = extractDuration(emptyValues, "3h")
	if got != "3h" {
		t.Errorf("extractDuration(empty) = %q, want %q", got, "3h")
	}
}
