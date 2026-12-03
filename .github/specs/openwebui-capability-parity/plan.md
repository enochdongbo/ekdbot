# Implementation Plan: EKDBot AI Workspace Capability Parity

**Date**: 2026-12-02 | **Spec**: [spec.md](./spec.md)

## Summary

Deliver the 27 requirements in ordered, independently testable milestones by extending EKDBot's existing Go API, PostgreSQL persistence, SvelteKit SPA, a Spark-hosted agent queue worker that calls the Dongbo coding model through a private host-key-pinned SSH tunnel (or explicitly configured authenticated HTTPS), and the Spark speech worker. Preserve the current runtime and API contracts unless an explicitly versioned additive endpoint is needed. The first release milestone makes chat and voice usable; later milestones add files and knowledge, research, reusable agents/tools, bounded automation and execution, collaboration, and administration.

The target is functional parity with the documented workspace capabilities, not a port of Open WebUI source or branding. Only publicly documented capabilities and interaction patterns inform the design. Keep Titan excluded; route inference only to the verified local Dongbo and Spark workers. Keep all other providers disabled until an administrator explicitly configures and verifies them. No hosted provider or storage service may receive private data by default.

### Current capability baseline

| Area | Verified/current baseline | Planned outcome |
|---|---|---|
| Chat | Go REST endpoints persist conversations/messages and queue work; browser shows chat and polls worker status. The worker supports loopback Ollama, authenticated HTTPS, and an explicitly configured SSH tunnel for Spark placement. | Verify the private Spark-to-Dongbo route and model endpoint before enabling Spark placement; then add full conversation lifecycle, model selection/comparison, progressive output, cancellation, queued follow-ups, search and organization. |
| Voice | Browser uploads one recording of at most 30 seconds; Spark transcribes local WAV with CUDA/Whisper. | Ordered, bounded chunks for up to 30 minutes, incremental transcript, finish/cancel, retries without duplicates, prompt audio cleanup. |
| Streaming voice draft | Migration 007 and Go voice types/store are uncommitted drafts; handlers/worker routes are not wired and migration state is unknown. | Reconcile the draft against the migration ledger and a disposable test database before activation; never assume it has been applied. |
| Identity | Owner-only magic-link session plus scoped worker/API bearer credentials. | Multi-user/group roles and resource-level authorization, introduced without weakening existing sessions. |
| Other workspace features | No current knowledge, web research, extension marketplace, execution sandbox, collaboration, or administration UI was verified. | Add in later milestones; show unavailable until each feature is implemented and its dependencies are healthy. |

### Delivery and safety gates

- Keep the Go/SvelteKit/PostgreSQL architecture. Do not copy Open WebUI code, distinctive expression, or branding.
- Do not enable Titan, public/hosted remote inference, TTS, image/video providers, web access, or extensions as silent defaults. Cross-host inference is limited to the selected Dongbo model over an explicitly configured private authenticated encrypted route (pinned SSH tunnel or authenticated TLS).
- Require authenticated, tenant-scoped authorization and audit events for private data and privileged actions.
- All model/worker queues, uploads, transcripts, stored files, scheduled work, and workspaces need explicit size, time, concurrency, and retention limits.
- The current agent queue accepts at most eight pending or running jobs per tenant; capacity failures must be explicit, not silently dropped or auto-retried.
- Before file-storage implementation, confirm the private storage target. Default recommendation: a user-controlled private location reachable by the API/worker deployment; do not use Vercel ephemeral disk or a hosted bucket without explicit opt-in.
- Before agent execution is enabled, verify an isolated runtime on an approved host, with no host mounts, least privilege, resource quotas, action approval, and reliable teardown.
- Database tasks use an explicitly verified disposable test database. Do not point test or migration commands at Vercel or the personal VPS application database. Migration 007 remains draft until its target and ledger status are verified.
- The priorities below are inherited from the seven user stories; cross-cutting requirements are scheduled in the earliest milestone that needs them.

## Technical Context

- **Language/Version**: Go 1.27; TypeScript 6 and Svelte 5; Python 3 for Spark worker (exact supported minor still needs pinning).
- **Primary Dependencies**: `pgx` with handwritten SQL migrations; SvelteKit static SPA; Ollama-compatible API on Dongbo; pinned SSH tunnel or authenticated HTTPS from the Spark agent worker; local Whisper/CUDA on Spark.
- **Storage**: PostgreSQL 14+ for transactional data. File/object storage is a design gate; no persistent local filesystem on the Vercel API runtime.
- **Testing**: Go `testing`/`httptest`, real isolated PostgreSQL integration tests, Python `unittest`, Playwright browser E2E, and bounded hardware smoke tests for the two verified workers.
- **Target Platform**: Existing Go API deployment, PostgreSQL on the user's controlled infrastructure, and separately run Dongbo/Spark workers.
- **Performance Goals**: Voice chunks are bounded to 5 seconds; under normal verified Spark load, each chunk's transcript is visible within 10 seconds. A worker is visibly degraded/offline within 45 seconds of its last heartbeat. Voice sessions cap at 30 minutes (360 chunks); queues and transcript size are bounded.
- **Constraints**: Local-first; no Titan; no automatic external-provider fallback; no unbounded model, browser, filesystem, or worker usage; existing tenant, idempotency, cursor, cookie, and worker-lease semantics must be preserved.

