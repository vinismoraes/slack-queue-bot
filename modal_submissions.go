package main

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/slack-go/slack"

	"slack-queue-bot/internal/utils"
)

// handleModalSubmission routes modal form submissions to the appropriate handler.
func (app *Application) handleModalSubmission(event slack.InteractionCallback) error {
	log.Printf("Handling modal submission: callbackID='%s', user=%s", event.CallbackID, event.User.ID)
	log.Printf("View details: ID=%s, CallbackID=%s", event.View.ID, event.View.CallbackID)

	callbackID := event.CallbackID
	if callbackID == "" {
		callbackID = event.View.CallbackID
		log.Printf("Using view callback ID: %s", callbackID)
	}

	if callbackID == "join_queue_modal" || strings.HasPrefix(callbackID, "join_queue_step2_") || strings.HasPrefix(callbackID, "join_step2_") {
		return app.handleJoinQueueModalSubmission(event)
	}

	if callbackID == "release_tags_modal" {
		return app.handleReleaseTagsModalSubmission(event)
	}

	log.Printf("No handler found for callback ID: %s", callbackID)
	return nil
}

// handleJoinQueueModalSubmission processes the join queue modal form data.
func (app *Application) handleJoinQueueModalSubmission(event slack.InteractionCallback) error {
	log.Printf("Processing join queue modal submission for user %s", event.User.ID)

	values := event.View.State.Values

	callbackID := event.CallbackID
	if callbackID == "" {
		callbackID = event.View.CallbackID
	}

	// Extract environment from callback ID
	environment := extractEnvironment(callbackID)
	if environment == "" {
		environment = extractEnvironmentFromValues(values)
	}

	// Get selected tags
	tags := extractTags(values)

	// Get duration
	configSettings := app.ConfigService.GetSettings()
	defaultDurationStr := configSettings.MinDuration.String()
	durationStr := extractDuration(values, defaultDurationStr)

	duration, err := time.ParseDuration(durationStr)
	if err != nil {
		log.Printf("Error parsing duration %s: %v", durationStr, err)
		duration = 3 * time.Hour
	}

	// Get user info
	user, err := app.SlackClient.GetUserInfo(event.User.ID)
	if err != nil {
		log.Printf("Error getting user info: %v", err)
		user = &slack.User{Name: event.User.ID}
	}

	// Suppress individual notifications for multi-tag scenarios
	if len(tags) > 1 {
		app.QueueService.SetSuppressIndividualNotifications(true)
		defer app.QueueService.SetSuppressIndividualNotifications(false)
	}

	immediateAssignments, queueJoins, errorMessages, successfulTags := app.processTags(
		event.User.ID, user.Name, environment, tags, duration)

	// Send result messages
	app.sendJoinResultMessages(event.User.ID, environment, duration, tags,
		immediateAssignments, queueJoins, errorMessages)

	if len(successfulTags) == 0 && len(queueJoins) == 0 {
		return fmt.Errorf("failed to process any tags")
	}

	// Send updated ephemeral status
	if len(successfulTags) > 0 || len(queueJoins) > 0 {
		time.Sleep(100 * time.Millisecond)
		app.postEphemeralStatus(event.User.ID)
	}

	return nil
}

// processTags processes each selected tag for queue joining.
func (app *Application) processTags(userID, username, environment string, tags []string, duration time.Duration) (
	immediateAssignments, queueJoins, errorMessages, successfulTags []string,
) {
	for _, tag := range tags {
		log.Printf("Processing tag: %s", tag)

		queueStatus := app.QueueService.GetQueueStatus()
		var tagAvailable bool
		for _, env := range queueStatus.Environments {
			if env.Name == environment {
				if tagObj, exists := env.Tags[tag]; exists && tagObj.Status == "available" {
					tagAvailable = true
					break
				}
			}
		}

		err := app.QueueService.JoinQueue(userID, username, environment, tag, duration)
		if err != nil {
			log.Printf("Error processing tag %s: %v", tag, err)
			if tagAvailable {
				errorMessages = append(errorMessages, fmt.Sprintf("%s (already assigned/queued)", tag))
			} else {
				errorMessages = append(errorMessages, fmt.Sprintf("%s (queue full/already queued)", tag))
			}
			continue
		}

		if tagAvailable {
			userPosition := app.QueueService.GetUserPosition(userID)
			if userPosition.Position == -1 {
				log.Printf("User %s was immediately assigned to %s/%s", userID, environment, tag)
				immediateAssignments = append(immediateAssignments, tag)
			} else {
				log.Printf("User %s was added to queue for %s/%s (unexpected)", userID, environment, tag)
				queueJoins = append(queueJoins, tag)
			}
		} else {
			log.Printf("User %s added to queue for %s/%s", userID, environment, tag)
			queueJoins = append(queueJoins, tag)
		}

		successfulTags = append(successfulTags, tag)
	}
	return
}

