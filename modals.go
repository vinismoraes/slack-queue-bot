package main

import (
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/slack-go/slack"

	"slack-queue-bot/internal/models"
	"slack-queue-bot/internal/utils"
)

// handleJoinQueueModal opens the first step modal for environment selection.
func (app *Application) handleJoinQueueModal(event slack.InteractionCallback) error {
	log.Printf("Opening join queue modal (step 1) for user %s", event.User.ID)
	return app.openJoinQueueModalWithFreshData(event.TriggerID, event.User.ID)
}

// openJoinQueueModalWithFreshData opens the modal with fresh environment data.
func (app *Application) openJoinQueueModalWithFreshData(triggerID, userID string) error {
	queueStatus := app.QueueService.GetQueueStatus()
	if queueStatus == nil || queueStatus.Environments == nil || len(queueStatus.Environments) == 0 {
		log.Printf("Error: No environments available for modal")
		return fmt.Errorf("no environments available")
	}

	blocks := app.buildEnvironmentSelectionBlocks(queueStatus, userID)

	modalRequest := slack.ModalViewRequest{
		Type:       slack.ViewType("modal"),
		Title:      slack.NewTextBlockObject("plain_text", "Join Queue - Step 1", false, false),
		Close:      slack.NewTextBlockObject("plain_text", "Cancel", false, false),
		Blocks:     slack.Blocks{BlockSet: blocks},
		CallbackID: "join_queue_step1_modal",
	}

	_, err := app.SlackClient.OpenView(triggerID, modalRequest)
	if err != nil {
		log.Printf("Error opening modal: %v", err)
		return err
	}

	log.Printf("Successfully opened join queue modal (step 1) for user %s", userID)
	return nil
}

// refreshJoinQueueModal refreshes the environment list in the step 1 modal.
func (app *Application) refreshJoinQueueModal(event slack.InteractionCallback) error {
	log.Printf("Refreshing join queue modal for user %s", event.User.ID)

	queueStatus := app.QueueService.GetQueueStatus()
	blocks := app.buildEnvironmentSelectionBlocks(queueStatus, event.User.ID)

	modalRequest := slack.ModalViewRequest{
		Type:       slack.ViewType("modal"),
		Title:      slack.NewTextBlockObject("plain_text", "Join Queue - Step 1", false, false),
		Close:      slack.NewTextBlockObject("plain_text", "Cancel", false, false),
		Blocks:     slack.Blocks{BlockSet: blocks},
		CallbackID: "join_queue_step1_modal",
	}

	_, err := app.SlackClient.UpdateView(modalRequest, "", "", event.View.ID)
	if err != nil {
		log.Printf("Error updating modal: %v", err)
		return err
	}

	log.Printf("Successfully refreshed join queue modal for user %s", event.User.ID)
	return nil
}

// buildEnvironmentSelectionBlocks creates the Slack blocks for the environment selection modal.
func (app *Application) buildEnvironmentSelectionBlocks(queueStatus *models.QueueStatus, userID string) []slack.Block {
	sortedEnvNames := sortedEnvironmentNames(queueStatus.Environments)

	var environmentButtons []slack.BlockElement
	for _, envName := range sortedEnvNames {
		env := queueStatus.Environments[envName]
		availableCount, userHasAssignment, userInQueue, userQueuePosition := analyzeEnvironmentForUser(env, queueStatus.Queue, userID)

		displayName := environmentDisplayName(env)
		buttonText, buttonStyle := environmentButtonStyle(displayName, availableCount, userHasAssignment, userInQueue, userQueuePosition)

		button := slack.NewButtonBlockElement(fmt.Sprintf("select_env_%s", env.Name), env.Name,
			slack.NewTextBlockObject("plain_text", buttonText, true, false))
		button.Style = slack.Style(buttonStyle)
		environmentButtons = append(environmentButtons, button)
	}

	var blocks []slack.Block

	// Header with refresh button
	blocks = append(blocks, slack.NewSectionBlock(
		slack.NewTextBlockObject("mrkdwn", "*🎯 Select Environment*\nChoose the environment where you want to join the queue:", false, false),
		nil,
		&slack.Accessory{
			ButtonElement: &slack.ButtonBlockElement{
				Type:     slack.METButton,
				ActionID: "refresh_environment_list",
				Text:     slack.NewTextBlockObject("plain_text", "🔄 Refresh", false, false),
				Style:    slack.StyleDefault,
				Value:    "refresh",
			},
		},
	))

	// Environment buttons in rows of 2
	for i := 0; i < len(environmentButtons); i += 2 {
		var rowButtons []slack.BlockElement
		rowButtons = append(rowButtons, environmentButtons[i])
		if i+1 < len(environmentButtons) {
			rowButtons = append(rowButtons, environmentButtons[i+1])
		}
		blocks = append(blocks, slack.NewActionBlock("", rowButtons...))
	}

	return blocks
}