## Constitution Check

No project constitution was found; the spec checklist records this. The plan passes against the constraints recorded in the spec and current architecture artifacts: additive change only, existing Go/SvelteKit stack, verified local workers first, explicit external-service opt-in, least privilege, bounded resource use, and no wholesale source/branding reuse.

## Applied Guidelines

- No matching technology migration guideline applies. The available Spring Boot and Struts-to-Spring guides do not match this Go/SvelteKit feature addition.
- Preserve existing `application/problem+json`, tenant scoping, request IDs, idempotency, bounded cursor pagination, worker-role credentials, and explicit migration workflow described in `api/openapi.yaml`, `wire_contracts.yaml`, and `data-model.md`.
- Add and update the OpenAPI contract alongside each implemented endpoint. Do not document planned or disabled routes as available.

## Implementation Steps

### Phase 1: Setup

#### Step 1.1: Establish repeatable test scaffolding
- **Requirements**: REQ-027
- **Design inputs**: `tech-stack.md`, `project-structure.md`, `wire_contracts.yaml`
- **Description**: Establish one documented test entry point, module-level test helpers, a disposable PostgreSQL test profile, Playwright browser setup, and test stubs for external services. Keep normal tests independent of real LLM loading and CUDA. The current repo has no `.github/workflows/` directory; CI integration can be added only after the local commands are reproducible.

Tasks:
- [ ] T001 [Plan:1.1] Add `npm test`, `test:unit`, `test:integration`, and `test:e2e` scripts in `package.json`; keep Go, Python, PostgreSQL, and browser suites reachable and report nonzero exits.
- [ ] T002 [Plan:1.1] Add disposable PostgreSQL test configuration in `compose.test.yaml` and shared Go/Python/Playwright fixtures under `internal/testsupport/`, `workers/spark/tests/`, and `tests/e2e/`; require a clearly named test database and clean only test-owned data.

#### Step 1.2: Freeze existing behavior and maintain API contracts
- **Requirements**: REQ-001, REQ-002, REQ-005, REQ-007, REQ-024, REQ-027
- **Design inputs**: `wire_contracts.yaml`, `cross_unit_state.yaml`, current `api/openapi.yaml`
- **Description**: Preserve current sign-in, chat create/history, task, and role-scoped worker behavior. Capture the current API/browser behavior before changing routes, then update the OpenAPI contract with each implemented slice. New collections must use bounded pagination; retried writes must be idempotent.

Tasks:
- [ ] T003 [Plan:1.2] Add contract and regression coverage for existing routes and error shapes in `api/openapi.yaml`, `internal/httpapi/`, and `internal/httpapi/*_test.go`; retain current auth, lease, cursor, and replay semantics.

### Phase 2: Foundational

#### Step 2.1: Establish least-privilege ownership and safe database gates
- **Requirements**: REQ-021, REQ-025, REQ-027
- **Design inputs**: `data-model.md`, `cross_unit_state.yaml`, auth and chat contracts
- **Description**: Preserve owner-only access while providing reusable tenant/resource guards for new routes. Require explicit verification of disposable test database targets. Defer user/group schema and persistent audit storage until the voice migration draft is resolved in Phase 4; do not widen access or renumber an applied migration.

Tasks:
- [ ] T004 [Plan:2.1] Add explicit disposable-database target checks to `internal/testsupport/` and migration tests in `internal/store/migrate_test.go`; reject ambiguous or application database targets without connecting to them.
- [ ] T005 [Plan:2.1] Add typed resource authorization and ownership checks in `internal/auth/` and `internal/httpapi/`; cover cross-user and cross-tenant denial while preserving current owner sessions and worker credentials.
- [ ] T006 [Plan:2.1] Add a structured, secret-redacting audit event interface in `internal/audit/` using existing request IDs and logging; persist administrative audit events with the user/group schema in Phase 6.

#### Step 2.2: Add provider registry, health, and bounded routing
- **Requirements**: REQ-004, REQ-005, REQ-007, REQ-010, REQ-016, REQ-024, REQ-025
- **Design inputs**: `unit_graph.yaml`, local Ollama and worker API contracts, runtime config
- **Description**: Represent provider capabilities, configuration, health, access policy, and resource limits without exposing secrets. Initially register only verified Dongbo inference and Spark transcription. An unconfigured or unverified provider is unavailable, not a success-shaped placeholder.

Tasks:
- [ ] T007 [Plan:2.2] Add typed provider/capability configuration and a health-checked registry in `internal/model/` and `internal/config/`; keep model credentials server-side and reject unapproved external routing.
- [ ] T008 [Plan:2.2] Add authenticated provider/worker status and bounded routing policy endpoints in `internal/httpapi/`, persist policy/audit changes in `internal/store/`, and update `api/openapi.yaml`.

