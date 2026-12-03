# EKDBot control plane

The control plane is a single-owner task inbox, built as a Go API with a
component-based SvelteKit UI. Go owns authentication, persistence, task
validation, and HTTP APIs. SvelteKit and Tailwind provide the browser
experience; the built static assets are embedded and served by Go. This is a
separate project from AskOrAct.

The current slice supports EKDSend magic-link sign-in and pending task
creation/listing. It does not execute tasks, invoke models, stream agent
responses, or connect to EKD Assets, calendars, or mailboxes.

## Architecture and conventions

- Go packages are separated by responsibility (`auth`, `email`, `httpapi`,
  `store`, and `website`).
- The Svelte UI uses focused components under `apps/web/src/lib/components`,
  shared API calls in `apps/web/src/lib/api.ts`, and shared types in
  `apps/web/src/lib/types.ts`.
- Tailwind utility classes are used for styling; component-specific raw CSS is
  intentionally avoided.
- API errors use problem-details responses with request IDs. Task creation
  uses bounded input validation, cursor pagination, and idempotency keys.
- Database migrations are versioned and are not applied automatically at
  application startup.

## Requirements

- Go 1.27 or newer
- Node.js and npm compatible with the SvelteKit/Vite versions in the lockfile
- PostgreSQL 14 or newer

## Configuration

Set these in the Vercel project environment for `ekdbot.ekddigital.com`. Secret
values belong in Vercel's encrypted environment settings, not in this
repository or in `.env.example`.

| Variable | Required | Purpose |
|---|---:|---|
| `DATABASE_URL` | Yes | PostgreSQL VPS connection URL. Remote database connections must use TLS. |
| `EKDBOT_OWNER_EMAIL` | Yes | The only email address permitted to sign in. |
| `EKDSEND_API_KEY` | For email sign-in | EKDSend credential. |
| `EKDSEND_FROM` | For email sign-in | Verified sender address. |
| `EKDSEND_API_URL` | No | EKDSend API base URL; defaults to `https://es.ekddigital.com/api/v1`. |
| `EKDBOT_PUBLIC_URL` | No | Public origin used in email links; defaults to `https://ekdbot.ekddigital.com`. |
| `EKDBOT_API_TOKEN` | No | Optional machine-to-machine bearer token (at least 32 bytes). |
| `EKDBOT_TENANT_ID` | No | Server-assigned tenant ID; defaults to `owner`. |
| `EKDBOT_ACTOR_ID` | No | Server-assigned actor ID; defaults to `owner`. |
| `PORT` | Platform | Vercel-provided listening port. |

`EKDSEND_API_KEY` and `EKDSEND_FROM` must be configured together. For local
development, copy `.env.example` to `.env` and set local values. The Go API and
database-creation/migration commands load `.env` when present without
overriding environment variables already provided by the shell. Keep `.env`
private; it is Git-ignored.
Do not put production credentials in it. The Go server accepts
`EKDBOT_DATABASE_URL_FILE` and
`EKDBOT_API_TOKEN_FILE` as protected-file alternatives. Such files must be
regular, non-symlink files with permissions that exclude group and other users.

## Local development

Install the JavaScript workspace dependencies once:

```sh
npm install
```

Set `DATABASE_URL` to the dedicated `ekdbot` database on your PostgreSQL VPS.
Then create that database if needed and apply all pending EKDBot migrations:

```sh
go run ./cmd/dbcreate
go run ./cmd/migrate
```

`dbcreate` connects to PostgreSQL's maintenance database and creates `ekdbot`
only if it does not already exist. The configured database role must have
`CREATEDB` permission. `migrate` applies pending EKDBot migrations; these
commands do not drop existing data.

Start the Go API and SvelteKit dev server in separate terminals:

```sh
npm run dev:api
npm run dev:web
```

The web development server proxies `/v1` API requests to `127.0.0.1:8080`.
For a production-like local build:

```sh
npm run build
```

## Vercel application build

The Vercel build command installs frontend dependencies, builds the static
SvelteKit/Tailwind assets, and builds the Go server binary. The Go runtime
serves both the API and embedded web assets using Vercel's `PORT`.

Migration `005_create_auth_sessions.sql` adds the one-time magic-link and
session tables. PostgreSQL remains on the personal VPS; set Vercel's
`DATABASE_URL` to that VPS database. Migrations are not run by deployment or
application startup and must be applied explicitly with the commands above.

## API v1

- `GET /healthz` — database readiness check.
- `POST /v1/auth/magic-links` — request an owner-only sign-in link.
- `GET /v1/auth/verify?token=...` — consume a single-use link and set a session
  cookie.
- `GET /v1/auth/session` — return the current session email.
- `POST /v1/auth/logout` — revoke the session and clear its cookie.
- `POST /v1/tasks` — create a pending task; requires `Idempotency-Key`.
- `GET /v1/tasks?limit=25&cursor=...` — list tasks for the configured tenant.
- `GET /v1/tasks/{id}` — retrieve one task for the configured tenant.

Browser task requests use an HttpOnly, SameSite=Lax session cookie. API clients
may use the optional bearer token. Task pagination is bounded and ordered by
`created_at` and `id`; reusing an idempotency key with different content
returns `409 Conflict`. See [api/openapi.yaml](api/openapi.yaml) for the API
contract.

## Validation

```sh
npm run check
npm run build
go test ./...
```

The automated tests use fake repositories and synthetic data; they do not
connect to the Vercel database or send real email.
