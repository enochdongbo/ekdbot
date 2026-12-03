# Architecture Index

This index maps the current EKDBot Control Plane to implementation evidence.
It distinguishes active routes and workers from draft streaming-voice code.
The current feature-parity work is additive; it is not a framework/runtime
rewrite.

## Implementation Guide

**This index is not the full contract. Do not implement from this file alone;
follow the artifact paths below.**

### Global artifacts

- `unit_graph.yaml`
  - Who reads: all design and implementation workers.
  - Use for: current entrypoints, unit boundaries, dependencies, and shared
    references.
  - Consume: select the assigned `units[].name`; `source_anchors` are evidence,
    not a rewrite scope.
- `wire_contracts.yaml`
  - Who reads: workers touching HTTP or model/email integrations.
  - Use for: requests, responses, auth, errors, and cross-language JSON
    semantics.
  - Consume: filter `contracts` where `unit` equals the assigned unit.
- `shared_modules.yaml`
  - Who reads: workers whose graph row has `shared_refs`.
  - Use for: module members, reuse, and advisory split candidates.
  - Consume: filter `modules` where `used_by_units` includes the assigned unit;
    only rely on the graph row's `shared_refs[].used_fields` subset.
- `cross_unit_state.yaml`
  - Who reads: workers touching browser sessions, chat queues, or worker
    results.
  - Use for: database/cookie state shared across entrypoints.
  - Consume: filter flows where `writer.unit` or `reader.unit` matches the
    assigned unit; any non-matched pairing would require runtime confirmation.
- `project-structure.md`
  - Who reads: design/planning workers.
  - Use for: module map, entrypoints, and source counts.
- `tech-stack.md`
  - Who reads: design/planning workers.
  - Use for: current dependencies, versions, runtime requirements, and
    configuration limits only.
- `data-model.md`
  - Who reads: workers changing persistence.
  - Use for: active PostgreSQL entities and clearly marked draft-only voice
    schema.
- No `migration_boundary.yaml` is produced: no runtime rewrite or legacy
  removal is part of the additive capability-parity scope. Do not treat
  `source_anchors` as implementation targets.
- No `seams.yaml` is produced: this analysis found no declared or inferred
  partial-migration cut requiring a frozen side or protocol bridge.

### Unit: `browser-workspace`

- External trigger: root browser page and SvelteKit static assets.
- Must read:
  - `units/browser-workspace/behavior.yaml` — sign-in state, chat, polling,
    recording, task actions, and visible error handling.
  - `units/browser-workspace/bindings.yaml` — Svelte route and component
    lifecycle bindings.
  - `units/browser-workspace/unit_decomposition.yaml` — optional candidates
    only (`commit: false`).
- Relevant global rows: contracts for `auth-api`, `task-api`, and `chat-api`;
  shared modules used by those API units; state flows where this unit is
  writer/reader.
- Before DONE: report artifacts read, existing behavior preserved, unresolved
  capabilities, and browser/runtime evidence.

### Unit: `auth-api`

- External trigger: `/v1/auth/*`.
- Must read: `units/auth-api/{behavior,bindings,unit_decomposition}.yaml`.
- Relevant global rows: wire contracts for `auth-api`; shared modules and
  cross-unit state involving `auth-api`.
- Before DONE: report artifacts read, token/session/email behavior preserved,
  deferred work, and API/auth verification evidence.

### Unit: `task-api`

- External trigger: `/healthz`, `/v1/tasks`, and `/v1/tasks/{id}`.
- Must read: `units/task-api/{behavior,bindings,unit_decomposition}.yaml`.
- Relevant global rows: wire contracts for `task-api`; shared modules and
  cross-unit state involving `task-api`.
- Before DONE: report artifacts read, tenant isolation/idempotency/pagination
  behavior preserved, unresolved work, and API/database evidence.

### Unit: `chat-api`

- External trigger: `/v1/chat/*`.
- Must read: `units/chat-api/{behavior,bindings,unit_decomposition}.yaml`.
- Relevant global rows: wire contracts for `chat-api`; shared modules and
  cross-unit state involving `chat-api`.
- Before DONE: report artifacts read, chat/audio/idempotency/history behavior
  preserved, unresolved work, and API/database evidence.

### Unit: `worker-api`

- External trigger: role-scoped `/v1/worker/{kind}/jobs/*`.
- Must read: `units/worker-api/{behavior,bindings,unit_decomposition}.yaml`.
- Relevant global rows: wire contracts for `worker-api`; shared modules and
  cross-unit state involving `worker-api`.
- Before DONE: report artifacts read, auth/lease/retry/result behavior
  preserved, unresolved work, and concurrent worker evidence.

### Unit: `api-process`

- External trigger: `go run ./cmd/api` or hosted Go process using `PORT`.
- Must read: `units/api-process/{behavior,bindings,unit_decomposition}.yaml`.
- Relevant global rows: shared modules where `used_by_units` includes
  `api-process`; runtime configuration in `tech-stack.md`.
- Before DONE: report artifacts read, startup/shutdown/config behavior
  preserved, deferred work, and process/readiness evidence.

### Unit: `agent-worker`

- External trigger: `go run ./cmd/agent-worker`.
- Must read: `units/agent-worker/{behavior,bindings,unit_decomposition}.yaml`.
- Relevant global rows: Ollama and worker API contracts; shared chat/config
  modules; worker-related state flows.
- Before DONE: report artifacts read, local-only model and retry behavior
  preserved, unresolved work, and worker/API evidence.

### Unit: `spark-speech-worker`

- External trigger: `python workers/spark/voice_worker.py`.
- Must read:
  - `units/spark-speech-worker/behavior.yaml` — polling, audio validation,
    CUDA inference, cleanup, and failure handling.
  - `units/spark-speech-worker/bindings.yaml` — Python process and local model
    configuration.
  - `units/spark-speech-worker/unit_decomposition.yaml` — optional candidates
    only (`commit: false`).
- Relevant global rows: worker API contract; cross-language audio field in
  `wire_contracts.yaml`.
- Before DONE: report artifacts read, audio/GPU/failure behavior preserved,
  unresolved work, and Spark runtime evidence.

### Unit: `migration-cli`

- External trigger: `go run ./cmd/migrate`.
- Must read: `units/migration-cli/{behavior,bindings,unit_decomposition}.yaml`.
- Relevant global rows: PostgreSQL configuration in `tech-stack.md`; migration
  and draft status in `data-model.md`.
- Before DONE: report artifacts read, per-migration transaction/ledger
  behavior preserved, target database verified, and migration evidence.

### Unit: `database-create-cli`

- External trigger: `go run ./cmd/dbcreate`.
- Must read:
  - `units/database-create-cli/behavior.yaml` — target guard and idempotent
    create behavior.
  - `units/database-create-cli/bindings.yaml` — CLI and database URL
    configuration.
  - `units/database-create-cli/unit_decomposition.yaml` — optional candidates
    only (`commit: false`).
- Relevant global rows: PostgreSQL configuration and entity information in
  `tech-stack.md` and `data-model.md`.
- Before DONE: report artifacts read, exact target database verified,
  unresolved work, and command output evidence.