### Phase 3: US1 — Persistent chat (P1)

#### Step 3.1: Complete conversation lifecycle and organization
- **Requirements**: REQ-001
- **Design inputs**: `chat-api` behavior/bindings, `data-model.md`, chat wire contracts
- **Description**: Add search, archive, folders/tags, deletion, and eligible message edit/regenerate operations. Preserve tenant isolation, stable ordering, cursor bounds, and idempotent request behavior. Destructive actions must be confirmed and auditable.

Tasks:
- [ ] T009 [US1] [Plan:3.1] Add the required conversation/message lifecycle fields and indexes in the next numbered SQL migration under `internal/store/migrations/`, after verifying migration 007.
- [ ] T010 [US1] [Plan:3.1] Implement tenant-scoped search, archive, organization, deletion, edit, and regenerate operations in `internal/chat/`, `internal/store/chat.go`, and `internal/httpapi/chat.go`; document and test each route in `api/openapi.yaml`.
- [ ] T011 [US1] [Plan:3.1] Add conversation search, organization, archive, delete, and eligible edit/regenerate controls in `apps/web/src/lib/components/ChatWorkspace.svelte` and related Svelte components; show explicit failure and confirmation states.

#### Step 3.2: Add progressive chat, model selection, and responsive UX
- **Requirements**: REQ-002, REQ-003, REQ-004, REQ-005, REQ-026
- **Design inputs**: `browser-workspace` and `agent-worker` behavior/bindings, current polling flow
- **Description**: Let the configured Spark agent worker call the selected Dongbo model over a private authenticated encrypted route (host-key-pinned SSH tunnel or explicitly configured authenticated TLS) and stream partial output through a bounded, durable worker/API contract. The current background-work view uses the existing durable chat queue and must clearly state that it cannot execute commands or change files. Prefer short authenticated polling of persisted deltas compatible with the existing Vercel/API and separate-worker topology; verify cadence and database load before selecting intervals. Support cancel and queued follow-ups; show unavailable/degraded states instead of hanging.

Tasks:
- [ ] T012 [US1] [Plan:3.2] Extend the worker job contract and persistence for ordered partial output, cancellation, and queued follow-up messages in `internal/chat/`, `internal/store/chat.go`, `internal/httpapi/worker.go`, and `internal/worker/agent.go`.
- [ ] T013 [US1] [Plan:3.2] Add enabled-model selection and bounded multi-model comparison UI in `apps/web/src/lib/components/ChatWorkspace.svelte` and `apps/web/src/lib/api.ts`; expose only registry entries passing health and access policy.
- [ ] T014 [US1] [Plan:3.2] Make the chat workspace responsive and keyboard/assistive-technology operable in `apps/web/src/lib/components/ChatWorkspace.svelte` and `apps/web/src/app.css`; cover progress, cancel, queue, model failure, and narrow-screen states.

### Phase 4: US2 — Long-form voice (P1)

#### Step 4.1: Implement bounded voice-session API and worker processing
- **Requirements**: REQ-007, REQ-008, REQ-009, REQ-024
- **Design inputs**: draft `internal/chat/voice.go`, `internal/store/voice.go`, migration 007, Spark worker contract
- **Description**: Reconcile the uncommitted 007 draft with the ledger and fresh/upgrade migration tests before wiring it. Implement idempotent session start/chunk/finish/cancel/status operations, strict ordering, worker presence, leases, bounded retry, queue limits, and prompt audio clearing. Target the draft's 360 five-second chunks, 256 KiB per chunk, and 24 pending-chunk cap, confirming them through acceptance tests; define and enforce a transcript-size cap. Use the existing Spark worker only; do not add CPU/cloud fallback.

Tasks:
- [ ] T015 [US2] [Plan:4.1] Reconcile and complete `internal/store/migrations/007_stream_voice_sessions.sql`, `internal/chat/voice.go`, and `internal/store/voice.go`; add handler and store operations in `internal/httpapi/voice.go` and `internal/store/voice.go`, preserving contiguous migration history and tenant ownership.
- [ ] T016 [US2] [Plan:4.1] Extend `workers/spark/voice_worker.py` and the role-scoped worker API for ordered short chunks, partial/final transcript updates, safe retry, heartbeat, bounded backlog, and audio deletion; retain CUDA-only local Whisper behavior.

#### Step 4.2: Add long-form recording and live transcript UX
- **Requirements**: REQ-007, REQ-008, REQ-009, REQ-026
- **Design inputs**: `browser-workspace` voice behavior/bindings, bounded voice contracts
- **Description**: Replace the single 30-second upload flow with a 30-minute session composed of bounded chunks. Show duration, partial transcript, worker state, finish/cancel, and actionable errors. Do not use browser/cloud transcription as a silent fallback.

