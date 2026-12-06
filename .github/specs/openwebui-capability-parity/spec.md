# Feature Specification: EKDBot AI Workspace Capability Parity

> Governed by: Current user requirements; no project constitution was found.

**Feature Branch**: Not assigned
**Created**: 2026-12-02
**Status**: Draft
**Input**: User requests EKDBot to adopt the official Open WebUI v0.9.1 source as its application foundation, retain the existing EKDBot worker/control-plane capabilities, and deploy the application on the AskOrAct DGX Spark behind the existing Hostinger VPS.

## Scope Baseline

- **Discovery method**: Reviewed Open WebUI's official feature documentation and the v0.9.1 upstream source/license, alongside the existing EKDBot architecture and worker contracts.
- **Total items discovered**: 12 capability domains grouped from the public product documentation.
- **Items in scope**: 12. All documented capability domains relevant to an AI workspace are included for staged delivery. Provider-specific products are grouped behind provider/standard adapters rather than counted as separate features.
- **Capability domains**: conversations and chat; model/provider management; voice and media; knowledge and document retrieval; web research; workspace and extensions; notes and memory; agent execution; productivity and automation; collaboration; identity and access; administration and deployment.

### Scope and implementation boundaries

- Use the official Open WebUI v0.9.1 source as EKDBot's primary UI and application backend foundation. Keep its upstream license files and notices intact, record the upstream commit, and keep the code inside the EKDBot repository. Do not edit or link the separate AskOrAct project.
- Build the ARM64 application image only from the pinned upstream Open WebUI v0.9.1 source and publish it to private GHCR from pushes to `main`. Keep the deployment in `/home/ci2p/.local/share/ekdbot/open-webui`, persist application data in its existing bind-mounted `data/` directory, and bind the app to DGX loopback only. The Spark poller must test candidates with an isolated SQLite database and promote immutable image digests only after health checks; migration-changing releases require explicit approval after a fresh production backup. Expose the app at `bot.ekddigital.com` through the existing Hostinger VPS HTTPS proxy and restricted reverse tunnel. Do not deploy the previous Go/SvelteKit application in this phase, create Vercel Services, or change `ekdbot.ekddigital.com`.
- The user has approved EKDBot branding only while total end users remain at or below 50 in any rolling 30-day period. Permit first-admin bootstrap only on the protected deployment when the Open WebUI user table is empty; block subsequent self-signup and retain Open WebUI license notices. Obtain written/enterprise permission before exceeding the limit or changing this policy.
- Keep Titan excluded. Keep coding inference on Dongbo, run the agent queue worker on Spark, and allow that worker to reach Dongbo only through a private, authenticated encrypted transport (the selected route is a host-key-pinned SSH tunnel; an authenticated TLS endpoint is an explicit alternative). Keep speech transcription on Spark. Do not enable the cross-host route until connectivity, authentication, and behavior are verified. Other models, TTS engines, image/video providers, and integrations remain unavailable until their connectivity, behavior, resource use, and security are verified.
- The target includes local-first operation and pluggable external providers. External services must be explicitly configured; the product must not silently send private data to a hosted provider.
- Agent execution is in scope only with isolated workspaces, explicit permission boundaries, resource limits, and auditable actions. It must not grant an agent unrestricted access to the host.
- Deliver the capability set in ordered milestones. This specification records the complete target; it does not imply that every capability is currently implemented or that every provider is available.

## User Scenarios & Testing

### User Story 1 - Work in a persistent AI chat (Priority: P1)

As a user, I can start and resume conversations, choose an available model, stream responses, and organize my work in a responsive chat workspace.

**Why this priority**: Conversations are the primary entry point and the foundation for voice, files, tools, and knowledge.

**Independent Test**: Start a conversation, send a prompt, observe a streamed response, switch to another enabled model, reload the page, and resume the conversation.

**Acceptance Scenarios**:

1. **Given** a reachable, enabled model, **When** I send a prompt, **Then** the response appears progressively and the conversation is saved.
2. **Given** a saved conversation, **When** I return to it, **Then** its messages and selected context are restored.
3. **Given** a model is unavailable, **When** I try to use it, **Then** the interface explains its status and does not leave the request pending indefinitely.

