package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/joho/godotenv"
	"github.com/slack-go/slack"
	"github.com/slack-go/slack/slackevents"
	"github.com/slack-go/slack/socketmode"

	"slack-queue-bot/internal/config"
	"slack-queue-bot/internal/database"
	"slack-queue-bot/internal/handlers"
	"slack-queue-bot/internal/interfaces"
	"slack-queue-bot/internal/services"
)

// Application holds all dependencies for the application.
type Application struct {
	SlackClient  *slack.Client
	SocketClient *socketmode.Client
	ChannelID    string
	DataDir      string
	ConfigPath   string
	DB           *database.DB
	ctx          context.Context
	cancel       context.CancelFunc

	// Services
	ConfigService               interfaces.ConfigService
	ValidationService           interfaces.ValidationService
	QueueService                interfaces.QueueService
	TagService                  interfaces.TagService
	NotificationService         interfaces.NotificationService
	BackgroundExpirationService *services.BackgroundExpirationService

	// Handlers
	SlackHandler interfaces.SlackHandler
	HTTPHandler  interfaces.HTTPHandler
}

// NewApplication creates a new application with all dependencies wired up.
func NewApplication() (*Application, error) {
	if err := godotenv.Load(); err != nil {
		log.Printf("Warning: Could not load .env file: %v", err)
	}

	token := os.Getenv("SLACK_BOT_TOKEN")
	appToken := os.Getenv("SLACK_APP_TOKEN")
	channelID := os.Getenv("SLACK_CHANNEL_ID")
	dataDir := os.Getenv("DATA_DIR")
	configPath := os.Getenv("CONFIG_PATH")

	if dataDir == "" {
		dataDir = "./data"
	}
	if configPath == "" {
		configPath = "./config.json"
	}

	if token == "" || appToken == "" || channelID == "" {
		return nil, fmt.Errorf("missing required environment variables: SLACK_BOT_TOKEN, SLACK_APP_TOKEN, SLACK_CHANNEL_ID")
	}

	slackClient := slack.New(token, slack.OptionAppLevelToken(appToken))
	socketClient := socketmode.New(slackClient)

	db, err := database.NewDB(dataDir)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize database: %v", err)
	}

	configManager := config.NewManager(db)

	// Migrate from JSON config if present
	if _, err := os.Stat(configPath); err == nil {
		log.Printf("Found JSON config file, attempting migration to database...")
		migrationManager := config.NewManagerFromJSON(configPath)
		migrationManager.SetDatabase(db)

		if err := migrationManager.MigrateFromJSON(configPath); err != nil {
			log.Printf("Warning: Failed to migrate JSON config: %v", err)
		} else {
			log.Printf("Successfully migrated configuration from JSON to database")
			if err := os.Rename(configPath, configPath+".migrated"); err != nil {
				log.Printf("Warning: Could not rename migrated config file: %v", err)
			}
		}
	}

	if err := configManager.Load(); err != nil {
		return nil, fmt.Errorf("failed to load configuration: %v", err)
	}

	// Bootstrap admin user if none exist
	if admins := configManager.GetAdmins(); len(admins) == 0 {
		if bootstrapAdminID := os.Getenv("ADMIN_USER_ID"); bootstrapAdminID != "" {
			log.Printf("Bootstrapping first admin user: %s", bootstrapAdminID)
			if err := configManager.AddAdmin(bootstrapAdminID); err != nil {
				log.Printf("Warning: Failed to bootstrap admin user: %v", err)
			} else {
				log.Printf("Successfully added bootstrap admin user: %s", bootstrapAdminID)
			}
		} else {
			log.Printf("Warning: No admin users configured. Set ADMIN_USER_ID environment variable to bootstrap first admin.")
		}
	}

	cfg := configManager.Get()
	repository := database.NewRepository(db)

	validationService := services.NewValidationService(&cfg.Settings)
	notificationService := services.NewNotificationService(slackClient, channelID, configManager, &cfg.Settings)
	queueService := services.NewQueueService(repository, validationService, notificationService, configManager)
	tagService := services.NewTagService(repository, validationService, notificationService, configManager)

	// Break circular dependency
	notificationService.SetQueueService(queueService)

	slackHandler := handlers.NewSlackHandler(slackClient, queueService, tagService, notificationService, validationService, configManager, &cfg.Settings)
	httpHandler := handlers.NewHTTPHandler(queueService, configManager, tagService)

	ctx, cancel := context.WithCancel(context.Background())

	return &Application{
		SlackClient:                 slackClient,
		SocketClient:                socketClient,
		ChannelID:                   channelID,
		DataDir:                     dataDir,
		ConfigPath:                  configPath,
		DB:                          db,
		ctx:                         ctx,
		cancel:                      cancel,
		ConfigService:               configManager,
		ValidationService:           validationService,
		QueueService:                queueService,
		TagService:                  tagService,
		NotificationService:         notificationService,
		BackgroundExpirationService: services.NewBackgroundExpirationService(repository, notificationService, queueService),
		SlackHandler:                slackHandler,
		HTTPHandler:                 httpHandler,
	}, nil
}