Tasks:
- [ ] T017 [US2] [Plan:4.2] Implement bounded chunk capture, sequence tracking, resumable requests, finish/cancel, and incremental transcript display in `apps/web/src/lib/components/ChatWorkspace.svelte` and `apps/web/src/lib/api.ts`.
- [ ] T018 [US2] [Plan:4.2] Add voice queue/heartbeat health reporting and acceptance tests proving duplicate/out-of-order retries do not duplicate transcript or chat messages and processed/cancelled audio is cleared promptly.

### Phase 5: P2 workspace capabilities

#### Step 5.1: Add safe file attachments and processing status (US3)
- **Requirements**: REQ-006, REQ-011
- **Design inputs**: file/knowledge entities in `spec.md`, identity and retention foundations
- **Description**: Add allowlisted file/image types, bounded uploads, processing states, and a private storage adapter. Resolve the storage target before production use; do not write durable user content to Vercel ephemeral disk or an unapproved hosted bucket.

Tasks:
- [ ] T019 [US3] [Plan:5.1] Define and implement the private file-storage adapter and metadata in `internal/files/` and `internal/store/`; gate deployment on an approved persistent storage root and verify owner/tenant access.
- [ ] T020 [US3] [Plan:5.1] Add bounded upload/attachment APIs and processing status in `internal/httpapi/files.go`, `internal/chat/`, `api/openapi.yaml`, and `apps/web/src/lib/components/ChatWorkspace.svelte`; reject unsupported, oversized, malformed, or unauthorized content with explicit errors.

#### Step 5.2: Add knowledge collections, retrieval, and citations (US3)
- **Requirements**: REQ-011, REQ-012
- **Design inputs**: file storage and ACL model, PostgreSQL data model
- **Description**: Add extraction, collection membership, a simple baseline retrieval path, provider interfaces for embeddings/extraction, and inspectable source citations. Keep local providers as the default and cap document, embedding, and context sizes.

Tasks:
- [ ] T021 [US3] [Plan:5.2] Add collection/document/chunk metadata and a bounded baseline retrieval service in `internal/knowledge/` and `internal/store/`; use configurable local extraction/embedding adapters and test malformed/oversized inputs.
- [ ] T022 [US3] [Plan:5.2] Add collection management, conversation/preset attachment, cited excerpts, and source navigation in `internal/httpapi/knowledge.go`, `api/openapi.yaml`, and Svelte workspace components.

#### Step 5.3: Add policy-controlled web research (US3)
- **Requirements**: REQ-013, REQ-025
- **Design inputs**: provider registry, knowledge collections, local-first and privacy constraints
- **Description**: Implement opt-in external research with strict URL/IP validation, redirect revalidation, response/time/size caps, and policy blocking for loopback/private/link-local destinations. Treat retrieved content as untrusted and make sources inspectable.

Tasks:
- [ ] T023 [US3] [Plan:5.3] Implement an allow-policy-controlled web fetcher in `internal/research/` with SSRF defenses, bounded responses, timeouts, redirect checks, and tests for private/loopback and malformed URLs.
- [ ] T024 [US3] [Plan:5.3] Add research request/status/citation APIs and UI in `internal/httpapi/research.go`, `api/openapi.yaml`, and `apps/web/src/lib/components/`; allow users to save selected sources into an authorized knowledge collection.

#### Step 5.4: Add disabled-by-default media provider adapters (US3)
- **Requirements**: REQ-010, REQ-024
- **Design inputs**: provider registry and resource-policy model
- **Description**: Define health-checked image/video generation adapters and user-visible capability states. Do not activate any provider without explicit admin configuration, health/behavior validation, resource limits, and data-processing disclosure.

Tasks:
- [ ] T025 [US3] [Plan:5.4] Add image/video provider interfaces, configuration, health checks, bounded job records, and unavailable/disabled UI in `internal/media/`, `internal/httpapi/media.go`, `internal/store/`, and `apps/web/src/lib/`.

#### Step 5.5: Add reusable presets, prompts, tools, and integrations (US4)
- **Requirements**: REQ-014, REQ-015, REQ-016
- **Design inputs**: provider registry, ACL/audit model, local worker contract
- **Description**: Add versioned reusable configurations, controlled prompt/skill import/export, and documented OpenAPI/MCP-compatible tool boundaries. Secrets remain server-side; show tool permissions and risk before activation.

Tasks:
- [ ] T026 [US4] [Plan:5.5] Add versioned model/agent presets with instructions, parameters, approved tools, knowledge attachments, and restore operations in `internal/agents/` and `internal/store/`.
- [ ] T027 [US4] [Plan:5.5] Add reusable prompts/skills and controlled extension/tool definitions in `internal/tools/`, `internal/httpapi/tools.go`, and `api/openapi.yaml`; validate schemas, ownership, permissions, credential isolation, import/export, and audit events.

#### Step 5.6: Add user-controlled notes and explicit memory (US4)
- **Requirements**: REQ-017, REQ-025
- **Design inputs**: identity, ACL, retention, and audit foundations
- **Description**: Add notes that can be explicitly attached to a conversation and optional personalization that is inspectable, editable, and deletable. Do not infer or persist hidden memory without user control.