### User Story 2 - Speak naturally and see transcription while talking (Priority: P1)

As a user, I can dictate a long request, see transcription arrive during recording, correct or cancel it, and submit it as a chat message.

**Why this priority**: The user explicitly requested live transcription and 20–30-minute voice sessions rather than a short recording upload.

**Independent Test**: Record a 30-minute test session in bounded chunks, observe incremental transcript updates, finish or cancel, and verify that processed audio is removed.

**Acceptance Scenarios**:

1. **Given** the speech worker is online, **When** I begin speaking, **Then** the interface shows recording duration and partial transcript updates.
2. **Given** the worker goes offline or its queue is full, **When** another chunk would be sent, **Then** the interface reports the condition and preserves no unbounded audio backlog.
3. **Given** I cancel or finish a session, **When** processing settles, **Then** the final transcript is either sent as a user message or clearly reported as empty/failed.

### User Story 3 - Use documents and web sources in a conversation (Priority: P2)

As a user, I can attach files or links, ask questions grounded in them, and inspect the sources used in the response.

**Why this priority**: Document analysis and research extend ordinary chat into useful work while keeping answers verifiable.

**Independent Test**: Attach a supported document and a public webpage, ask a question whose answer is present in each, and confirm the answer identifies relevant sources.

**Acceptance Scenarios**:

1. **Given** a supported file, **When** I attach it to a chat or knowledge collection, **Then** I can see whether it is uploading, processing, ready, or failed.
2. **Given** a response uses retrieved material, **When** I inspect the response, **Then** I can navigate to the cited source and relevant excerpt.
3. **Given** a private-network or unsupported URL, **When** I try to fetch it, **Then** the request is blocked or handled according to an explicit administrator policy.

### User Story 4 - Configure reusable agents and tools (Priority: P2)

As a user or administrator, I can create reusable model configurations with instructions, approved tools, knowledge, and parameters.

**Why this priority**: Reusable configurations make the system adaptable without hard-coding every workflow.

**Independent Test**: Create a configuration with a system instruction and an approved tool, start a chat with it, then edit and restore an earlier configuration version.

**Acceptance Scenarios**:

1. **Given** I have permission to create a model preset, **When** I save its instructions and allowed tools, **Then** it appears as a selectable option.
2. **Given** a tool requires a secret, **When** the model calls it, **Then** the model sees only the tool's permitted input and result, never the secret.
3. **Given** a tool or extension is untrusted, **When** an administrator considers enabling it, **Then** the risk and required permissions are visible before activation.

### User Story 5 - Delegate work to an isolated execution environment (Priority: P2)

As a user, I can ask an agent to inspect or modify files and run bounded commands in a workspace, then review the resulting files and output.

**Why this priority**: EKDBot is intended to support coding and task execution, but this power must be constrained and reviewable.

**Independent Test**: Run a benign file-edit/test task in a disposable workspace, inspect its command and file results, and verify the host and unrelated workspaces remain inaccessible.

**Acceptance Scenarios**:

1. **Given** an execution workspace is provisioned, **When** the agent runs a task, **Then** the user can see progress, logs, files, and generated artifacts.
2. **Given** a requested action exceeds its permissions or resource limits, **When** the agent attempts it, **Then** the action is denied with an actionable explanation.
3. **Given** a workspace is no longer needed, **When** its retention period ends or the user deletes it, **Then** its temporary files and processes are cleaned up.

### User Story 6 - Collaborate and share work (Priority: P3)

As a team member, I can collaborate in shared spaces, involve approved models, and control who can access conversations and workspace items.

**Why this priority**: Collaboration and sharing extend a personal workspace to teams while depending on reliable identity and permissions.

**Independent Test**: Create a restricted shared space, invite a permitted second user, exchange messages and reactions, and verify an uninvited user cannot access it.

**Acceptance Scenarios**:

