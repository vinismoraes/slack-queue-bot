# Slack Queue Bot

A Slack bot for managing shared test environment queues. Users can reserve environment tags, join queues when tags are occupied, and get notified when tags become available.

## Features

- **Environment queues** — reserve tags across multiple environments with configurable durations
- **Automatic expiration** — assignments expire after the requested duration, notifying the next user in queue
- **Slack modals** — interactive UI for joining queues, releasing tags, and managing assignments
- **Admin controls** — clear queues, release all tags, manage configuration
- **Ephemeral status** — per-user status messages with contextual action buttons
- **SQLite storage** — persistent state with automatic migration from JSON config

## Architecture

```
main.go              Application lifecycle, DI wiring, HTTP server
events.go            Slack Events API handling (app mentions)
interactive.go       Interactive event routing (button clicks)
modals.go            Modal UI builders (join queue, release tags, manage all)
modal_submissions.go Modal form submission handlers
helpers.go           Shared Application methods (status updates, queue helpers)

internal/
  config/            Configuration management (DB-backed, JSON migration)
  database/          SQLite database layer and repository
  handlers/          Slack event and HTTP request handlers
  interfaces/        Service and repository contracts
  models/            Domain models (Queue, Tag, Environment, Config)
  services/          Business logic (queue, tag, notification, expiration)
  utils/             Duration formatting, string utilities
```

## Setup

### Prerequisites

- Go 1.21+
- A Slack app with Socket Mode enabled
- App-level token (`xapp-...`) and bot token (`xoxb-...`)

### Environment Variables

| Variable | Required | Description |
|---|---|---|
| `SLACK_BOT_TOKEN` | Yes | Bot user OAuth token |
| `SLACK_APP_TOKEN` | Yes | App-level token for Socket Mode |
| `SLACK_CHANNEL_ID` | Yes | Channel for queue status broadcasts |
| `ADMIN_USER_ID` | No | Bootstrap admin user on first run |
| `DATA_DIR` | No | SQLite data directory (default: `./data`) |
| `CONFIG_PATH` | No | Legacy JSON config path (default: `./config.json`) |

### Run

```bash
cp .env.example .env   # fill in your tokens
make run
```

### Test

```bash
make test
```

## Usage

Mention the bot in the configured channel:

- `@bot status` — show your current assignments and queue positions
- `@bot help` — list available commands

Interactive buttons appear in status messages for joining queues, releasing tags, and managing assignments.

## License

MIT