Tasks:
- [ ] T028 [US4] [Plan:5.6] Implement owner-scoped notes and explicit memory CRUD/attachment in `internal/notes/`, `internal/store/`, `internal/httpapi/notes.go`, and Svelte workspace components, with retention and access tests.

#### Step 5.7: Add bounded productivity and scheduled automation (US7)
- **Requirements**: REQ-018, REQ-023
- **Design inputs**: existing task API, ownership/authorization, resource limits
- **Description**: Add task lists, timers, calendar items, and scheduled prompts with owner, recurrence, run state, bounded concurrency, and cancellation. Never run scheduled work under stale permissions or silently switch providers.

Tasks:
- [ ] T029 [US7] [Plan:5.7] Add bounded task-list, timer, and calendar records/services in `internal/automation/` and `internal/store/`, reusing the existing task API where semantics match.
- [ ] T030 [US7] [Plan:5.7] Add an auditable scheduler with recurrence validation, run status, cancellation, quota checks, and policy revalidation in `internal/automation/`, `internal/httpapi/automation.go`, and `api/openapi.yaml`.

#### Step 5.8: Add isolated agent execution and reviewable artifacts (US5)
- **Requirements**: REQ-019, REQ-025
- **Design inputs**: agent-worker boundary, worker API, explicit permission and resource constraints
- **Description**: Execute commands only in a disposable, isolated workspace on an approved execution host. Deny host/root access and privileged/destructive operations by default; require explicit authorization, bounded CPU/memory/disk/time, auditable logs, and deterministic process/file cleanup.

Tasks:
- [ ] T031 [US5] [Plan:5.8] Add a workspace runtime interface and least-privilege provisioner in `internal/workspace/` and a separately run worker entrypoint under `cmd/`; do not enable execution until isolation and resource limits are verified on the approved host.
- [ ] T032 [US5] [Plan:5.8] Add action approval, progress/command logs, file browsing, artifact retrieval, cancellation, and cleanup APIs/UI in `internal/httpapi/workspaces.go`, `api/openapi.yaml`, and `apps/web/src/lib/`; test denied escape and quota cases.

### Phase 6: P3 collaboration and administration

#### Step 6.1: Add user/group and role administration (US7)
- **Requirements**: REQ-021, REQ-024
- **Design inputs**: access foundations from Step 2.1, current magic-link auth
- **Description**: Add authorized user/group/role management and a migration path to OIDC/federated sign-in and provisioning. Retain the current owner login flow during migration and avoid granting access through email alone.

Tasks:
- [ ] T033 [US7] [Plan:6.1] After migration 007 is finalized and verified, add the next contiguous user/group/role and persistent-audit migration, then add admin APIs and Svelte screens for invitations and resource grants in `internal/httpapi/admin_users.go`, `api/openapi.yaml`, and `apps/web/src/lib/components/`; test unauthorized administration and cross-user denial.

#### Step 6.2: Add shared spaces and collaboration (US6)
- **Requirements**: REQ-020, REQ-021
- **Design inputs**: membership ACLs, conversation/message persistence, audit events
- **Description**: Add shared channels or equivalent spaces with membership controls, threads, reactions, mentions, attachments, and searchable history. Each read and write must re-check current membership.

Tasks:
- [ ] T034 [US6] [Plan:6.2] Add shared-space membership, thread, reaction, mention, attachment, and history services/routes in `internal/collaboration/`, `internal/store/`, `internal/httpapi/collaboration.go`, and `apps/web/src/lib/`.

#### Step 6.3: Add data portability, sharing, and deletion controls (US6)
- **Requirements**: REQ-022, REQ-025
- **Design inputs**: audit/retention foundations, conversation/file/knowledge ownership
- **Description**: Add bounded export/import, private-by-default sharing, immediate revocation, deletion propagation, and clearly disclosed temporary-chat and retention behavior. Validate archive contents and ownership before import.

Tasks:
- [ ] T035 [US6] [Plan:6.3] Add scoped export/import jobs and validated archive formats in `internal/portability/`, `internal/httpapi/portability.go`, and `api/openapi.yaml`; enforce quotas and avoid exposing other users' data.
- [ ] T036 [US6] [Plan:6.3] Add share/revoke, temporary-chat, and deletion/retention flows across `internal/chat/`, `internal/files/`, `internal/knowledge/`, `internal/collaboration/`, and Svelte components.

#### Step 6.4: Add platform administration and operational visibility (US7)
- **Requirements**: REQ-023, REQ-024, REQ-025
- **Design inputs**: provider health/limits, worker presence, audit and usage events
- **Description**: Add configurable defaults, announcements, policies, resource limits, event notifications, worker/model/service health, usage, and evaluation views. Admin mutations are authenticated, auditable, and do not reveal secrets.

Tasks:
- [ ] T037 [US7] [Plan:6.4] Add admin configuration, announcements, event notification, worker policy, and resource-limit APIs/UI in `internal/httpapi/admin.go`, `internal/store/`, `api/openapi.yaml`, and `apps/web/src/lib/`.
- [ ] T038 [US7] [Plan:6.4] Add service/worker/model health, usage and evaluation summaries, and actionable offline/degraded/overloaded/failed UI states in `internal/httpapi/health.go` and the admin Svelte components.