1. **Given** a shared channel, **When** an authorized member mentions an enabled model, **Then** its response appears in the shared conversation with its author and status identified.
2. **Given** a user lacks access to a conversation or resource, **When** they request it, **Then** no private content is returned.
3. **Given** a user shares a conversation, **When** they revoke the share, **Then** the shared link no longer reveals its content.

### User Story 7 - Govern and operate the platform (Priority: P3)

As an administrator, I can manage identity, model availability, resource use, operational health, user access, and platform defaults.

**Why this priority**: Safe, reliable operation is required before broad adoption or activation of additional workers and integrations.

**Independent Test**: Configure users and roles, inspect worker and model health, set resource limits, and review usage and evaluation data.

**Acceptance Scenarios**:

1. **Given** a worker is offline or unhealthy, **When** an administrator or user views status, **Then** its state and last heartbeat are visible.
2. **Given** a model exceeds its configured usage or resource policy, **When** a new request is routed, **Then** the request is rejected or queued with a clear status.
3. **Given** an administrator changes a sensitive system setting, **When** the change is saved, **Then** the change is confirmed and auditable.

### Edge Cases

- Speech workers stop, restart, or process chunks out of order; duplicate chunks and finish requests must not duplicate transcript text or chat messages.
- A voice session reaches its time, transcript-size, per-tenant backlog, or storage limit.
- A conversation's model becomes unavailable midway through generation or a multi-model comparison.
- Documents are malformed, oversized, encrypted, unsupported, or contain unsafe active content.
- A retrieval result contains prompt-injection content or the user attempts to fetch a private/loopback URL.
- A user loses access to a resource after attaching it to a conversation, model, folder, or shared channel.
- A tool times out, is revoked, returns malformed output, or attempts an action outside its granted permissions.
- A terminal workspace runs out of storage, memory, or time, or is abandoned while processes remain active.
- A scheduled task runs while its model/provider is unavailable or its owner has lost permission.
- A user deletes, exports, archives, or shares data while background processing is still active.
- A local model or worker is unavailable while hosted providers are configured; no automatic external fallback may disclose private data.
- Multiple users submit work concurrently and exceed per-user, per-tenant, or per-worker limits.

## Requirements

### Functional Requirements

