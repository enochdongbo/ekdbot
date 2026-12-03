# Existing Data Model

Persistence is PostgreSQL accessed with `pgx` and handwritten SQL. The schema
is defined by migrations in `internal/store/migrations/`; the migration runner
maintains a `schema_migrations` ledger. Database migration state was not
queried during this architecture analysis.

## Persisted entities

| Entity/table | Fields and constraints | Relationships |
|---|---|---|
| `tasks` | `id`, `tenant_id`, `idempotency_key`, 32-byte `request_hash`, `title` (1-160 chars), `description` (up to 20,000 chars), `status` (`pending` only), `created_at`, `updated_at`; unique `(tenant_id,id)` and `(tenant_id,idempotency_key)` | Parent of `task_events` through `(tenant_id,id)` |
| `task_events` | `id`, `tenant_id`, `task_id`, `actor_id`, `request_id`, `event_type` (`task.created` only), `occurred_at` | Composite FK to `tasks`; delete restricted |
| `magic_link_tokens` | `email` primary key, 32-byte `token_hash`, `expires_at`, `requested_at` | No relational FK |
| `auth_sessions` | 32-byte `token_hash` primary key, `email`, `created_at`, `expires_at`; expiry index | Session validity is determined by token hash and expiry |
| `chat_conversations` | `id`, `tenant_id`, `actor_id`, `title` (1-160 chars), `created_at`, `updated_at`; unique `(tenant_id,id)` | Parent of `chat_messages`; tenant/update ordering index |
| `chat_messages` | `id`, `tenant_id`, `conversation_id`, `role`, `content`, `status`, `kind`, optional `audio_data` (max 2 MiB), `audio_expires_at`, `worker_id`, `lease_until`, `attempt_count` (0-3), `request_id`, `idempotency_key`, optional 32-byte `request_hash`, timestamps | Composite FK to `chat_conversations` with cascade delete; unique `(tenant_id,idempotency_key)`; partial pending-job index |
| `schema_migrations` | `version` primary key, `name`, `applied_at` | Created by the migration runner, not an embedded numbered migration |

`chat_messages` constraints distinguish user messages (agent/speech kind,
idempotency metadata) from completed assistant messages. Speech audio is
cleared on expiration and after transcription. Chat reads and worker claims
also expire stale pending/leased speech messages.

Migration 006 limits message content to 20,000 characters, matching the
current Go chat limit. Draft migration 007 changes that database constraint to
100,000 characters; this expanded limit is not wired into the current Go
message validator.

## Draft-only streaming voice entities

`007_stream_voice_sessions.sql` is an uncommitted draft. It adds
`chat_voice_sessions`, `chat_voice_chunks`, and `chat_worker_presence`, but
there are no current HTTP handlers or worker routes that use these tables.
The migration has not been applied as part of this task; database status is
unknown.

- `chat_voice_sessions` associates a tenant/actor and conversation with a
  recording/finalizing/completed/failed/cancelled state, transcript, sequence
  limits (up to 360 five-second chunks / 30 minutes), optional message,
  request/idempotency metadata, and 24-hour expiry.
  Its conversation FK cascades on delete.
- `chat_voice_chunks` is keyed by `(tenant_id, session_id, sequence)` and
  stores bounded audio, request hash, pending/leased/completed/failed state,
  worker lease, attempt count, and timestamps. Chunks are capped at 256 KiB,
  with a draft pending-queue cap of 24. Its session FK cascades on delete;
  completed/failed chunks require cleared audio.
- `chat_worker_presence` is keyed by `(tenant_id, kind, worker_id)` and records
  `last_seen_at`; the draft limits kind to agent or speech.

The uncommitted `internal/chat/voice.go` and `internal/store/voice.go` define
draft types and persistence operations for those tables. They are not wired
into the current API or worker runtime.

## Relationships and transaction boundaries

- `tasks` 1-to-many `task_events`, enforced by a composite tenant/task foreign
  key with `ON DELETE RESTRICT`.
- `chat_conversations` 1-to-many `chat_messages`, enforced by a composite
  tenant/conversation foreign key with `ON DELETE CASCADE`.
- Draft `chat_voice_sessions` belong to a conversation and draft chunks belong
  to a voice session; both relationships cascade on deletion.
- Task creation and its `task.created` event are committed together.
- Magic-link consumption and authenticated-session creation are committed
  together.
- Chat-message creation, conversation updates, idempotency checks, worker
  claims, completions, and failures use PostgreSQL transactions in their
  respective repository operations.
- Each numbered SQL migration and its migration-ledger write are committed in
  one transaction.

## Key entities

1. **Task** — tenant-scoped pending work item with idempotent creation.
2. **TaskEvent** — creation event with actor and request provenance.
3. **MagicLinkToken** — short-lived, single-use sign-in token stored as a hash.
4. **AuthSession** — hashed owner session token with expiry and revocation.
5. **ChatConversation** — tenant-scoped chat container and display title.
6. **ChatMessage** — user/assistant content plus worker status, idempotency,
   optional audio, and lease state.
7. **VoiceSession (draft)** — proposed bounded multi-chunk recording and
   transcript state; not active in the runtime.
8. **VoiceChunk / WorkerPresence (draft)** — proposed chunk queue and worker
   liveness records; not active in the runtime.