#### Step 6.5: Add installable, localization-ready workspace support (US7)
- **Requirements**: REQ-026
- **Design inputs**: existing SvelteKit static SPA and responsive workspace
- **Description**: Provide keyboard and assistive-technology support, localization-ready strings, and installable responsive web access. Offline behavior must not imply that model or worker requests succeeded.

Tasks:
- [ ] T039 [US7] [Plan:6.5] Add the web manifest, installability metadata, accessible focus/labels, and localization-ready string organization in `apps/web/src/` and `apps/web/static/`; validate responsive and keyboard flows with Playwright.

### Phase 7: Cross-cutting validation and delivery

#### Step 7.1: Verify requirements, resource bounds, and operational documentation
- **Requirements**: REQ-001 through REQ-027
- **Design inputs**: all architecture artifacts, API contracts, and staged capability states
- **Description**: Run acceptance, security/isolation, retention, performance, and availability tests. Keep all heavyweight inference out of routine suites; perform bounded hardware checks only on the already selected Dongbo/Spark workers. Update operational documentation with exact setup/configuration commands and explicit feature availability.

Tasks:
- [ ] T040 [Plan:7.1] Add Playwright multi-step acceptance journeys for chat, voice, knowledge/research, isolated execution, and collaboration/admin under `tests/e2e/`; each journey must verify a happy path, denied unauthorized access, persisted read-back, and cleanup.
- [ ] T041 [Plan:7.1] Add bounded queue, upload, retention, workspace-isolation, and worker health tests under `internal/`, `workers/spark/tests/`, and `tests/`; simulate 30-minute voice using synthetic chunks and run real inference only in explicitly scheduled hardware smoke tests.
- [ ] T042 [Plan:7.1] Update `README.md` and `api/openapi.yaml` with repeatable test/migration commands, required variable names, provider opt-in, storage/isolation prerequisites, retention limits, and a truthful implemented/disabled capability matrix.

## Project Structure

```text
api/openapi.yaml
cmd/
  api/
  agent-worker/
  migrate/
  dbcreate/
  workspace-worker/                 # only after isolation host is approved
internal/
  auth/                              # principals, grants, authorization
  chat/                              # conversations, streaming, voice
  collaboration/
  files/
  httpapi/                           # versioned REST handlers
  knowledge/
  media/
  model/                             # provider registry and health
  notes/
  automation/
  portability/
  research/
  store/
    migrations/
  tools/
  workspace/
  testsupport/
apps/web/src/
  lib/components/
  lib/api.ts
  routes/
workers/spark/
  voice_worker.py
  tests/
tests/e2e/
compose.test.yaml
```

Create a domain package only when the corresponding milestone needs it. Keep provider secrets out of browser configuration and worker job payloads. Storage and execution adapters must be replaceable without making the feature appear enabled when no safe backend is configured.

## Testing Strategy

### Test tiers and tooling

- **appType**: Mixed Go REST API + SvelteKit SPA + separately run agent/speech workers.
- **Critical user journeys**:
  1. Sign in, start a chat, select the verified Dongbo model, receive progressive output, reload/search/resume the persisted conversation, then archive/delete it.
  2. Record a 30-minute synthetic voice session in ordered 5-second chunks; see partial transcripts, handle duplicate/reordered retries and a worker outage, finish/cancel, and verify audio cleanup.
  3. Upload a supported document and explicitly request a public URL research fetch; receive a source-grounded answer with inspectable citations and verify private-network URLs are denied.
  4. Create a versioned preset with an approved tool, run a benign task in an isolated workspace, inspect its artifact/logs, and verify an out-of-scope file/process action is denied.
  5. Create two isolated test users, share a restricted space, collaborate, revoke access, and verify a non-member cannot read it; verify admin changes are audited.
- **primaryValidationStack**: Go unit and `httptest` API tests; PostgreSQL 14+ integration tests against an isolated disposable database; Playwright headless Chromium against the running SvelteKit/Go application; Python worker unit tests with stubbed API/inference; opt-in, bounded Dongbo/Spark hardware smoke tests. Normal CI must not load a large model, send email, fetch arbitrary public web pages, or call a hosted provider.
- **Canonical test commands**: The current baseline is `npm run test:go` and `npm run check`; add a top-level `npm test` orchestrating the documented unit, integration, and E2E tiers. Keep tier-specific commands available for local iteration, but do not omit a new suite from the canonical command.
- **Legacy test assets**: Discovered Go tests in `internal/**` and the three-case Python `unittest` suite in `workers/spark/test_voice_worker.py`; these are unit/handler tests, not legacy browser E2E. Keep and extend them. No Playwright/Cypress/Selenium suite or `.github/workflows/` directory was found.

### Independent capability axes and current environment

