package main

import (
	"log"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"

	"slack-queue-bot/internal/models"
)

// handleEventsAPI handles Events API events.
func (app *Application) handleEventsAPI(event slackevents.EventsAPIEvent) error {
	switch event.Type {
	case slackevents.CallbackEvent:
		innerEvent := event.InnerEvent
		switch ev := innerEvent.Data.(type) {
		case *slackevents.AppMentionEvent:
			slackEvent := &models.SlackEvent{
				Type:      "app_mention",
				UserID:    ev.User,
				ChannelID: ev.Channel,
				Text:      ev.Text,
				Timestamp: ev.TimeStamp,
			}
			response, err := app.SlackHandler.HandleAppMention(slackEvent)
			if err != nil {
				log.Printf("Error handling app mention: %v", err)
				return err
			}

			if response != nil {
				sendEventResponse(app, response, ev.Channel, ev.User)
			}
			return nil
		}
	}
	return nil
}

// sendEventResponse dispatches a command response to the appropriate Slack channel.
func sendEventResponse(app *Application, response *models.CommandResponse, channelID, userID string) {
	if response.Success {
		if response.Message == "" {
			return
		}

		// Special handling for status command — send ephemeral with user-specific buttons
		if response.Message == "status" && response.IsEphemeral {
			blocks, err := app.NotificationService.CreateQueueStatusBlocksForUser(userID)
			if err != nil {
				log.Printf("Error creating user-specific status blocks: %v", err)
				_, _, err := app.SlackClient.PostMessage(userID, slack.MsgOptionText("❌ Failed to get status", false))
				if err != nil {
					log.Printf("Error sending fallback error: %v", err)
				}
				return
			}
			_, err = app.SlackClient.PostEphemeral(channelID, userID, slack.MsgOptionBlocks(blocks...))
			if err != nil {
				log.Printf("Error sending ephemeral status: %v", err)
			}
			return
		}

		if response.IsEphemeral {
			_, err := app.SlackClient.PostEphemeral(channelID, userID, slack.MsgOptionText(response.Message, false))
			if err != nil {
				log.Printf("Error sending ephemeral response: %v", err)
			}
		} else {
			_, _, err := app.SlackClient.PostMessage(channelID, slack.MsgOptionText(response.Message, false))
			if err != nil {
				log.Printf("Error sending response message: %v", err)
			}
		}
	} else {
		errorMsg := "❌ " + response.Error
		if response.IsEphemeral {
			_, err := app.SlackClient.PostEphemeral(channelID, userID, slack.MsgOptionText(errorMsg, false))
			if err != nil {
				log.Printf("Error sending ephemeral error message: %v", err)
			}
		} else {
			_, _, err := app.SlackClient.PostMessage(channelID, slack.MsgOptionText(errorMsg, false))
			if err != nil {
				log.Printf("Error sending error message: %v", err)
			}
		}
	}
}
