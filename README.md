# EKDBot

EKDBot is adopting the official Open WebUI v0.9.1 source as its primary
application and user-facing product. New interface and workspace work should
extend Open WebUI; do not build a parallel product in the earlier SvelteKit
frontend. The pinned source and its upstream license notices are kept in
[`open-webui/`](./open-webui/); provenance and update guidance are recorded in
[`open-webui/UPSTREAM.md`](./open-webui/UPSTREAM.md).

Deploy only upstream Open WebUI on the AskOrAct DGX Spark and expose it at
`bot.ekddigital.com` through the existing Hostinger VPS. Do not create a Go
service, another Vercel project, or a parallel frontend. The previous
Go/SvelteKit project is out of the deployment scope; this phase does not reuse
its endpoints. The AskOrAct application and code are not modified or connected
to EKDBot; the DGX is used only as hosting infrastructure.

`bot.ekddigital.com` is the canonical public URL for Open WebUI and is not
hosted or routed through Vercel. Keep the existing `ekdbot.ekddigital.com`
deployment and its separate Vercel project unchanged unless the user
explicitly requests its retirement.

The repository also retains the earlier Go control-plane and worker code.
Those endpoints and workers are not deployed or connected in this Open WebUI
phase; their API and configuration details below are legacy reference only.

## Architecture and conventions

- Open WebUI (`open-webui/`) owns the primary chat, frontend, and application
  backend. Implement new user-facing capabilities there or through an
  explicitly designed Open WebUI integration.
- The previous Go/SvelteKit application is not deployed or extended in this
  phase. Keep the pinned upstream Open WebUI source as the sole application
  foundation.
- Any later integration of previous-project behavior is a separate,
  explicitly scoped task; it must not add another app or frontend.

## Requirements

- The AskOrAct DGX Spark runs Ubuntu 24.04 with Docker Compose and supports the
  pinned upstream ARM64 Open WebUI image.
- The existing persistent PostgreSQL database will be reused for Open WebUI.
  Its URL was originally sourced from Vercel's encrypted `DATABASE_URL` and is
  read at runtime from the protected DGX `.env`; Vercel is not in the request
  path. Uploaded-file persistence still needs a durable storage strategy before
  production use.
- Go is needed only for local development/tests of the legacy control-plane
  code, not to run Open WebUI.

## Configuration

Open WebUI will use the existing PostgreSQL database on the Hostinger VPS. Its
connection URL was sourced from Vercel Production's encrypted `DATABASE_URL`;
the running application reads it only from a mode-`0600` `.env` file on the
DGX and does not depend on Vercel at request time. Do not replace or print its
secret value. The URL is not committed. A
static table-name review found no direct overlap between Open WebUI's current
core tables and the retained Go control-plane tables (`chat_message` in Open
WebUI versus `chat_messages` in Go). Back up the database before first
startup. Run only Open WebUI's own migrations; never run the legacy Go
migration tool against this database.

Production uses a stable `WEBUI_SECRET_KEY`, `ENABLE_SIGNUP=false`,
`ENABLE_INITIAL_ADMIN_SIGNUP=false`, `WEBUI_AUTH_COOKIE_SECURE=true`, and
`WEBUI_SESSION_COOKIE_SECURE=true`. First-admin setup is complete. Keep the
application bound to DGX loopback; the `bot.ekddigital.com` route is active
through the existing HTTPS proxy and reverse tunnel. The current
`ekdbot.ekddigital.com` deployment is unchanged. Uploaded-file persistence
uses the DGX-hosted bind-mounted data directory; a separate durable backup
policy is still needed before production uploads.

The legacy Go control-plane's `.env`, protected-file variables, and migrations
are for local/legacy work only. They are not Open WebUI deployment
configuration.

Open WebUI's startup migrations create its own tables in the existing
PostgreSQL database. They do not require dropping the legacy tables; preserving
those tables keeps the earlier application data available if rollback is ever
needed.

## Open WebUI local development

Use the upstream Open WebUI instructions in
[`open-webui/README.md`](./open-webui/README.md). The deployment root is
the pinned upstream Docker image; do not start or build the old Go/SvelteKit
app as part of this deployment. See
[`deploy/open-webui-dgx/README.md`](./deploy/open-webui-dgx/README.md) for the
DGX deployment topology and status.

## Deployment status

The Open WebUI Vercel attempt exceeded the 5.12 GB extended function limit.
The existing `ekdbot.ekddigital.com` deployment remains unchanged; Open WebUI
currently runs separately as the official `ghcr.io/open-webui/open-webui:v0.9.1`
ARM64 image on the AskOrAct DGX Spark. The approved next step is private-GHCR
publishing from the pinned upstream source and health-gated Spark polling
rollouts; automation is not yet active.

The healthy container is bound to `127.0.0.1:8080` and persists data under
`/home/ci2p/.local/share/ekdbot/open-webui/data`. It uses the existing
PostgreSQL database, and Open WebUI's `auth`, `chat`, `chat_message`, `config`,
and `user` tables are present. The pre-migration backup is
`/home/ci2p/.local/share/ekdbot/backups/pre-openwebui-20261205-19618bbb.dump`.
The private `.env` is mode `0600`; signup and initial-admin bootstrap are
disabled with one registered user. Production Compose enforces
secure authentication/session cookies and the `EKDBot (Open WebUI)` display
name.

The `bot.ekddigital.com` DNS, HTTPS proxy, and restricted reverse tunnel are
active; public `/ready` returns 200. Owner sign-in has not been independently
smoke-tested in this audit, so T050 remains open. One public health request
measured about 5.55 seconds to first byte, versus about 0.82 seconds on the
DGX loopback; this is a single-sample baseline, not a performance conclusion.
The legacy Go migrations (`005_create_auth_sessions.sql`,
`006_create_chat.sql`, and `007_stream_voice_sessions.sql`) apply only to the
legacy control plane and must never be run against the Open WebUI database.

## Legacy local model workers (not deployed)

These instructions describe the retained Go workers, not the Open WebUI
deployment. The workers make outbound HTTPS requests to the legacy control
plane; neither model host exposes Ollama, SSH, PostgreSQL, or a worker API
publicly. If the legacy workers are separately operated, use different random
credentials for each role, configure them only in that control plane's
environment, and install the matching credential on each worker using a
protected file (mode `0600`). Workers do not need `DATABASE_URL`.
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

## Legacy Go API v1 (not deployed)

The routes below belong to the legacy Go control plane. They are not served by
the Open WebUI DGX deployment.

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


# OpenWeb-UI Port When running from local mac on spark server

`http://localhost:18081`
# Command

`ssh -N -L 18081:127.0.0.1:8080 askoract`
