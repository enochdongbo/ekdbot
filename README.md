# EKDBot control plane

This is the first single-owner task API slice for EKDBot. It is separate from
AskOrAct, which remains a medical-agent research project.

## Security boundary

- The API binds to a loopback address only. Configuration rejects non-loopback
  listen addresses.
- The database connection must also target PostgreSQL on the same host; remote
  database URLs are rejected in this pilot.
- All task routes require a bearer token. The tenant and actor are assigned by
  server configuration; request bodies cannot select either identity.
- Secrets are read from credential files whose permissions exclude group and
  other users. Do not put secret values in Git, prompts, logs, or this README.
- Do not expose this service to the VPN/LAN, add integrations, or run task
  execution until a proper client authentication and approval design is in
  place.
- This pilot does not execute tasks, invoke models, access EKD Send or Assets,
  or read mailboxes.

## Requirements

- Go 1.27 or newer
- PostgreSQL 14 or newer

The API uses its own `EKDBOT_DATABASE_URL_FILE`; it must not reuse AskOrAct's
database configuration. A database URL and API token must be supplied through
protected runtime credential files. No credentials are included here.

Required environment variables:

| Variable | Purpose |
|---|---|
| `EKDBOT_DATABASE_URL_FILE` | Path to the runtime credential containing the PostgreSQL URL |
| `EKDBOT_API_TOKEN_FILE` | Path to the runtime credential containing a random token of at least 32 bytes |
| `EKDBOT_TENANT_ID` | Server-assigned tenant identifier; never accepted from the request |
| `EKDBOT_ACTOR_ID` | Server-assigned owner identifier recorded in task events |
| `EKDBOT_LISTEN_ADDR` | Optional loopback address; defaults to `127.0.0.1:8080` |

For deployment, inject the database URL and token through a protected secret
manager or systemd credentials. The program refuses credential files readable
by group/other users and refuses symbolic links. Do not create a plaintext
`.env` file. No runtime credentials have been provisioned on Spark.

## Database setup

Run the versioned migration command after setting `EKDBOT_DATABASE_URL_FILE`
to a protected credential path:

```sh
go run ./cmd/migrate
```

The migration command creates only the EKDBot schema in the database named by
that credential. Verify the target is a dedicated EKDBot development database
before running it. It does not create a database, alter AskOrAct's schema, or
connect to a production database by default.

## Run locally

After migrations are applied and the required credential files and identity
variables are configured:

```sh
go run ./cmd/api
```

The server refuses to start if required credentials are missing or invalid.
It listens on loopback only. The EKDBot API service is not currently running.

## API v1

- `GET /healthz` — database readiness check; no database error details are returned.
- `POST /v1/tasks` — create a pending task; requires `Idempotency-Key`.
- `GET /v1/tasks?limit=25&cursor=...` — list tasks for the configured tenant.
- `GET /v1/tasks/{id}` — retrieve one task for the configured tenant.

Collections use bounded cursor pagination, ordered by `created_at` and `id`.
Task creation is idempotent per tenant and key; reusing a key with different
content returns `409 Conflict`. API failures use a problem-details response
including a request ID. Task creation and its audit event are written in one
database transaction.

The API contract is in [`api/openapi.yaml`](api/openapi.yaml). Status changes,
worker registration, approvals, notifications, model adapters, email, calendar,
and asset operations are intentionally out of scope for this first slice.

## Validation

```sh
go test ./...
go vet ./...
```

The tests use a fake repository and synthetic data; they do not connect to a
production or shared database.
