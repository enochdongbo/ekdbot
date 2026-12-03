# Project structure

## Project classification

The EKDBot repository is a Go backend/control-plane service with two command
entrypoints, a PostgreSQL persistence layer, and an OpenAPI contract. The
recovered Next.js agent UI is a separate, out-of-repository reference tree; it
is not currently part of this Go repository.

## Packages and layers

| Area | Go files | Responsibility |
|---|---:|---|
| `cmd/api` | 1 | Load runtime configuration, open PostgreSQL, start HTTP server, handle shutdown |
| `cmd/migrate` | 1 | Load the database credential and run versioned schema migrations |
| `internal/auth` | 2 | Bearer-token validation and request principal context |
| `internal/config` | 2 | Protected credential-file loading and loopback/database URL validation |
| `internal/httpapi` | 3 | Health, task routes, request IDs, JSON/problem responses, request validation |
| `internal/ident` | 2 | UUID generation and validation |
| `internal/store` | 3 | PostgreSQL repository, migration runner, migration tests |
| `internal/task` | 3 | Task types, repository contract, cursor encoding and tests |

The Go packages contain 17 files in total. The database migration directory
contains four SQL migration files. Tests are colocated with the packages.

## Runtime entrypoints

- `cmd/api/main.go`: production/local API process; serves `/healthz` and
  `/v1/tasks`.
- `cmd/migrate/main.go`: explicit schema migration command; not run by API
  startup.
- `internal/httpapi/server.go`: route registration, request-ID middleware,
  bearer authentication, health and task lookup.
- `internal/httpapi/tasks.go`: task create/list handlers and problem responses.
- `api/openapi.yaml`: external REST contract.
- `../ekdbot-vercel-source-review/app/page.tsx`, `app/s/page.tsx`, and
  `app/s/[sessionId]/page.tsx`: historical UI routes in a private reference
  directory outside this repository.
- `../ekdbot-vercel-source-review/agent/agent.ts` and
  `agent/channels/eve.ts`: historical Eve runtime entrypoints, also outside the
  repository.

## Functional areas

- **Task control plane:** create, retrieve, and cursor-page pending tasks.
- **Authentication and identity:** currently a single configured bearer token
  and server-assigned tenant/actor; the recovered UI separately used Vercel
  OAuth and Better Auth.
- **Persistence and audit:** PostgreSQL task storage, idempotency, and a
  transactional `task.created` event.
- **Health and schema lifecycle:** database readiness and explicit versioned
  migrations.
- **Historical agent UI:** streaming chat, session resume, attachments,
  cancellation, interaction questions, and account sign-in; not implemented by
  the current Go API.

## Configuration and data

`internal/config/config.go` reads database and API credentials from protected
files and rejects non-loopback listener/database addresses. `go.mod` declares
the module and PostgreSQL driver. `api/openapi.yaml` documents the current HTTP
surface. The PostgreSQL schema is defined by
`internal/store/migrations/001_create_tasks.sql` through
`004_index_task_events.sql`.
