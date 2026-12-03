# Project Structure

## Classification

Full-stack application in one Git repository: a Go HTTP API and CLI tools, a
SvelteKit browser workspace built as static assets and embedded by Go, and a
separately run Python speech worker. It is not the earlier Next.js/Eve task
application described by the previous architecture artifacts.

## Functional domains and layers

| Domain/layer | Location | Responsibility |
|---|---|---|
| Browser workspace | `apps/web/src/` | Sign-in, chat/conversation history, audio capture, and task inbox UI |
| HTTP presentation | `internal/httpapi/` | Auth, task, chat, worker, readiness routes; bearer/session middleware; JSON/problem responses |
| Authentication | `internal/auth/`, `internal/email/` | Owner-only magic links, hashed sessions, EKDSend email adapter, bearer principals |
| Task domain | `internal/task/` | Task types, repository contract, and cursor encoding |
| Chat domain | `internal/chat/` | Conversation/message/job contracts; voice-session types are draft-only |
| Persistence | `internal/store/`, `internal/store/migrations/` | PostgreSQL pool, repositories, embedded SQL migrations |
| Worker integrations | `internal/worker/`, `workers/spark/` | Dongbo/Ollama agent worker and Spark/CUDA/Whisper speech worker |
| Static asset serving | `internal/website/` | Embedded SvelteKit output served by the Go API |
| Runtime configuration and identifiers | `internal/config/`, `internal/ident/` | Environment/secret validation, database URL checks, UUID helpers |
| Executable entrypoints | `cmd/` | API, agent worker, database creation, and migration commands |

## Entry points

- `cmd/api/main.go`: starts the API, PostgreSQL connection, auth/email services,
  embedded frontend, HTTP listener, and graceful shutdown.
- `cmd/agent-worker/main.go`: starts the agent queue worker, intended for Spark with authenticated private HTTPS inference on Dongbo; loopback mode remains available for local development.
- `cmd/dbcreate/main.go`: creates the `ekdbot` PostgreSQL database if absent.
- `cmd/migrate/main.go`: applies pending embedded migrations.
- `apps/web/src/routes/+page.svelte`: root browser route; session state selects
  sign-in, workspace, or connection-error UI.
- `workers/spark/voice_worker.py`: long-running Spark speech worker.
- `workers/spark/test_voice_worker.py`: Python worker tests; not an application
  entry point.

## Source file counts

Counts were computed from `internal/`, `cmd/`, `apps/web/src/`, and
`workers/spark/`; Go counts include test files.

| Package/directory | Files |
|---|---:|
| `cmd/agent-worker` | 1 Go |
| `cmd/api` | 1 Go |
| `cmd/dbcreate` | 1 Go |
| `cmd/migrate` | 1 Go |
| `internal/auth` | 4 Go |
| `internal/chat` | 2 Go |
| `internal/config` | 2 Go |
| `internal/email` | 2 Go |
| `internal/httpapi` | 8 Go |
| `internal/ident` | 2 Go |
| `internal/store` | 6 Go |
| `internal/task` | 3 Go |
| `internal/website` | 2 Go |
| `internal/worker` | 3 Go |
| `apps/web/src` | 8 Svelte, 2 TypeScript, 2 HTML/CSS |
| `workers/spark` | 2 Python |
| `internal/store/migrations` | 7 SQL files (007 is a local draft) |

## Key configuration and contracts

- Root `package.json` defines the npm workspace and build/check scripts;
  `apps/web/package.json` defines the SvelteKit dependencies.
- `apps/web/vite.config.ts` configures the SvelteKit static adapter, output
  directories under `internal/website/public/`, and local `/v1` proxy.
- `go.mod` defines the Go module and dependencies.
- `internal/config/config.go` validates runtime environment variables, secret
  files, listener address, and PostgreSQL TLS requirements.
- `.env.example` documents local-development variable names; `.env` is
  private and is intentionally not inspected or documented here.
- `vercel.json` selects the Go runtime and invokes the npm/Go production build.
- `api/openapi.yaml` describes the currently implemented HTTP API.
- SQL files under `internal/store/migrations/` are embedded and applied by the
  explicit migration CLI; application startup does not apply them automatically.

## Runtime boundaries and current limitations

The Go API serves both JSON endpoints and the embedded browser application.
Agent and speech workers call authenticated HTTP endpoints and do not receive
database credentials. The agent worker is configured for a local loopback
Ollama instance; the Spark worker uses local Whisper inference on CUDA.

The current browser voice flow is a single upload capped at 30 seconds. The
streaming-voice types/store draft and `007_stream_voice_sessions.sql` are not
wired to HTTP handlers or workers, and the migration's database status has not
been verified or changed in this analysis. Worker-presence schema is also
draft-only; no current API reports live worker presence.

The feature-parity request is additive; no old runtime is being removed. For
that reason this artifact set does not include a migration boundary or partial
migration seams. Do not infer a rewrite scope from `source_anchors`.