// sendJoinResultMessages sends appropriate messages after join queue processing.
func (app *Application) sendJoinResultMessages(
	userID, environment string, duration time.Duration, tags []string,
	immediateAssignments, queueJoins, errorMessages []string,
) {
	if len(tags) > 1 {
		// Multi-tag: consolidated summary
		var summaryParts []string
		if len(immediateAssignments) > 0 {
			summaryParts = append(summaryParts, fmt.Sprintf("🎉 *Immediately assigned:* %s", strings.Join(immediateAssignments, ", ")))
		}
		if len(queueJoins) > 0 {
			summaryParts = append(summaryParts, fmt.Sprintf("⏳ *Added to queue:* %s", strings.Join(queueJoins, ", ")))
		}
		if len(errorMessages) > 0 {
			summaryParts = append(summaryParts, fmt.Sprintf("❌ *Failed:* %s", strings.Join(errorMessages, ", ")))
		}

		displayEnvName := utils.TitleCase(strings.ReplaceAll(environment, "-", " "))
		summaryText := fmt.Sprintf("*<@%s> requested tags in %s (%s):*\n%s",
			userID, displayEnvName, utils.FormatDuration(duration), strings.Join(summaryParts, "\n"))

		_, _, err := app.SlackClient.PostMessage(app.ChannelID, slack.MsgOptionText(summaryText, false))
		if err != nil {
			log.Printf("Error sending consolidated summary message: %v", err)
		}
	} else {
		// Single tag
		if len(immediateAssignments) > 0 && len(tags) > 1 {
			message := fmt.Sprintf("🎉 <@%s> immediately assigned: *%s* in *%s* (%s)",
				userID, strings.Join(immediateAssignments, ", "), environment, utils.FormatDuration(duration))
			_, _, err := app.SlackClient.PostMessage(app.ChannelID, slack.MsgOptionText(message, false))
			if err != nil {
				log.Printf("Error sending immediate assignment message: %v", err)
			}
		}

		if len(queueJoins) > 0 {
			message := fmt.Sprintf("✅ <@%s> joined the queue for *%s / %s* (%s)",
				userID, environment, strings.Join(queueJoins, ", "), utils.FormatDuration(duration))
			_, _, err := app.SlackClient.PostMessage(app.ChannelID, slack.MsgOptionText(message, false))
			if err != nil {
				log.Printf("Error sending queue join message: %v", err)
			}
		}
	}
}