// handleJoinQueueStep2Modal opens the second step modal for tag and duration selection.
func (app *Application) handleJoinQueueStep2Modal(event slack.InteractionCallback, environment string) error {
	log.Printf("Opening join queue modal (step 2) for user %s, environment %s", event.User.ID, environment)

	queueStatus := app.QueueService.GetQueueStatus()

	// Check if user is already queued for this environment
	for _, queueItem := range queueStatus.Queue {
		if queueItem.UserID == event.User.ID && queueItem.Environment == environment {
			errorModal := slack.ModalViewRequest{
				Type:  slack.ViewType("modal"),
				Title: slack.NewTextBlockObject("plain_text", "Already in Queue", false, false),
				Close: slack.NewTextBlockObject("plain_text", "Close", false, false),
				Blocks: slack.Blocks{BlockSet: []slack.Block{
					slack.NewSectionBlock(
						slack.NewTextBlockObject("mrkdwn",
							fmt.Sprintf("⏳ *Already in queue*\n\nYou are already queued for *%s/%s* in this environment",
								queueItem.Environment, queueItem.Tag), false, false),
						nil, nil,
					),
				}},
			}
			_, err := app.SlackClient.UpdateView(errorModal, "", "", event.View.ID)
			return err
		}
	}

	blocks := app.buildStep2Blocks(queueStatus, environment, event.User.ID)

	// Determine if there are selectable tags
	hasSelectableTags := false
	if env, exists := queueStatus.Environments[environment]; exists {
		for _, tag := range env.Tags {
			if tag.Status == "available" || (tag.Status == "occupied" && tag.AssignedTo != event.User.ID) {
				hasSelectableTags = true
				break
			}
		}
	}

	var modalRequest slack.ModalViewRequest
	if hasSelectableTags {
		modalRequest = slack.ModalViewRequest{
			Type:       slack.ViewType("modal"),
			Title:      slack.NewTextBlockObject("plain_text", "Join Queue - Step 2", false, false),
			Close:      slack.NewTextBlockObject("plain_text", "Cancel", false, false),
			Submit:     slack.NewTextBlockObject("plain_text", "Join Queue", false, false),
			Blocks:     slack.Blocks{BlockSet: blocks},
			CallbackID: fmt.Sprintf("join_step2_%s", strings.ReplaceAll(environment, "-", "_")),
		}
	} else {
		modalRequest = slack.ModalViewRequest{
			Type:       slack.ViewType("modal"),
			Title:      slack.NewTextBlockObject("plain_text", "Join Queue - Step 2", false, false),
			Close:      slack.NewTextBlockObject("plain_text", "Close", false, false),
			Blocks:     slack.Blocks{BlockSet: blocks},
			CallbackID: fmt.Sprintf("join_step2_%s", strings.ReplaceAll(environment, "-", "_")),
		}
	}

	response, err := app.SlackClient.UpdateView(modalRequest, "", "", event.View.ID)
	if err != nil {
		log.Printf("Error opening step 2 modal: %v", err)
		if event.Channel.ID != "" {
			_, _, err = app.SlackClient.PostMessage(event.Channel.ID, slack.MsgOptionText(
				fmt.Sprintf("❌ Could not open modal for %s. Error: %v", environment, err), false))
		}
		return err
	}

	log.Printf("Successfully opened modal, response: %+v", response)
	return nil
}

