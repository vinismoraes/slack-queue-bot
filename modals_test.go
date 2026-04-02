package main

import (
	"testing"

	"slack-queue-bot/internal/models"
)

func TestSortedEnvironmentNames(t *testing.T) {
	envs := map[string]*models.Environment{
		"staging": {Name: "staging"},
		"":        {Name: ""},
		"prod":    {Name: "prod"},
		"dev":     {Name: "dev"},
	}

	names := sortedEnvironmentNames(envs)

	if len(names) != 3 {
		t.Fatalf("sortedEnvironmentNames() returned %d names, want 3", len(names))
	}
	if names[0] != "dev" || names[1] != "prod" || names[2] != "staging" {
		t.Errorf("sortedEnvironmentNames() = %v, want [dev, prod, staging]", names)
	}
}

func TestAnalyzeEnvironmentForUser(t *testing.T) {
	env := &models.Environment{
		Name: "test",
		Tags: map[string]*models.Tag{
			"tag-1": {Name: "tag-1", Status: "available"},
			"tag-2": {Name: "tag-2", Status: "occupied", AssignedTo: "user-1"},
			"tag-3": {Name: "tag-3", Status: "occupied", AssignedTo: "user-2"},
		},
	}
	queue := []models.QueueItem{
		{UserID: "user-1", Environment: "test", Tag: "tag-3"},
	}

	available, hasAssignment, inQueue, queuePos := analyzeEnvironmentForUser(env, queue, "user-1")
	if available != 1 {
		t.Errorf("availableCount = %d, want 1", available)
	}
	if !hasAssignment {
		t.Error("userHasAssignment = false, want true")
	}
	if !inQueue {
		t.Error("userInQueue = false, want true")
	}
	if queuePos != 1 {
		t.Errorf("userQueuePosition = %d, want 1", queuePos)
	}

	// User with no involvement
	available, hasAssignment, inQueue, _ = analyzeEnvironmentForUser(env, queue, "user-3")
	if available != 1 {
		t.Errorf("availableCount = %d, want 1", available)
	}
	if hasAssignment {
		t.Error("userHasAssignment = true, want false")
	}
	if inQueue {
		t.Error("userInQueue = true, want false")
	}
}

func TestEnvironmentDisplayName(t *testing.T) {
	tests := []struct {
		env  *models.Environment
		want string
	}{
		{&models.Environment{Name: "test-env", DisplayName: "Test Environment"}, "Test Environment"},
		{&models.Environment{Name: "test-env"}, "Test Env"},
		{&models.Environment{Name: "staging"}, "Staging"},
	}

	for _, tt := range tests {
		got := environmentDisplayName(tt.env)
		if got != tt.want {
			t.Errorf("environmentDisplayName(%s) = %q, want %q", tt.env.Name, got, tt.want)
		}
	}
}

func TestEnvironmentButtonStyle(t *testing.T) {
	tests := []struct {
		name            string
		displayName     string
		available       int
		hasAssignment   bool
		inQueue         bool
		queuePos        int
		wantTextPrefix  string
		wantStyle       string
	}{
		{"assigned", "Test", 0, true, false, 0, "✅", "default"},
		{"in queue", "Test", 0, false, true, 2, "⏳", "default"},
		{"available", "Test", 3, false, false, 0, "Test", "primary"},
		{"full", "Test", 0, false, false, 0, "🚫", "danger"},
	}

	for _, tt := range tests {
		text, style := environmentButtonStyle(tt.displayName, tt.available, tt.hasAssignment, tt.inQueue, tt.queuePos)
		if style != tt.wantStyle {
			t.Errorf("%s: style = %q, want %q", tt.name, style, tt.wantStyle)
		}
		if len(text) == 0 {
			t.Errorf("%s: button text is empty", tt.name)
		}
	}
}
