# EKDBot implementation guide

This index is not the full contract. Do not implement from this file alone;
follow the artifact paths below.

## Global artifacts

- `unit_graph.yaml`
  - All implementation workers read it for unit entrypoints, dependencies,
    signatures, and shared references.
  - Filter to the assigned unit; source anchors are discovery evidence, not
    rewrite scope.
- `migration_boundary.yaml`
  - All workers read it to determine `must_rewrite`, `copy_as_is`, and allowed
    residue. Do not expand scope from source anchors.
- `wire_contracts.yaml`
  - API and integration workers filter rows by `unit`; preserve target contracts
    and heed semantic divergence.
- `shared_modules.yaml`
  - Filter modules by `used_by_units`; each unit's `shared_refs.used_fields`
    must be a subset of the module field list.
- `cross_unit_state.yaml`
  - Filter flows where the assigned unit is writer or reader. Any non-matched
    flow requires runtime confirmation.
- `seams.yaml`
  - Filter by `cut_between`; honor the frozen-side rule and concrete bridge
    mapping.
- `project-structure.md`, `tech-stack.md`, `data-model.md`
  - Context for repository boundaries, existing dependencies, and persisted
    schema; these record current facts, not a target design.

## Implementation Guide

### `chat-home` — `GET /`

- Read `units/chat-home/behavior.yaml` for auth gating and initial chat behavior.
- Read `units/chat-home/bindings.yaml` for Next route and runtime wiring.
- Read `units/chat-home/unit_decomposition.yaml` for non-binding split candidates.
- Read the global migration boundary; rewrite scope is only its `must_rewrite`
  entries.
- Filter shared modules, state flows, and seams by `chat-home`; read global
  wire-contract rows relevant to its API dependencies.
- Before DONE report artifact paths read, preserved behavior, unresolved
  contracts, and frontend/build/runtime evidence.

### `chat-new-session` — `GET /s`

- Read `units/chat-new-session/behavior.yaml`,
  `units/chat-new-session/bindings.yaml`, and
  `units/chat-new-session/unit_decomposition.yaml`.
- Filter shared modules, state flows, and seams by `chat-new-session`; read
  matching wire-contract rows.
- Before DONE report artifact paths read, preserved behavior, unresolved
  contracts, and frontend/build/runtime evidence.

### `chat-resume-session` — `GET /s/{sessionId}`

- Read `units/chat-resume-session/behavior.yaml`,
  `units/chat-resume-session/bindings.yaml`, and
  `units/chat-resume-session/unit_decomposition.yaml`.
- Filter shared modules, state flows, and seams by `chat-resume-session`; read
  matching wire-contract rows.
- Before DONE report artifact paths read, preserved behavior, unresolved
  contracts, and frontend/build/runtime evidence.

### `auth-api` — `GET/POST /api/auth/*`

- Read `units/auth-api/behavior.yaml`, `units/auth-api/bindings.yaml`, and
  `units/auth-api/unit_decomposition.yaml`.
- Filter wire contracts by `auth-api`; filter shared modules, state flows, and
  seams by unit reference.
- Read the migration boundary before replacing Better Auth; implement
  single-use magic links and server-side sessions as described by its target
  contract.
- Before DONE report token/session handling, preserved failure behavior,
  unresolved provider requirements, and focused security/runtime evidence.

### `agent-runtime` — Eve-generated agent endpoints

- Read `units/agent-runtime/behavior.yaml`,
  `units/agent-runtime/bindings.yaml`, and
  `units/agent-runtime/unit_decomposition.yaml`.
- Filter wire contracts by `agent-runtime`; filter shared modules, state
  flows, and seams by unit reference.
- Keep streaming, cancellation, interaction, and worker execution explicitly
  deferred unless a concrete Go worker contract is implemented.
- Before DONE report preserved or intentionally deferred behavior and evidence
  that the UI does not claim pending tasks have executed.

### `task-api` — `/healthz` and `/v1/tasks`

- Read `units/task-api/behavior.yaml`, `units/task-api/bindings.yaml`, and
  `units/task-api/unit_decomposition.yaml`.
- Filter wire contracts by `task-api`; read the seam bridge rule and preserve
  schema, tenancy, idempotency, pagination, and problem responses.
- Before DONE report each preserved contract and focused Go test evidence.

### `api-process` — `go run ./cmd/api`

- Read `units/api-process/behavior.yaml`, `units/api-process/bindings.yaml`,
  and `units/api-process/unit_decomposition.yaml`.
- Filter shared modules, state flows, and seams by `api-process`; honor
  migration boundary scope.
- Before DONE report protected runtime configuration, startup/shutdown
  behavior, and build/test evidence.

### `migration-cli` — `go run ./cmd/migrate`

- Read `units/migration-cli/behavior.yaml`,
  `units/migration-cli/bindings.yaml`, and
  `units/migration-cli/unit_decomposition.yaml`.
- Filter shared modules and state flows by `migration-cli`; do not run
  migrations against production without explicit authorization.
- Before DONE report migration validation and targeted Go test evidence.