| Axis | Primary | Fallback and evidence | Gap |
|---|---|---|---|
| `infra-tier` | PostgreSQL 14+ using Docker Compose for repeatable CI/local integration tests. | Docker is currently unavailable (`docker info` failed). A local PostgreSQL 14.22 server responds to `pg_isready`; use it only after confirming `TEST_DATABASE_URL` names a disposable test DB. If neither a container nor a verified isolated PostgreSQL target is available, use in-memory fake repositories for handler logic and mark database/migration integration **UNVERIFIED**. Do not use SQLite as a false substitute for the PostgreSQL-specific migrations, transactions, and `SKIP LOCKED` queue semantics. | With the fake-store fallback, SQL constraints, migration upgrades, row-locking, and transaction behavior are not verified. Never connect test commands to Vercel or the user's application database. |
| `browser-tier` | Playwright with headless Chromium. Node.js 25.8.0 is available; Playwright is not currently declared/installed. Add it as a dev dependency and attempt `npx playwright install --with-deps chromium` independently of Docker. | If that exact browser setup fails after an actual attempt, use Go `httptest` API tests for that iteration and record the exact error; do not treat them as equivalent to browser E2E. | Browser rendering, keyboard interaction, static assets, microphone permission flows, and responsive layouts remain unverified until Playwright passes. |
| Worker/hardware | Stub Ollama and worker HTTP boundaries in routine tests; run bounded smoke checks against the already verified local services only when explicitly scheduled. | No fake success responses in production paths. Worker/model unavailable states must be covered by deterministic test stubs. | Stubs do not prove GPU, local model, network, or host resource behavior; report hardware checks separately. |

Environment observed while planning: Docker unavailable; Node.js 25.8.0 available; Python 3.14.3 available; Playwright package/CLI unavailable; local PostgreSQL 14.22 reports ready. No test database was queried or changed. Baseline `npm run test:go` passed 47 individual Go tests; `npm run check` passed with 0 Svelte diagnostics and `go vet` success; Spark worker `unittest` passed 3 tests. No browser E2E tests were present.

### External dependencies and test infrastructure

| Dependency/boundary | Test strategy |
|---|---|
| PostgreSQL | Real disposable PostgreSQL for migrations, repositories, idempotency, ACLs, leases, and cleanup. Use Docker Compose where available or a verified local test DB; never production/Vercel. |
| Dongbo/Ollama | Stub local, pinned-SSH command/forwarding, and authenticated-HTTPS contracts in routine tests. Do not pull models, load large weights, or call a live remote model in routine tests. Hardware smoke tests must verify the private route and selected model and never fall back to Titan or a hosted model. |
| Spark/Whisper/CUDA | Keep WAV parsing, chunking, request, and failure tests synthetic and model-free. Run CUDA/model checks only on Spark in a bounded hardware validation window; preserve cleanup of tensors and CUDA cache. |
| EKDSend/email | Stub in unit and E2E tests; never send live mail. |
| Web research/media/extensions | Disabled or deterministic local stubs by default. Test URL policy and adapter failures without uncontrolled network access. |
| Filesystem/object storage | Use a per-test temporary directory or isolated test bucket; enforce size quotas and remove only test-owned paths. Production storage remains private and explicitly configured. |
| Browser/API contract | Serve the built SvelteKit assets and Go API in E2E; validate route shapes against `api/openapi.yaml`. Use Playwright fixtures for unique principals, cleanup, and auth denial. |
| Workspace execution | Use a disposable isolated test runtime only; no host filesystem mounts or production credentials. Test resource denial and teardown without running untrusted user code on the API host. |

Add reusable Go test helpers for isolated database setup, UUID-scoped fixtures, auth cookies/bearer roles, and cleanup; Python helpers for fake worker API/inference; and Playwright fixtures for user setup and teardown. Add startup/readiness tests for API, agent worker, Spark worker, migration CLI, database-create CLI, and browser workspace. Every implementation task runs its module-level checks and reports pass/fail/skip counts; a failing required test means the task is not complete.

### Test data, acceptance, and review

- Seed each test with unique user, tenant, conversation, file, and job identifiers; never rely on existing rows.
- Use transaction rollback when possible; otherwise delete only IDs created by that test in `finally`/teardown. Use a disposable database for migration tests.
- For each journey, verify the successful flow, a missing/invalid or unauthorized credential path, persisted write/read-back, and cleanup.
- PASS requires all required tests to exit 0, expected pass/fail/skip counts to agree, and no private data to cross an unauthorized boundary.
- Chat acceptance: progressive status/content is visible, cancellation terminates work, follow-ups remain ordered, and reload returns persisted messages without indefinite pending state.
- Voice acceptance: 360 ordered synthetic chunks can complete within policy bounds; duplicate/reordered retries do not duplicate transcript; pending queue never exceeds its cap; audio clears after processing/cancel; on verified hardware, each 5-second chunk is visible within 10 seconds under normal load and worker degradation appears within 45 seconds.
- Knowledge/research acceptance: citations link to stored excerpts; unsupported/oversized files produce explicit failures; private/loopback network destinations are blocked.
- Workspace acceptance: test confirms the worker cannot read/write outside its assigned boundary, limits stop work, logs/artifacts are attributable, and workspace processes/files are cleaned on cancel or expiry.
- Collaboration/admin acceptance: cross-user reads/writes are denied, revoked shares immediately stop revealing data, and sensitive changes create audit records.
- Final review verifies the approved per-capability test stack was attempted independently, migration target was isolated, provider opt-in remained explicit, no real model calls occurred in normal tests, and every fallback/gap is recorded per axis.

