# EKDBot control plane

The control plane is a single-owner task inbox, built as a Go API with a
component-based SvelteKit UI. Go owns authentication, persistence, task
validation, and HTTP APIs. SvelteKit and Tailwind provide the browser
experience; the built static assets are embedded and served by Go. This is a
separate project from AskOrAct.

The current slice supports EKDSend magic-link sign-in, a persisted text/voice
chat workspace, and the original pending task inbox. The source includes
authenticated outbound workers intended to route coding replies to Dongbo's
local Qwen3-Coder model and voice transcription to Spark's local Whisper model.
Worker services and credentials must be provisioned separately. Chat workers
do not receive database credentials, workspace files, shell access, or tool
execution permissions.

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
| `EKDBOT_AGENT_WORKER_TOKEN` | For agent worker | Dedicated bearer credential for the coding worker (at least 32 bytes). |
| `EKDBOT_SPEECH_WORKER_TOKEN` | For Spark worker | Dedicated bearer credential for the speech worker (at least 32 bytes). |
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
Migration `006_create_chat.sql` adds chat conversations, messages, and the
worker queue. It stores voice audio as a bounded WAV payload until
transcription completes; expired unclaimed audio is cleared the next time a
chat or worker queue request runs. Applying this migration to the production
database is a separate, explicit operation.

## Local model workers

The workers make outbound HTTPS requests to the control plane; neither model
host exposes Ollama, SSH, PostgreSQL, or a worker API publicly. Use different
random credentials for the two worker roles, configure them in Vercel's
encrypted environment settings, and install the matching credential on each
worker using a protected file (mode `0600`). Workers do not need `DATABASE_URL`.
The intended placement is the agent worker on Spark and coding inference on
Dongbo. The preferred Spark-to-Dongbo route is a private SSH tunnel with
public-key authentication and strict host-key verification. The worker forwards
only Spark loopback port `11435` to Dongbo loopback port `11434`; it does not
expose Ollama or open a public service. The alternative authenticated HTTPS
model endpoint remains supported when explicitly configured.

On Spark, run the Go agent worker from a checkout of this repository:

```sh
export EKDBOT_API_URL=https://ekdbot.ekddigital.com
export EKDBOT_AGENT_WORKER_TOKEN_FILE=/path/to/protected/agent-token
export EKDBOT_WORKER_ID=spark-agent
export EKDBOT_OLLAMA_URL=ssh://dongbo@172.16.227.22
export EKDBOT_OLLAMA_SSH_KEY_FILE=/home/ci2p/.ssh/ekdbot-ollama
export EKDBOT_OLLAMA_SSH_KNOWN_HOSTS_FILE=/home/ci2p/.ssh/known_hosts-dongbo
export EKDBOT_OLLAMA_LAUNCHER=/data/dongbo/bin/ekdbot-ollama-session.sh
export EKDBOT_OLLAMA_MODEL=qwen3-coder:30b
go run ./cmd/agent-worker
```

Install a dedicated public key for the Spark worker on Dongbo and restrict it
to the Ollama launcher and this one forwarding destination. For example, an
`authorized_keys` entry can use
`restrict,port-forwarding,permitopen="127.0.0.1:11434",command="/data/dongbo/bin/ekdbot-ollama-session.sh"`
before the worker's public key. The key must not permit interactive shells,
agent/X11 forwarding, or arbitrary port forwarding. Store the private key in a
protected file with mode `0600`. The known-hosts file must contain Dongbo's
verified host key for `172.16.227.22`; obtain and verify its fingerprint over
a trusted channel rather than trusting an unverified `ssh-keyscan` result.
Install the versioned session wrapper from this repository on Dongbo with
`scp workers/dongbo/ollama-session.sh dongbo:/data/dongbo/bin/ekdbot-ollama-session.sh`
and then `ssh dongbo 'chmod 700 /data/dongbo/bin/ekdbot-ollama-session.sh'`.

