package main

import (
	"fmt"
	"log"
	"strings"

	"github.com/slack-go/slack"

	"slack-queue-bot/internal/models"
)

// postEphemeralStatus sends the user-specific queue status as an ephemeral message.
func (app *Application) postEphemeralStatus(userID string) {
	blocks, err := app.NotificationService.CreateQueueStatusBlocksForUser(userID)
	if err != nil {
		log.Printf("Error creating updated status blocks: %v", err)
		return
	}
	_, err = app.SlackClient.PostEphemeral(app.ChannelID, userID, slack.MsgOptionBlocks(blocks...))
	if err != nil {
		log.Printf("Error sending updated ephemeral status: %v", err)
	}
}

// silentStatusUpdate updates existing queue status messages without broadcasting.
func (app *Application) silentStatusUpdate() {
	if err := app.NotificationService.UpdateExistingQueueStatus(); err != nil {
		log.Printf("Error silently updating queue status: %v", err)
	}
}

// getUserQueueItems returns all queue items for a specific user.
func (app *Application) getUserQueueItems(userID string) []models.QueueItem {
	queueStatus := app.QueueService.GetQueueStatus()
	var items []models.QueueItem
	for _, item := range queueStatus.Queue {
		if item.UserID == userID {
			items = append(items, item)
		}
	}
	return items
}

// leaveAllQueues removes a user from all queues and sends messages.
func (app *Application) leaveAllQueues(userID, channelID string) error {
	userItems := app.getUserQueueItems(userID)
	if len(userItems) == 0 {
		_, _, err := app.SlackClient.PostMessage(channelID, slack.MsgOptionText("❌ You are not in any queue", false))
		if err != nil {
			log.Printf("Error sending not in queue message: %v", err)
		}
		return nil
	}

	if err := app.QueueService.LeaveQueue(userID); err != nil {
		log.Printf("Error leaving queues: %v", err)
		errorMsg := fmt.Sprintf("❌ <@%s> failed to leave queues: %s", userID, err.Error())
		_, _, postErr := app.SlackClient.PostMessage(channelID, slack.MsgOptionText(errorMsg, false))
		if postErr != nil {
			log.Printf("Error sending error message: %v", postErr)
		}
		return nil
	}

	var leftQueues []string
	for _, item := range userItems {
		leftQueues = append(leftQueues, fmt.Sprintf("%s/%s", item.Environment, item.Tag))
	}

	message := fmt.Sprintf("✅ <@%s> left %d queue(s): %s",
		userID, len(leftQueues), strings.Join(leftQueues, ", "))
	_, _, err := app.SlackClient.PostMessage(channelID, slack.MsgOptionText(message, false))
	if err != nil {
		log.Printf("Error sending leave queue message: %v", err)
	}

	app.silentStatusUpdate()
	app.postEphemeralStatus(userID)
	return nil
}

// closeModal closes a modal by sending an empty response.
// Slack automatically closes modals on button clicks, so this is a no-op.
func (app *Application) closeModal(event slack.InteractionCallback) error {
	log.Printf("Modal would be closed for user %s", event.User.ID)
	return nil
}
