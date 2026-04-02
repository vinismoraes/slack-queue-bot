package main

import (
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/slack-go/slack"

	"slack-queue-bot/internal/models"
)

// handleInteractive handles interactive events (button clicks, modal actions).
func (app *Application) handleInteractive(event slack.InteractionCallback) error {
	log.Printf("Handling interactive event: type=%s, user=%s", event.Type, event.User.ID)

	// Handle modal submissions
	if event.Type == slack.InteractionTypeViewSubmission {
		return app.handleModalSubmission(event)
	}

	// Extract the action ID from button clicks
	var actionID string
	if event.Type == slack.InteractionTypeBlockActions && len(event.ActionCallback.BlockActions) > 0 {
		actionID = event.ActionCallback.BlockActions[0].ActionID
		log.Printf("Button action ID: %s", actionID)
	}

	switch {
	case actionID == "join_queue":
		return app.handleJoinQueueModal(event)

	case actionID == "leave_queue":
		return app.leaveAllQueues(event.User.ID, event.Channel.ID)

	case actionID == "manage_all":
		return app.handleManageAllModal(event)

	case actionID == "release_tags":
		return app.handleReleaseTagsModal(event)

	case actionID == "confirm_leave_queue":
		return app.handleConfirmLeaveQueue(event)

	case actionID == "cancel_leave_queue":
		return app.closeModal(event)

	case strings.HasPrefix(actionID, "release_tag_"):
		return app.handleReleaseIndividualTag(event, actionID)

	case actionID == "release_all_tags":
		return app.handleReleaseAllTags(event)

	case actionID == "leave_all_queues":
		return app.handleLeaveAllQueuesModal(event)

	case actionID == "abandon_all":
		return app.handleAbandonAll(event)

	case actionID == "refresh_environment_list":
		log.Printf("Refresh environment list clicked for user %s", event.User.ID)
		return app.refreshJoinQueueModal(event)

	case strings.HasPrefix(actionID, "select_env_"):
		return app.handleSelectEnvironment(event, actionID)

	default:
		return app.handleDefaultInteraction(event, actionID)
	}
}

// handleConfirmLeaveQueue processes a confirmed leave queue action.
func (app *Application) handleConfirmLeaveQueue(event slack.InteractionCallback) error {
	if err := app.QueueService.LeaveQueue(event.User.ID); err != nil {
		_, _, postErr := app.SlackClient.PostMessage(event.Channel.ID,
			slack.MsgOptionText(fmt.Sprintf("❌ Failed to leave queue: %s", err.Error()), false))
		if postErr != nil {
			log.Printf("Error sending error message: %v", postErr)
		}
		return err
	}

	message := fmt.Sprintf("✅ <@%s> left the queue", event.User.ID)
	_, _, err := app.SlackClient.PostMessage(event.Channel.ID, slack.MsgOptionText(message, false))
	if err != nil {
		log.Printf("Error sending leave queue message: %v", err)
	}

	app.silentStatusUpdate()
	return app.closeModal(event)
}

// handleReleaseAllTags processes the release all tags button click.
func (app *Application) handleReleaseAllTags(event slack.InteractionCallback) error {
	releasedTags, err := app.QueueService.ReleaseUserTagsBulk(event.User.ID)
	if err != nil {
		_, _, postErr := app.SlackClient.PostMessage(event.Channel.ID,
			slack.MsgOptionText(fmt.Sprintf("❌ Failed to release tags: %s", err.Error()), false))
		if postErr != nil {
			log.Printf("Error sending error message: %v", postErr)
		}
		return err
	}

	message := fmt.Sprintf("✅ <@%s> released all assignments: %s",
		event.User.ID, strings.Join(releasedTags, ", "))
	_, _, err = app.SlackClient.PostMessage(app.ChannelID, slack.MsgOptionText(message, false))
	if err != nil {
		log.Printf("Error sending release all message: %v", err)
	}

	app.silentStatusUpdate()
	app.postEphemeralStatus(event.User.ID)
	return app.showReleaseAllCompletionModal(event, releasedTags)
}

// handleLeaveAllQueuesModal processes the leave all queues button.
func (app *Application) handleLeaveAllQueuesModal(event slack.InteractionCallback) error {
	userItems := app.getUserQueueItems(event.User.ID)
	if len(userItems) == 0 {
		_, _, err := app.SlackClient.PostMessage(event.Channel.ID,
			slack.MsgOptionText("❌ You are not in any queue", false))
		if err != nil {
			log.Printf("Error sending not in queue message: %v", err)
		}
		return app.closeModal(event)
	}

	if err := app.QueueService.LeaveQueue(event.User.ID); err != nil {
		log.Printf("Error leaving queues: %v", err)
		errorMsg := fmt.Sprintf("❌ <@%s> failed to leave queues: %s", event.User.ID, err.Error())
		_, _, postErr := app.SlackClient.PostMessage(event.Channel.ID, slack.MsgOptionText(errorMsg, false))
		if postErr != nil {
			log.Printf("Error sending error message: %v", postErr)
		}
		return app.closeModal(event)
	}

	var leftQueues []string
	for _, item := range userItems {
		leftQueues = append(leftQueues, fmt.Sprintf("%s/%s", item.Environment, item.Tag))
	}

	message := fmt.Sprintf("✅ <@%s> left %d queue(s): %s",
		event.User.ID, len(leftQueues), strings.Join(leftQueues, ", "))
	_, _, err := app.SlackClient.PostMessage(event.Channel.ID, slack.MsgOptionText(message, false))
	if err != nil {
		log.Printf("Error sending leave queue message: %v", err)
	}

	app.silentStatusUpdate()
	return app.closeModal(event)
}