- **REQ-001**: Users MUST be able to start, resume, search, archive, organize, and delete conversations, and to edit or regenerate eligible messages.
- **REQ-002**: The chat workspace MUST support responsive layouts, progressive responses, clear generation states, cancellation, and queued follow-up messages.
- **REQ-003**: Users MUST be able to select among enabled models and compare multiple enabled models without losing conversation context.
- **REQ-004**: Administrators MUST be able to configure model/provider connections and model presets; unavailable or unverified models MUST be clearly disabled rather than represented as usable.
- **REQ-005**: Initial model routing MUST exclude Titan, keep coding inference on Dongbo, and use the Spark agent worker only through a verified private authenticated encrypted connection (host-key-pinned SSH tunnel or explicitly configured authenticated TLS); speech transcription MUST remain on Spark. Additional models require health and behavior verification before activation.
- **REQ-006**: Users MUST be able to attach supported files, images, and public URLs to conversations, with visible processing status, size/type limits, and useful failure messages.
- **REQ-007**: Users MUST be able to use speech-to-text and text-to-speech through explicitly configured workers, with visible availability and no silent browser/cloud transcription fallback.
- **REQ-008**: Voice dictation MUST support sessions up to 30 minutes, present incremental transcript updates during recording, support finish/cancel, preserve chunk order, and avoid duplicate messages on retry.
- **REQ-009**: Audio capture and transcription MUST be bounded by chunk-size, session-duration, transcript-size, and pending-queue limits; processed or cancelled audio MUST be deleted promptly.
- **REQ-010**: The system MUST provide configurable, health-checked adapters for image and video generation and MUST keep unverified providers disabled.
- **REQ-011**: Users MUST be able to create and manage knowledge collections, attach files or collections to conversations and reusable models, and receive source-grounded answers with inspectable citations.
- **REQ-012**: Knowledge retrieval MUST support a simple baseline mode and a path to hybrid retrieval, configurable extraction/embedding providers, and full-document context where size and policy permit.
- **REQ-013**: Users MUST be able to request web research, inspect cited sources, and save selected source material into a knowledge collection; external network access MUST follow explicit policy.
- **REQ-014**: Authorized users MUST be able to create reusable model/agent presets with instructions, parameters, approved tools, and attached knowledge, and to review or restore prior versions.
- **REQ-015**: The platform MUST support reusable prompts, task-specific skills, and extension/tool definitions with controlled import/export and ownership/access rules.
- **REQ-016**: Integrations MUST be connectable through documented provider, OpenAPI, or MCP-compatible boundaries; credentials MUST remain server-side and must not be exposed to a model or unauthorized user.
- **REQ-017**: Users MUST be able to create and edit notes, attach notes to conversations, and explicitly manage any persistent personalization or memory.
- **REQ-018**: Users MUST be able to use bounded task lists, timers, calendar entries, and scheduled prompt automations, with clear ownership, recurrence, run status, and cancellation.
- **REQ-019**: Agent execution MUST use isolated, resource-limited workspaces with visible command/progress output, file browsing, artifact retrieval, and reliable cleanup; privileged or destructive operations MUST require explicit authorization.
- **REQ-020**: Users MUST be able to collaborate through shared channels or equivalent spaces with membership controls, threads, reactions, mentions, attachments, and searchable history.
- **REQ-021**: The platform MUST provide authenticated user and group management, role-based and per-resource access controls, and a migration path to federated sign-in and automated provisioning.
- **REQ-022**: Users MUST be able to export, import, archive, share, revoke sharing, and delete their conversations and eligible workspace data, with retention and temporary-chat behavior clearly disclosed.
- **REQ-023**: Administrators MUST be able to configure defaults, announcements, worker/model policies, resource limits, and event notifications, and review usage and model-evaluation outcomes.
- **REQ-024**: The platform MUST expose service, worker, and model health and provide actionable offline, degraded, overloaded, and failed states to users and administrators.
- **REQ-025**: The platform MUST support local-first operation with explicit external-provider opt-in, minimize retained intermediate data, and provide auditable controls for data access and processing.
- **REQ-026**: The interface MUST support keyboard and assistive-technology use, localization-ready text, and installable responsive web access.
- **REQ-027**: Every in-scope feature MUST be introduced through staged delivery with measurable acceptance tests; unimplemented areas MUST be identified as unavailable rather than implied to work.
- **REQ-028**: EKDBot MUST use the pinned official Open WebUI source as its primary application foundation, retain all applicable upstream license notices, and keep the imported source within the EKDBot repository.
- **REQ-029**: EKDBot MUST use its own branding only while the deployment remains within the license's limit of 50 end users in any rolling 30-day period; self-signup MUST remain disabled after the protected first-admin bootstrap unless an authorized license permits a larger audience.
- **REQ-030**: The ARM64 Open WebUI image MUST be built only from the pinned upstream v0.9.1 source and published to private GHCR from approved `main` updates. The AskOrAct DGX Spark MUST poll and test candidate releases with an isolated SQLite database, then promote immutable image digests only after health checks; migration-changing releases MUST require explicit approval after a fresh production database backup. The active application MUST run by itself in `/home/ci2p/.local/share/ekdbot/open-webui`, with persistent data and a loopback-only application port. The existing Hostinger VPS MUST provide HTTPS ingress for `bot.ekddigital.com` through the restricted reverse tunnel. The deployment MUST NOT add the legacy Go/SvelteKit application or change `ekdbot.ekddigital.com`.
- **REQ-031**: Work on EKDBot MUST NOT modify, depend on, or share runtime credentials or data with AskOrAct.

### Key Entities

