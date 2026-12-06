# Requirements Quality Checklist

## Requirement ID Coverage

- [x] All requirements use `REQ-XXX` format.
- [x] IDs are unique and sequential.

## Testability

- [x] Every requirement is independently testable.
- [x] User scenarios include concrete acceptance scenarios.

## Completeness

- [x] Scope baseline identifies the discovery method, domain count, and included scope.
- [x] User scenarios are prioritized.
- [x] Functional requirements cover the 12 grouped capability domains.
- [x] Success criteria are measurable and user-focused.

## Constitution Alignment

- [x] No project constitution was found; the specification records that constraint.
- [x] The user's stated exclusions and operating constraints are captured: no Titan, verified models first, bounded compute/storage, and explicit external-provider use.

## Licensing and Provenance

- [x] The user approved adopting the official Open WebUI v0.9.1 source as EKDBot's foundation.
- [x] The official v0.9.1 license permits EKDBot branding only at or below 50 end users in any rolling 30-day period, unless written or enterprise permission allows more.
- [x] The imported source retains the required upstream license, notice, and license-history files.
- [x] The existing owner account is the only Open WebUI user; first-admin bootstrap and subsequent self-signup are disabled in production.
- [x] The separate AskOrAct project is not modified or linked into this deployment.

## Application Priority

- [x] Open WebUI is the primary product and user-facing application.
- [x] The old SvelteKit UI is a migration reference only; new user-facing features belong in Open WebUI.
- [x] Deploy only upstream Open WebUI in this phase; do not include Go endpoints/services or the legacy SvelteKit app.
- [x] Build from the pinned official upstream source and publish to private GHCR; keep the DGX app loopback-only and use the existing Hostinger VPS for HTTPS ingress.
- [x] Candidate releases use an isolated SQLite database; automatic promotion is health-gated, while migration changes require explicit approval after a fresh backup.
- [x] Keep the app loopback-bound in `/home/ci2p/.local/share/ekdbot/open-webui` with persistent data and one public origin, `bot.ekddigital.com`.
- [x] Leave the legacy Go/SvelteKit deployment and `ekdbot.ekddigital.com` unchanged.