The remote session launcher starts `/data/dongbo/bin/ollama-serve.sh` with
`OLLAMA_KEEP_ALIVE=0`, remains attached to SSH stdin, and stops Ollama when SSH
stdin reaches EOF. This binds model lifetime to each job and keeps the model
unloaded between requests. The worker requires OpenSSH, rejects password
authentication, validates the private key and known-hosts file, refuses a
pre-existing listener on its forwarding port, and never falls back to another
model. The remote launcher must keep Ollama bound to loopback and preserve its
GPU 3 selection. Do not set `EKDBOT_OLLAMA_API_TOKEN` in SSH mode. To use the
HTTPS alternative, set
`EKDBOT_OLLAMA_URL` to a private HTTPS origin and configure
`EKDBOT_OLLAMA_API_TOKEN_FILE` with a separate strong bearer token; the worker
rejects remote HTTP and redirects. Stop any previous Dongbo agent-worker
process before enabling this Spark worker so job placement is predictable.
The Spark worker has no repository checkout or code-execution tools.

For local development or the existing single-host mode, omit the model-token
and SSH variables and keep `EKDBOT_OLLAMA_URL` on loopback. The worker then
starts the configured `/data/dongbo/bin/ollama-serve.sh` only when a chat job
arrives, requires the `qwen3-coder:30b` model to already be installed, and
stops the service after responding. It refuses to use an already-listening
unverified local Ollama process or pull a model from a registry.

The workspace's **Background work** tab creates durable assistant requests in
the chat queue and shows queued/running/completed/failed status with the
response. At most eight agent requests may be pending or running for a tenant;
the API returns HTTP 429 when the queue is full. This is analysis/drafting only:
the worker cannot inspect a repository, execute commands, or modify files.

On Spark, run the speech worker with the existing `baidu-unlimited-ocr`
environment, which has CUDA-enabled PyTorch/Transformers and the downloaded
Whisper Base weights:

```sh
export EKDBOT_API_URL=https://ekdbot.ekddigital.com
export EKDBOT_SPEECH_WORKER_TOKEN_FILE=/path/to/protected/speech-token
conda run -n baidu-unlimited-ocr python workers/spark/voice_worker.py
```

Whisper loads only when a voice job arrives, accepts at most 30 seconds of
16-bit PCM audio, and releases GPU model and tensor references after
transcription. The worker fails clearly if Spark CUDA or the local model is
unavailable; it does not download weights or fall back to a cloud API or CPU
inference. The web client sends at most 30 seconds of mono PCM WAV audio.
Spoken assistant responses (Kokoro) are not enabled in this slice. Workers
process one job at a time, and the model weights stay on their existing hosts
rather than being copied into the app or deployment.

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
- `POST /v1/chat/messages` — create an idempotent text or voice message; agent
  jobs are bounded to eight pending/running requests per tenant.
- `GET /v1/chat/conversations?limit=25&cursor=...` — list conversations.
- `GET /v1/chat/conversations/{id}` — retrieve a conversation.
- `GET /v1/chat/conversations/{id}/messages?limit=100&cursor=...` — list messages.
- `POST /v1/worker/{agent|speech}/jobs/claim` — claim one role-scoped job.
- `POST /v1/worker/{agent|speech}/jobs/{id}/complete` — store a reply or transcript.
- `POST /v1/worker/{agent|speech}/jobs/{id}/fail` — report a bounded failure code.

Browser task requests use an HttpOnly, SameSite=Lax session cookie. API clients
may use the optional bearer token. Task pagination is bounded and ordered by
`created_at` and `id`; reusing an idempotency key with different content
returns `409 Conflict`. See [api/openapi.yaml](api/openapi.yaml) for the API
contract. The chat workspace polls persisted message status; inference and
transcription run on their assigned local workers. Streaming, spoken replies,
workspace edits, and shell/test execution are not enabled yet.

## Validation

```sh
npm run check
npm run build
go test ./...
```

The automated tests use fake repositories and synthetic data; they do not
connect to the Vercel database or send real email.