// Start starts the application.
func (app *Application) Start() error {
	log.Println("Starting background expiration service...")
	if err := app.BackgroundExpirationService.Start(); err != nil {
		log.Printf("Warning: Failed to start background expiration service: %v", err)
	}

	go func() {
		if err := app.SocketClient.Run(); err != nil {
			log.Printf("Socket mode client error: %v", err)
		}
	}()

	go app.startSocketModeListener(app.ctx)

	return app.startHTTPServer()
}

// Stop gracefully shuts down the application.
func (app *Application) Stop() error {
	if app.BackgroundExpirationService != nil {
		app.BackgroundExpirationService.Stop()
	}
	app.cancel()

	if err := app.DB.Close(); err != nil {
		log.Printf("Error closing database: %v", err)
		return err
	}
	return nil
}

// startSocketModeListener listens for Slack socket mode events.
func (app *Application) startSocketModeListener(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			log.Println("Shutting down socket mode listener")
			return
		case event := <-app.SocketClient.Events:
			switch event.Type {
			case socketmode.EventTypeEventsAPI:
				eventsAPIEvent, ok := event.Data.(slackevents.EventsAPIEvent)
				if !ok {
					log.Printf("Could not type cast event to EventsAPIEvent: %v", event)
					continue
				}
				app.SocketClient.Ack(*event.Request)

				if err := app.handleEventsAPI(eventsAPIEvent); err != nil {
					log.Printf("Error handling events API event: %v", err)
				}

			case socketmode.EventTypeInteractive:
				interactiveEvent, ok := event.Data.(slack.InteractionCallback)
				if !ok {
					log.Printf("Could not type cast event to InteractionCallback: %v", event)
					continue
				}
				app.SocketClient.Ack(*event.Request)

				if err := app.handleInteractive(interactiveEvent); err != nil {
					log.Printf("Error handling interactive event: %v", err)
				}
			}
		}
	}
}

// startHTTPServer starts the HTTP server for health checks and API endpoints.
func (app *Application) startHTTPServer() error {
	http.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		status, message := app.HTTPHandler.HealthCheck()
		w.WriteHeader(status)
		w.Write([]byte(message))
	})

	http.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		status, data := app.HTTPHandler.GetStatus()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(data)
	})

	http.HandleFunc("/api/save", func(w http.ResponseWriter, r *http.Request) {
		status, message := app.HTTPHandler.ManualSave()
		w.WriteHeader(status)
		w.Write([]byte(message))
	})

	log.Println("Starting HTTP server on :8080")
	return http.ListenAndServe(":8080", nil)
}

func main() {
	app, err := NewApplication()
	if err != nil {
		log.Fatalf("Failed to create application: %v", err)
	}

	defer func() {
		if err := app.Stop(); err != nil {
			log.Printf("Error during shutdown: %v", err)
		}
	}()

	log.Println("Starting Slack Queue Bot...")
	if err := app.Start(); err != nil {
		log.Fatalf("Application failed: %v", err)
	}
}