// buildStep2Blocks creates the Slack blocks for step 2 (tag + duration selection).
func (app *Application) buildStep2Blocks(status *models.QueueStatus, environment, userID string) []slack.Block {
	var blocks []slack.Block
	var tagOptions []*slack.OptionBlockObject
	var occupiedTags []string
	var availableCount int

	if env, exists := status.Environments[environment]; exists {
		var allTags []string
		for tagName := range env.Tags {
			allTags = append(allTags, tagName)
		}
		sort.Strings(allTags)

		for _, tagName := range allTags {
			tag := env.Tags[tagName]
			displayTagName := utils.TitleCase(strings.ReplaceAll(tagName, "-", " "))

			if tag.Status == "available" {
				availableCount++
				tagOptions = append(tagOptions, slack.NewOptionBlockObject(
					tagName,
					slack.NewTextBlockObject("plain_text", displayTagName, false, false),
					slack.NewTextBlockObject("plain_text", "🟢 available", false, false),
				))
			} else if tag.Status == "occupied" {
				if tag.AssignedTo == userID {
					continue
				}
				occupiedTags = append(occupiedTags, displayTagName)
				tagOptions = append(tagOptions, slack.NewOptionBlockObject(
					tagName,
					slack.NewTextBlockObject("plain_text", displayTagName, false, false),
					slack.NewTextBlockObject("plain_text", "🔵 in use (queue)", false, false),
				))
			}
		}
	}

	// Environment info section
	displayEnvName := environmentDisplayNameByKey(status, environment)
	occupiedCount := len(occupiedTags)

	var userAssignedCount int
	var userAssignedTags []string
	if env, exists := status.Environments[environment]; exists {
		for tagName, tag := range env.Tags {
			if tag.Status == "occupied" && tag.AssignedTo == userID {
				userAssignedCount++
				userAssignedTags = append(userAssignedTags, utils.TitleCase(strings.ReplaceAll(tagName, "-", " ")))
			}
		}
	}

	infoText := fmt.Sprintf("*Environment:* %s\n", displayEnvName)
	infoText += fmt.Sprintf("🟢 *%d available* • 🔵 *%d in use by others* • 📋 *%d selectable*",
		availableCount, occupiedCount, len(tagOptions))
	if userAssignedCount > 0 {
		infoText += fmt.Sprintf("\n📌 *You already have %d assigned:* %s", userAssignedCount, strings.Join(userAssignedTags, ", "))
	}
	if len(occupiedTags) > 0 {
		infoText += fmt.Sprintf("\n🔵 *In use by others:* %s", strings.Join(occupiedTags, ", "))
	}

	blocks = append(blocks, slack.NewSectionBlock(
		slack.NewTextBlockObject("mrkdwn", infoText, false, false),
		nil, nil,
	))

	// Tag multi-select
	if len(tagOptions) > 0 {
		multiSelectElement := &slack.MultiSelectBlockElement{
			Type:        slack.MultiOptTypeStatic,
			ActionID:    "tag_select_action",
			Placeholder: slack.NewTextBlockObject("plain_text", "Choose one or more tags", false, false),
			Options:     tagOptions,
		}
		tagInputBlock := slack.NewInputBlock(
			"tag_select_block",
			slack.NewTextBlockObject("plain_text", "Tags *", false, false),
			slack.NewTextBlockObject("plain_text", "Select tags to reserve (available) or queue for (occupied)", false, false),
			multiSelectElement,
		)
		tagInputBlock.Optional = false
		blocks = append(blocks, tagInputBlock)
	} else {
		blocks = append(blocks, slack.NewSectionBlock(
			slack.NewTextBlockObject("mrkdwn", "❌ *No available tags* in this environment. All tags are currently occupied or in maintenance.", false, false),
			nil, nil,
		))
	}

	// Duration selection
	if len(tagOptions) > 0 {
		blocks = append(blocks, app.buildDurationBlock()...)
	}

	return blocks
}