// handleAbandonAll releases all tags and leaves all queues.
func (app *Application) handleAbandonAll(event slack.InteractionCallback) error {
	releasedTags, err := app.QueueService.ReleaseUserTagsBulk(event.User.ID)
	if err != nil {
		log.Printf("Error releasing tags: %v", err)
	}

	userItems := app.getUserQueueItems(event.User.ID)
	var leftQueues []string
	if len(userItems) > 0 {
		if err := app.QueueService.LeaveQueue(event.User.ID); err != nil {
			log.Printf("Error leaving queues during abandon all: %v", err)
		} else {
			for _, item := range userItems {
				leftQueues = append(leftQueues, fmt.Sprintf("%s/%s", item.Environment, item.Tag))
			}
		}
	}

	var messageParts []string
	if len(releasedTags) > 0 {
		messageParts = append(messageParts, fmt.Sprintf("🔓 Released %d tag(s): %s", len(releasedTags), strings.Join(releasedTags, ", ")))
	}
	if len(leftQueues) > 0 {
		messageParts = append(messageParts, fmt.Sprintf("🚪 Left %d queue(s): %s", len(leftQueues), strings.Join(leftQueues, ", ")))
	}

	if len(messageParts) > 0 {
		message := fmt.Sprintf("💥 <@%s> abandoned all: %s",
			event.User.ID, strings.Join(messageParts, " | "))
		_, _, err := app.SlackClient.PostMessage(app.ChannelID, slack.MsgOptionText(message, false))
		if err != nil {
			log.Printf("Error sending abandon all message: %v", err)
		}

		app.silentStatusUpdate()
		app.postEphemeralStatus(event.User.ID)
	}

	return app.closeModal(event)
}

// handleSelectEnvironment processes an environment selection button click.
func (app *Application) handleSelectEnvironment(event slack.InteractionCallback, actionID string) error {
	log.Printf("Environment button clicked - TriggerID: %s, UserID: %s, ChannelID: %s",
		event.TriggerID, event.User.ID, event.Channel.ID)

	envName := strings.TrimPrefix(actionID, "select_env_")
	// Remove trailing numeric index (_X) if present
	if lastUnderscore := strings.LastIndex(envName, "_"); lastUnderscore != -1 {
		if _, err := strconv.Atoi(envName[lastUnderscore+1:]); err == nil {
			envName = envName[:lastUnderscore]
		}
	}
	log.Printf("Extracted environment name: %s", envName)
	return app.handleJoinQueueStep2Modal(event, envName)
}

// handleReleaseIndividualTag processes individual tag release button clicks.
func (app *Application) handleReleaseIndividualTag(event slack.InteractionCallback, actionID string) error {
	log.Printf("Processing individual tag release for user %s, actionID %s", event.User.ID, actionID)

	parts := strings.Split(actionID, "_")
	if len(parts) < 3 {
		_, _, err := app.SlackClient.PostMessage(event.User.ID,
			slack.MsgOptionText("❌ Invalid tag release request format.", false))
		return err
	}

	// Reconstruct environment and tag name (handling underscores in names)
	environment := parts[2]
	tagName := strings.Join(parts[3:], "_")

	if err := app.QueueService.ReleaseSpecificTag(event.User.ID, environment, tagName); err != nil {
		_, _, postErr := app.SlackClient.PostMessage(event.User.ID,
			slack.MsgOptionText(fmt.Sprintf("❌ Failed to release %s/%s: %s", environment, tagName, err.Error()), false))
		if postErr != nil {
			log.Printf("Error sending error message: %v", postErr)
		}
		return err
	}

	if err := app.NotificationService.BroadcastOrUpdateQueueStatus(); err != nil {
		log.Printf("Error auto-updating queue status after individual tag release: %v", err)
	}

	return app.refreshReleaseTagsModal(event)
}

// handleDefaultInteraction routes unhandled interactions to the generic SlackHandler.
func (app *Application) handleDefaultInteraction(event slack.InteractionCallback, actionID string) error {
	slackEvent := &models.SlackEvent{
		Type:      actionID,
		UserID:    event.User.ID,
		ChannelID: event.Channel.ID,
	}

	response, err := app.SlackHandler.HandleInteraction(slackEvent)
	if err != nil {
		log.Printf("Error handling interaction: %v", err)
		return err
	}

	if response == nil {
		return nil
	}

	if response.Success {
		if response.Message != "" {
			_, _, err := app.SlackClient.PostMessage(event.Channel.ID, slack.MsgOptionText(response.Message, false))
			if err != nil {
				log.Printf("Error sending interaction response: %v", err)
			}
		}

		// Auto-update status after state-changing actions
		switch actionID {
		case "leave_queue", "check_position":
			app.silentStatusUpdate()
		case "assign_next":
			if err := app.NotificationService.BroadcastOrUpdateQueueStatus(); err != nil {
				log.Printf("Error auto-updating queue status after %s: %v", actionID, err)
			}
		}
	} else {
		errorMsg := "❌ " + response.Error
		_, _, err := app.SlackClient.PostMessage(event.Channel.ID, slack.MsgOptionText(errorMsg, false))
		if err != nil {
			log.Printf("Error sending interaction error: %v", err)
		}
	}

	return nil
}