// handleReleaseTagsModalSubmission processes the release tags modal form data.
func (app *Application) handleReleaseTagsModalSubmission(event slack.InteractionCallback) error {
	log.Printf("Processing release tags modal submission for user %s", event.User.ID)

	if event.View.State == nil {
		_, _, err := app.SlackClient.PostMessage(event.User.ID,
			slack.MsgOptionText("❌ Could not access form data.", false))
		return err
	}
	values := event.View.State.Values

	var tagsToRelease []string
	if releaseBlock, exists := values["release_tags_block"]; exists {
		if releaseValue, exists := releaseBlock["release_tags_select"]; exists {
			if releaseValue.SelectedOptions != nil {
				for _, option := range releaseValue.SelectedOptions {
					tagsToRelease = append(tagsToRelease, option.Value)
				}
			}
		}
	}

	if len(tagsToRelease) == 0 {
		_, _, err := app.SlackClient.PostMessage(event.User.ID,
			slack.MsgOptionText("❌ No tags selected for release.", false))
		return err
	}

	var releasedTags []string
	var errors []string

	for _, tagSpec := range tagsToRelease {
		parts := strings.Split(tagSpec, "/")
		if len(parts) != 2 {
			errors = append(errors, fmt.Sprintf("invalid tag format: %s", tagSpec))
			continue
		}

		if err := app.QueueService.ReleaseSpecificTag(event.User.ID, parts[0], parts[1]); err != nil {
			errors = append(errors, fmt.Sprintf("failed to release %s: %s", tagSpec, err.Error()))
		} else {
			releasedTags = append(releasedTags, tagSpec)
		}
	}

	if len(releasedTags) > 0 {
		message := fmt.Sprintf("✅ Successfully released %d tag(s): %s",
			len(releasedTags), strings.Join(releasedTags, ", "))
		if len(errors) > 0 {
			message += fmt.Sprintf("\n⚠️ Some releases failed: %s", strings.Join(errors, ", "))
		}
		_, _, err := app.SlackClient.PostMessage(app.ChannelID, slack.MsgOptionText(message, false))
		if err != nil {
			log.Printf("Error sending release success message: %v", err)
		}
	} else {
		message := fmt.Sprintf("❌ Failed to release any tags: %s", strings.Join(errors, ", "))
		_, _, err := app.SlackClient.PostMessage(event.User.ID, slack.MsgOptionText(message, false))
		if err != nil {
			log.Printf("Error sending release error message: %v", err)
		}
	}

	app.silentStatusUpdate()
	return nil
}

// --- Form value extraction helpers ---

func extractEnvironment(callbackID string) string {
	if strings.HasPrefix(callbackID, "join_step2_") {
		envName := strings.TrimPrefix(callbackID, "join_step2_")
		return strings.ReplaceAll(envName, "_", "-")
	}
	if strings.HasPrefix(callbackID, "join_queue_step2_") {
		return strings.TrimPrefix(callbackID, "join_queue_step2_")
	}
	return ""
}

func extractEnvironmentFromValues(values map[string]map[string]slack.BlockAction) string {
	if envBlock, exists := values["environment_hidden"]; exists {
		if envValue, exists := envBlock["environment"]; exists {
			return strings.TrimSpace(envValue.Value)
		}
	}
	if envBlock, exists := values["environment_select"]; exists {
		if envValue, exists := envBlock["environment"]; exists {
			return envValue.SelectedOption.Value
		}
	}
	return ""
}

func extractTags(values map[string]map[string]slack.BlockAction) []string {
	var tags []string
	if tagBlock, exists := values["tag_select_block"]; exists {
		if tagValue, exists := tagBlock["tag_select_action"]; exists {
			if tagValue.SelectedOptions != nil {
				for _, option := range tagValue.SelectedOptions {
					tags = append(tags, strings.TrimSpace(option.Value))
				}
			}
		}
	}

	// Fallback to old single-tag input
	if len(tags) == 0 {
		if tagBlock, exists := values["tag_input_block"]; exists {
			if tagValue, exists := tagBlock["tag_action"]; exists {
				if tag := strings.TrimSpace(tagValue.Value); tag != "" {
					tags = append(tags, tag)
				}
			}
		}
	}
	if len(tags) == 0 {
		if tagBlock, exists := values["tag_input"]; exists {
			if tagValue, exists := tagBlock["tag"]; exists {
				if tag := strings.TrimSpace(tagValue.Value); tag != "" {
					tags = append(tags, tag)
				}
			}
		}
	}
	return tags
}

func extractDuration(values map[string]map[string]slack.BlockAction, defaultDuration string) string {
	durationStr := defaultDuration
	if durationBlock, exists := values["duration_input_block"]; exists {
		if durationValue, exists := durationBlock["duration_action"]; exists {
			durationStr = durationValue.SelectedOption.Value
		}
	}
	// Fallback to old action IDs
	if durationStr == defaultDuration {
		if durationBlock, exists := values["duration_select_block"]; exists {
			if durationValue, exists := durationBlock["duration_select_action"]; exists {
				durationStr = durationValue.SelectedOption.Value
			}
		}
	}
	if durationStr == defaultDuration {
		if durationBlock, exists := values["duration_select"]; exists {
			if durationValue, exists := durationBlock["duration"]; exists {
				durationStr = durationValue.SelectedOption.Value
			}
		}
	}
	return durationStr
}