// buildDurationBlock creates the duration selection input block.
func (app *Application) buildDurationBlock() []slack.Block {
	configSettings := app.ConfigService.GetSettings()
	minDuration := configSettings.MinDuration.ToDuration()
	maxDuration := configSettings.MaxDuration.ToDuration()

	var durationOptions []*slack.OptionBlockObject
	for d := minDuration; d <= maxDuration; d += 30 * time.Minute {
		durationStr := d.String()
		hours := int(d.Hours())
		minutes := int(d.Minutes()) % 60

		var readableText string
		switch {
		case hours == 0:
			readableText = fmt.Sprintf("%d minutes", minutes)
		case minutes == 0 && hours == 1:
			readableText = "1 hour"
		case minutes == 0:
			readableText = fmt.Sprintf("%d hours", hours)
		case hours == 1:
			readableText = fmt.Sprintf("1 hour %d minutes", minutes)
		default:
			readableText = fmt.Sprintf("%d hours %d minutes", hours, minutes)
		}

		durationOptions = append(durationOptions, slack.NewOptionBlockObject(
			durationStr,
			slack.NewTextBlockObject("plain_text", readableText, false, false),
			nil,
		))
	}

	durationElement := slack.NewOptionsSelectBlockElement(
		slack.OptTypeStatic,
		slack.NewTextBlockObject("plain_text", "Select duration", false, false),
		"duration_action",
		durationOptions...,
	)
	if len(durationOptions) > 0 {
		durationElement.InitialOption = durationOptions[0]
	}

	durationInputBlock := slack.NewInputBlock(
		"duration_input_block",
		slack.NewTextBlockObject("plain_text", "Duration *", false, false),
		slack.NewTextBlockObject("plain_text", "How long do you need the environment?", false, false),
		durationElement,
	)

	return []slack.Block{durationInputBlock}
}

// handleReleaseTagsModal opens a modal for releasing tags.
func (app *Application) handleReleaseTagsModal(event slack.InteractionCallback) error {
	log.Printf("Opening release tags modal for user %s", event.User.ID)

	userAssignments := app.getUserAssignments(event.User.ID)

	if len(userAssignments) == 0 {
		_, _, err := app.SlackClient.PostMessage(event.Channel.ID,
			slack.MsgOptionText("❌ You have no active assignments to release.", false))
		return err
	}

	if len(userAssignments) == 1 {
		assignment := userAssignments[0]
		return app.QueueService.ReleaseSpecificTag(event.User.ID, assignment.Environment, assignment.Name)
	}

	blocks := buildReleaseTagsBlocks(userAssignments)

	modalRequest := slack.ModalViewRequest{
		Type:       slack.ViewType("modal"),
		Title:      slack.NewTextBlockObject("plain_text", "Release Tags", false, false),
		Close:      slack.NewTextBlockObject("plain_text", "Cancel", false, false),
		Blocks:     slack.Blocks{BlockSet: blocks},
		CallbackID: "release_tags_modal",
	}

	_, openErr := app.SlackClient.OpenView(event.TriggerID, modalRequest)
	if openErr != nil {
		log.Printf("Error opening release tags modal: %v", openErr)
		_, _, postErr := app.SlackClient.PostMessage(event.Channel.ID,
			slack.MsgOptionText("❌ Could not open release modal.", false))
		if postErr != nil {
			log.Printf("Error sending fallback message: %v", postErr)
		}
		return openErr
	}

	log.Printf("Successfully opened release tags modal for user %s", event.User.ID)
	return nil
}