- **Conversation**: A user's persistent or temporary interaction containing messages, model selection, attached context, and lifecycle state.
- **Message**: A user, assistant, tool, or system contribution, with content, timestamps, status, and relevant provenance.
- **Model connection**: A configured provider/worker endpoint, supported capabilities, availability, resource policy, and access rules.
- **Model preset / agent**: A reusable configuration containing instructions, model parameters, tools, knowledge, and version history.
- **File / knowledge collection**: User-provided or imported content, its processing state, access policy, extraction results, and retrieval metadata.
- **Voice session**: A bounded recording/transcription workflow with ordered chunks, partial/final transcript, worker state, and retention deadline.
- **Tool / extension**: A callable capability with its schema, owner, permissions, credential boundary, version, and execution outcome.
- **Workspace**: An isolated environment for agent files, commands, processes, resource limits, and generated artifacts.
- **User / group / permission**: An authenticated principal and its memberships, roles, and resource-specific capabilities.
- **Shared space**: A collaborative conversation space with members, messages, threads, reactions, and visibility rules.
- **Automation / calendar item**: A scheduled or time-based action with owner, recurrence, run state, and cancellation.
- **Audit / usage event**: A record of security-relevant changes, model/worker activity, usage, and administrative actions.

### Assumptions

- Publicly documented product capabilities define the parity target; vendor-specific provider lists are examples, not a requirement to build a bespoke integration for each vendor.
- Work is delivered in milestones, with the current responsive-chat and live-voice work forming the initial milestone.
- Existing model/worker compute remains on the user's chosen hosts. Models are loaded only when useful, queues and storage are bounded, and temporary audio/workspace data is cleaned up.
- Hosted inference, external search, cloud storage, and external extensions require explicit configuration and must never be selected as an invisible fallback.
- Multi-user collaboration and enterprise-grade identity are target capabilities, but deployment to production remains gated on a security and access-control review.
- Exact retention periods, provider priorities beyond the already verified models, and public versus private sharing defaults will be set during implementation planning using privacy-preserving defaults.

## Success Criteria

### Measurable Outcomes

- **SC-001**: 100% of the 27 requirements are mapped to a delivery milestone and at least one verifiable acceptance test before implementation begins.
- **SC-002**: A user can complete the basic flow—start chat, select an enabled model, send a prompt, receive a response, and resume the conversation—without encountering a dead-end or indefinite pending state.
- **SC-003**: A 30-minute voice session can be captured without a short-upload timeout, with partial transcription visible during recording and no audio chunks retained after successful processing or cancellation.
- **SC-004**: Under normal worker load, each five-second voice chunk's transcript becomes visible within 10 seconds of capture; degraded/offline states are shown within 45 seconds of the last worker heartbeat.
- **SC-005**: 100% of model requests are routed only to enabled, health-checked providers permitted for that user; Titan and unverified providers receive no requests.
- **SC-006**: All tested cross-user and cross-tenant access attempts to private conversations, files, knowledge, tools, and workspaces are denied.
- **SC-007**: Every agent-execution test confirms the workspace cannot read or modify host files outside its assigned boundary and is stopped or cleaned up when its limits are reached.
- **SC-008**: The interface reports upload, retrieval, model, worker, and automation failures with a user-actionable status rather than silently waiting or reporting false success.
- **SC-009**: Core chat with a configured local model remains usable without contacting an external inference provider; external processing is visible and opt-in.
- **SC-010**: Users can export and delete their own eligible data, and deletion removes associated temporary audio and workspace data within the documented retention window.

## Reference Material

- [Open WebUI features overview](https://docs.openwebui.com/features/)
- [Open WebUI chat and conversations](https://docs.openwebui.com/features/chat-conversations/)
- [Open WebUI workspace](https://docs.openwebui.com/features/workspace/)
- [Open WebUI knowledge bases and document chat](https://docs.openwebui.com/features/workspace/knowledge/)
- [Open WebUI extensibility](https://docs.openwebui.com/features/extensibility/)
- [Open WebUI authentication and access](https://docs.openwebui.com/features/authentication-access/)
- [Open WebUI administration](https://docs.openwebui.com/features/administration/)
- [Open WebUI channels](https://docs.openwebui.com/features/channels/)
- [Open WebUI license](https://docs.openwebui.com/license)
