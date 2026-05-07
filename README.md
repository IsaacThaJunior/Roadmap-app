# Roadmap App

A backend API that generates structured software project roadmaps using AI, then lets developers ask follow-up questions about them in a conversational interface.

Built with Go, PostgreSQL, sqlc, and the Anthropic API (Claude).

---

## What it does

1. A user describes their project (type, experience level, description).
2. The AI generates a full roadmap structured as **phases → features → functions** — no code, just a concrete implementation plan.
3. The user can ask follow-up questions about any part of the roadmap. The AI stays anchored to the generated plan and conversation history.
4. Unauthenticated users get a free preview (1 roadmap/day, no follow-ups) and can claim it after registering.

---

## Tier model

| | Guest | Free | Pro |
|---|---|---|---|
| Roadmaps | 1 per day, expires in 24h | 3 total, permanent | Unlimited |
| Roadmap depth | 2-phase preview | Full lifecycle (3–5 phases) | Full + time estimates per task |
| Follow-up questions | None | 5 per roadmap | Unlimited |
| Streaming responses | No | No | Yes (SSE) |
| Rate limiting | 3 req / 15 min per IP | — | — |

---

## Tech stack

- **Language:** Go 1.26
- **Router:** chi v5
- **Database:** PostgreSQL via pgx v5
- **Query generation:** sqlc
- **Migrations:** Goose
- **AI:** Anthropic Messages API (claude-opus-4-7)
- **Auth:** JWT (golang-jwt/jwt v5)
- **Rate limiting:** go-chi/httprate (in-memory, per-IP, IPv6 /64 aware)
- **Logging:** slog with tint (dev) + JSON to rotating file (prod)

---

## Project structure

```
.
├── cmd/
│   └── server.go           # Wiring: repos → services → handlers → routes
├── internal/
│   ├── database/           # sqlc-generated types and query functions
│   ├── handlers/           # HTTP layer — auth, projects, conversations, guest
│   ├── logctx/             # Per-request structured log context
│   ├── middleware/         # JWT auth, guest session, IP rate limiting
│   ├── repo/               # Database access (auth, project, roadmap, message, guest)
│   ├── roadmaperr/         # Structured error attributes for slog
│   ├── sender/             # JSON + error response helpers
│   └── service/            # Business logic — AI, roadmaps, projects, conversations, guest
├── pkg/
│   └── config.go           # Env var loading
└── sql/
    ├── queries/            # sqlc input query files
    └── schema/             # Goose migration files
```

---

## API routes

All routes are prefixed with `/api/v1`.

### Public

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/auth/register` | Create account, returns JWT |
| `POST` | `/auth/login` | Login, returns JWT |

### Guest (no JWT, rate limited)

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/guest/roadmap` | Generate a preview roadmap (1/day per session) |
| `POST` | `/guest/claim` | **Requires JWT.** Re-link a guest roadmap to your new account |

### Authenticated (JWT required)

| Method | Path | Description |
|--------|------|-------------|
| `POST` | `/projects` | Submit form, generate and save a full roadmap |
| `GET` | `/projects` | List all projects for the current user |
| `GET` | `/projects/{projectID}/roadmap` | Fetch a saved roadmap |
| `GET` | `/roadmaps/{roadmapID}/messages` | Fetch conversation history |
| `POST` | `/roadmaps/{roadmapID}/messages` | Ask a follow-up question (standard response) |
| `POST` | `/roadmaps/{roadmapID}/stream` | Ask a follow-up question (SSE streaming, Pro only) |

---

## Getting started

### Prerequisites

- Go 1.22+
- PostgreSQL 14+
- [sqlc](https://sqlc.dev) — `go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest`
- [Goose](https://github.com/pressly/goose) — `go install github.com/pressly/goose/v3/cmd/goose@latest`
- An [Anthropic API key](https://console.anthropic.com)

### Environment variables

Create a `.env` file in the project root:

```env
PORT=8080
DB_URL=postgres://user:password@localhost:5432/roadmap?sslmode=disable
JWT_SECRET=your-long-random-secret
AI_API_KEY=sk-ant-...
APP_ENV=development
```

### Setup

```bash
# Install dependencies
go mod download

# Run migrations
make migrate-up

# Generate sqlc types (only needed after schema/query changes)
make sqlc-generate

# Start the server (with live reload via Air)
make run

# Or without Air
go run ./cmd/...
```

### Running tests

```bash
make test          # all tests with verbose output
make test-short    # skip integration tests
make test-coverage # generates coverage.html
```

---

## Key design decisions

### Interfaces at the consumption site
Every service defines the interfaces it needs locally rather than in a shared `interfaces.go`. This keeps dependencies explicit and makes mocking straightforward — each test file defines its own minimal mock structs with no shared state.

### Single message fetch in conversation flow
`AskFollowUp` and `StreamFollowUp` share a `prepare()` helper that fetches messages once. The same slice is used for both the free-tier limit check (count user-role messages) and building the AI conversation history. No double round-trips.

### Ownership check before any AI call
The `prepare()` helper verifies `project.UserID == requestingUserID` before touching the AI or saving anything. A user cannot query another user's roadmap by guessing its UUID.

### Streaming is a separate AI request
`/stream` uses Anthropic's `stream: true` mode. The server reads SSE events from Anthropic with `bufio.Scanner`, calls `onChunk` for each `content_block_delta`, and flushes to the client immediately. The full response is assembled in memory and saved to the database after the stream ends.

### Guest sessions are DB-backed, not just cookies
The session token is stored in `guest_sessions` with an `expires_at` timestamp. The `roadmap_generated` flag is flipped only after the AI call and DB save both succeed, so a failure does not burn the daily slot. A background goroutine runs cleanup once every 24 hours.

### IPv6 rate limiting
The IP rate limiter keys on the `/64` subnet for IPv6 addresses rather than the full address. This prevents an attacker from cycling through the ~18 quintillion addresses in a typical ISP allocation to bypass the per-IP limit.

---

## Roadmap structure (AI output format)

```json
{
  "title": "Project title",
  "overview": "2–3 sentence summary",
  "phases": [
    {
      "name": "Phase name",
      "description": "What this phase achieves",
      "features": [
        {
          "name": "Feature name",
          "description": "Scope of this feature",
          "functions": [
            {
              "name": "Task name",
              "description": "Concrete implementation step"
            }
          ]
        }
      ]
    }
  ]
}
```

Pro users additionally receive `estimated_hours` and `priority` fields on each function.

---

## Database migrations

Migrations live in `sql/schema/` and are managed by Goose.

| File | Description |
|------|-------------|
| `001_create_user.sql` | Users table with plan and session count |
| `002_create_project.sql` | Projects with JSONB form data, FK to users |
| `003_create_roadmap.sql` | Roadmaps with JSONB structure, FK to projects |
| `004_create_messages.sql` | Conversation messages, FK to roadmaps |
| `005_create_guest.sql` | Guest sessions and guest roadmaps with TTL |

```bash
make migrate-up      # apply all pending migrations
make migrate-down    # roll back one migration
make migrate-create  # create a new migration file
```