// refreshReleaseTagsModal refreshes the release tags modal with fresh data.
func (app *Application) refreshReleaseTagsModal(event slack.InteractionCallback) error {
	log.Printf("Refreshing release tags modal for user %s", event.User.ID)

	userAssignments := app.getUserAssignments(event.User.ID)

	if len(userAssignments) == 0 {
		noAssignmentsModal := slack.ModalViewRequest{
			Type:  slack.ViewType("modal"),
			Title: slack.NewTextBlockObject("plain_text", "Release Tags", false, false),
			Close: slack.NewTextBlockObject("plain_text", "Close", false, false),
			Blocks: slack.Blocks{BlockSet: []slack.Block{
				slack.NewSectionBlock(
					slack.NewTextBlockObject("mrkdwn", "✅ *All tags released!*\nYou have no active assignments to release.", false, false),
					nil, nil,
				),
			}},
		}
		_, err := app.SlackClient.UpdateView(noAssignmentsModal, "", "", event.View.ID)
		return err
	}

	blocks := buildReleaseTagsBlocks(userAssignments)

	modalRequest := slack.ModalViewRequest{
		Type:       slack.ViewType("modal"),
		Title:      slack.NewTextBlockObject("plain_text", "Release Tags", false, false),
		Close:      slack.NewTextBlockObject("plain_text", "Cancel", false, false),
		Blocks:     slack.Blocks{BlockSet: blocks},
		CallbackID: "release_tags_modal",
	}

	_, err := app.SlackClient.UpdateView(modalRequest, "", "", event.View.ID)
	if err != nil {
		log.Printf("Error updating release tags modal: %v", err)
		return err
	}

	log.Printf("Successfully refreshed release tags modal for user %s", event.User.ID)
	return nil
}

// showReleaseAllCompletionModal updates the modal to show that all tags have been released.
func (app *Application) showReleaseAllCompletionModal(event slack.InteractionCallback, releasedTags []string) error {
	log.Printf("Showing release all completion modal for user %s", event.User.ID)

	completionText := "✅ *All tags released!*\n\nYou have successfully released all your assignments"
	if len(releasedTags) > 0 {
		completionText += fmt.Sprintf(":\n\n• %s", strings.Join(releasedTags, "\n• "))
	}
	completionText += "\n\nAll tags are now available for other users to reserve."

	completionModal := slack.ModalViewRequest{
		Type:  slack.ViewType("modal"),
		Title: slack.NewTextBlockObject("plain_text", "Release Tags - Complete", false, false),
		Close: slack.NewTextBlockObject("plain_text", "Close", false, false),
		Blocks: slack.Blocks{BlockSet: []slack.Block{
			slack.NewSectionBlock(
				slack.NewTextBlockObject("mrkdwn", completionText, false, false),
				nil, nil,
			),
		}},
	}

	_, err := app.SlackClient.UpdateView(completionModal, "", "", event.View.ID)
	if err != nil {
		log.Printf("Error updating modal to show completion: %v", err)
		return err
	}

	log.Printf("Successfully updated modal to show completion for user %s", event.User.ID)
	return nil
}