## Requirement Mapping

| REQ ID | Description | Plan Items | Implementation Evidence |
|---|---|---|---|
| REQ-001 | Conversation lifecycle, search, organization, and message edit/regenerate | 3.1, 3.2 | `internal/chat/`, `internal/store/chat.go`, `internal/httpapi/chat.go`, `ChatWorkspace.svelte` |
| REQ-002 | Responsive progressive chat, states, cancellation, queued follow-ups | 3.2 | `internal/worker/agent.go`, `internal/httpapi/worker.go`, `ChatWorkspace.svelte` |
| REQ-003 | Select and compare enabled models | 3.2 | `internal/model/`, `ChatWorkspace.svelte`, `api/openapi.yaml` |
| REQ-004 | Configure providers/presets and disable unverified models | 2.2, 3.2 | `internal/model/`, `internal/config/`, admin API/UI |
| REQ-005 | Use verified Dongbo/Spark only initially; exclude Titan | 2.2, 3.2 | provider registry/config, worker routing tests |
| REQ-006 | Bounded supported files/images/URLs with processing status | 5.1 | `internal/files/`, `internal/httpapi/files.go`, workspace UI |
| REQ-007 | Explicit speech/TTS worker availability; no silent cloud fallback | 2.2, 4.1, 4.2 | provider registry, voice API, Spark worker, voice UI |
| REQ-008 | 30-minute incremental, ordered, finish/cancel voice sessions | 4.1, 4.2 | voice schema/API, Spark worker, `ChatWorkspace.svelte` |
| REQ-009 | Voice size, duration, transcript, queue, and cleanup bounds | 4.1, 4.2, 7.1 | voice persistence/worker/UI and bounded acceptance tests |
| REQ-010 | Health-checked image/video adapters, unverified providers disabled | 2.2, 5.4 | `internal/media/`, provider registry, media status UI |
| REQ-011 | Knowledge collections and source-grounded cited answers | 5.1, 5.2 | `internal/knowledge/`, file metadata, citation UI |
| REQ-012 | Baseline/hybrid retrieval path, configurable providers, bounded context | 5.2 | `internal/knowledge/`, retrieval and embedding adapters |
| REQ-013 | Cited web research and save sources with explicit network policy | 5.3 | `internal/research/`, fetcher policy, research UI |
| REQ-014 | Reusable versioned model/agent presets | 5.5 | `internal/agents/`, persistence and preset UI |
| REQ-015 | Prompts, skills, controlled extension import/export and access | 5.5 | `internal/tools/`, ownership and import/export APIs |
| REQ-016 | OpenAPI/MCP-compatible integrations with server-side credentials | 2.2, 5.5 | provider/tool adapters, server-only secret config |
| REQ-017 | User-managed notes and explicit personalization/memory | 5.6 | `internal/notes/`, notes and memory UI |
| REQ-018 | Bounded tasks, timers, calendars, and scheduled prompts | 5.7 | `internal/automation/`, scheduler, status/cancel routes |
| REQ-019 | Isolated, bounded agent workspaces with review and cleanup | 5.8, 7.1 | workspace worker/runtime, APIs, isolation tests |
| REQ-020 | Membership-controlled collaboration, threads, reactions, mentions | 6.2 | `internal/collaboration/`, shared-space UI |
| REQ-021 | Users/groups, roles, resource ACLs, federation/provisioning path | 2.1, 6.1 | `internal/auth/`, access migrations, admin APIs |
| REQ-022 | Export/import/archive/share/revoke/delete and retention disclosure | 6.3 | `internal/portability/`, lifecycle operations, UI |
| REQ-023 | Admin defaults, policies, resource limits, events, usage/evaluation | 5.7, 6.4 | admin APIs, audit/usage stores, admin UI |
| REQ-024 | Service/worker/model health and actionable states | 2.2, 4.1, 6.4 | health APIs, worker heartbeat, admin/workspace status |
| REQ-025 | Local-first opt-in, minimal intermediate retention, audit controls | 2.1, 2.2, 5.3, 5.8, 6.3, 6.4 | provider/storage policies, ACL/audit, lifecycle and sandbox |
| REQ-026 | Accessible, localization-ready, installable responsive UI | 3.2, 4.2, 6.5 | Svelte workspace, accessibility and Playwright checks |
| REQ-027 | Staged delivery, measurable acceptance, truthful unavailable states | 1.1, 1.2, 2.1, 7.1 | test scaffold, safe test database guards, API contracts, acceptance suite, capability matrix |