// handleManageAllModal opens a modal for users who have both assignments and queue positions.
func (app *Application) handleManageAllModal(event slack.InteractionCallback) error {
	log.Printf("Opening manage all modal for user %s", event.User.ID)

	userAssignments := app.getUserAssignments(event.User.ID)
	userQueueItems := app.getUserQueueItems(event.User.ID)

	var blocks []slack.Block

	blocks = append(blocks, slack.NewSectionBlock(
		slack.NewTextBlockObject("mrkdwn", "*⚙️ Manage All*\nYou have both assignments and queue positions. Choose what you'd like to do:", false, false),
		nil, nil,
	))

	if len(userAssignments) > 0 {
		assignmentText := "*🎉 Your Active Assignments:*\n"
		for _, tag := range userAssignments {
			timeLeft := tag.ExpiresAt.Sub(time.Now())
			assignmentText += fmt.Sprintf("• %s/%s (expires in %s)\n", tag.Environment, tag.Name, utils.FormatDuration(timeLeft))
		}
		blocks = append(blocks, slack.NewSectionBlock(
			slack.NewTextBlockObject("mrkdwn", assignmentText, false, false),
			nil, nil,
		))
	}

	if len(userQueueItems) > 0 {
		queueText := "*⏳ Your Queue Positions:*\n"
		for i, item := range userQueueItems {
			queueText += fmt.Sprintf("• %s/%s (position %d)\n", item.Environment, item.Tag, i+1)
		}
		blocks = append(blocks, slack.NewSectionBlock(
			slack.NewTextBlockObject("mrkdwn", queueText, false, false),
			nil, nil,
		))
	}

	var actionElements []slack.BlockElement
	if len(userAssignments) > 0 {
		btn := slack.NewButtonBlockElement("release_all_tags", "release_all_tags",
			slack.NewTextBlockObject("plain_text", "🔓 Release All Tags", true, false))
		btn.Style = "danger"
		actionElements = append(actionElements, btn)
	}
	if len(userQueueItems) > 0 {
		btn := slack.NewButtonBlockElement("leave_all_queues", "leave_all_queues",
			slack.NewTextBlockObject("plain_text", "🚪 Leave All Queues", true, false))
		actionElements = append(actionElements, btn)
	}
	if len(userAssignments) > 0 && len(userQueueItems) > 0 {
		btn := slack.NewButtonBlockElement("abandon_all", "abandon_all",
			slack.NewTextBlockObject("plain_text", "💥 Abandon All", true, false))
		btn.Style = "danger"
		actionElements = append(actionElements, btn)
	}
	if len(userAssignments) > 0 {
		btn := slack.NewButtonBlockElement("release_tags", "release_tags",
			slack.NewTextBlockObject("plain_text", "🔓 Manage Tags", true, false))
		actionElements = append(actionElements, btn)
	}

	blocks = append(blocks, slack.NewActionBlock("manage_actions", actionElements...))

	modalRequest := slack.ModalViewRequest{
		Type:   slack.ViewType("modal"),
		Title:  slack.NewTextBlockObject("plain_text", "Manage All", false, false),
		Close:  slack.NewTextBlockObject("plain_text", "Cancel", false, false),
		Blocks: slack.Blocks{BlockSet: blocks},
	}

	_, err := app.SlackClient.OpenView(event.TriggerID, modalRequest)
	if err != nil {
		log.Printf("Error opening manage all modal: %v", err)
		return err
	}

	log.Printf("Successfully opened manage all modal for user %s", event.User.ID)
	return nil
}

// --- Helper functions ---

// getUserAssignments returns all tag assignments for a specific user.
func (app *Application) getUserAssignments(userID string) []*models.Tag {
	queueStatus := app.QueueService.GetQueueStatus()
	var assignments []*models.Tag
	for _, env := range queueStatus.Environments {
		for _, tag := range env.Tags {
			if tag.AssignedTo == userID && tag.Status == "occupied" {
				assignments = append(assignments, tag)
			}
		}
	}
	return assignments
}

// sortedEnvironmentNames returns sorted, non-empty environment names.
func sortedEnvironmentNames(environments map[string]*models.Environment) []string {
	var names []string
	for name := range environments {
		if name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// analyzeEnvironmentForUser returns availability and user status for an environment.
func analyzeEnvironmentForUser(env *models.Environment, queue []models.QueueItem, userID string) (
	availableCount int, userHasAssignment, userInQueue bool, userQueuePosition int,
) {
	for _, tag := range env.Tags {
		if tag.Status == "available" {
			availableCount++
		}
		if tag.AssignedTo == userID && tag.Status == "occupied" {
			userHasAssignment = true
		}
	}
	for i, item := range queue {
		if item.UserID == userID && item.Environment == env.Name {
			userInQueue = true
			userQueuePosition = i + 1
			break
		}
	}
	return
}

// environmentDisplayName returns the display name for an environment.
func environmentDisplayName(env *models.Environment) string {
	if env.DisplayName != "" {
		return env.DisplayName
	}
	return utils.TitleCase(strings.ReplaceAll(env.Name, "-", " "))
}

// environmentDisplayNameByKey returns the display name for an environment by key.
func environmentDisplayNameByKey(status *models.QueueStatus, environment string) string {
	if env, exists := status.Environments[environment]; exists && env.DisplayName != "" {
		return env.DisplayName
	}
	return utils.TitleCase(strings.ReplaceAll(environment, "-", " "))
}

// environmentButtonStyle returns the button text and style for an environment.
func environmentButtonStyle(displayName string, availableCount int, userHasAssignment, userInQueue bool, userQueuePosition int) (string, string) {
	var buttonText, buttonStyle string

	switch {
	case userHasAssignment:
		buttonText = fmt.Sprintf("✅ %s", displayName)
		buttonStyle = "default"
	case userInQueue:
		buttonText = fmt.Sprintf("⏳ %s (#%d)", displayName, userQueuePosition)
		buttonStyle = "default"
	case availableCount > 0:
		buttonText = fmt.Sprintf("%s (%d)", displayName, availableCount)
		buttonStyle = "primary"
	default:
		buttonText = fmt.Sprintf("🚫 %s", displayName)
		buttonStyle = "danger"
	}

	// Truncate if too long (Slack button text limit ~75 chars)
	if len(buttonText) > 70 {
		switch {
		case userHasAssignment:
			buttonText = "✅ " + displayName[:65] + "..."
		case userInQueue:
			buttonText = fmt.Sprintf("⏳ %s... (#%d)", displayName[:60], userQueuePosition)
		case availableCount > 0:
			buttonText = fmt.Sprintf("%s... (%d)", displayName[:60], availableCount)
		default:
			buttonText = "🚫 " + displayName[:65] + "..."
		}
	}

	return buttonText, buttonStyle
}

// buildReleaseTagsBlocks creates the Slack blocks for the release tags modal.
func buildReleaseTagsBlocks(assignments []*models.Tag) []slack.Block {
	var blocks []slack.Block

	blocks = append(blocks, slack.NewSectionBlock(
		slack.NewTextBlockObject("mrkdwn", fmt.Sprintf("*🔓 Release Tags*\nYou have %d active assignments. Choose which ones to release:", len(assignments)), false, false),
		nil, nil,
	))

	for _, assignment := range assignments {
		timeLeft := ""
		if !assignment.ExpiresAt.IsZero() {
			remaining := assignment.ExpiresAt.Sub(time.Now())
			if remaining > 0 {
				timeLeft = fmt.Sprintf("expires in %s", utils.FormatDuration(remaining))
			} else {
				timeLeft = "expired"
			}
		}

		tagInfo := fmt.Sprintf("*%s/%s*", assignment.Environment, assignment.Name)
		if timeLeft != "" {
			tagInfo += fmt.Sprintf("\n⏰ %s", timeLeft)
		}

		tagButton := slack.NewButtonBlockElement(
			fmt.Sprintf("release_tag_%s_%s", assignment.Environment, assignment.Name),
			fmt.Sprintf("%s/%s", assignment.Environment, assignment.Name),
			slack.NewTextBlockObject("plain_text", "🔓 Release", false, false),
		)
		tagButton.Style = "danger"

		blocks = append(blocks, slack.NewSectionBlock(
			slack.NewTextBlockObject("mrkdwn", tagInfo, false, false),
			nil,
			slack.NewAccessory(tagButton),
		))
	}

	blocks = append(blocks, slack.NewDividerBlock())

	releaseAllButton := slack.NewButtonBlockElement(
		"release_all_tags", "release_all",
		slack.NewTextBlockObject("plain_text", "🔥 Release All Tags", false, false),
	)
	releaseAllButton.Style = "danger"
	blocks = append(blocks, slack.NewActionBlock("", releaseAllButton))

	return blocks
}
