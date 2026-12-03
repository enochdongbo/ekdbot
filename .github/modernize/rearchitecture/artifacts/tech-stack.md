# Existing technology stack

## EKDBot Go repository

- **Language/runtime:** Go; `go.mod` declares Go 1.27.0.
- **Application framework:** Go standard library `net/http`, `encoding/json`,
  `log/slog`, and `context`.
- **Database:** PostgreSQL accessed with `github.com/jackc/pgx/v5` v5.13.0 and
  its connection pool.
- **API specification:** OpenAPI 3.1.0.
- **Build/test tooling:** Go modules, `go test`, and `go vet`.
- **Persistence:** embedded, sequential SQL migrations; no ORM.
- **Authentication:** application-defined bearer-token middleware; identity is
  supplied by server configuration.
- **Runtime restrictions:** listener and database URL are restricted to
  loopback/same-host in the current pilot.
- **Dependencies:** `pgx/v5` v5.13.0; indirect `pgpassfile` v1.0.0,
  `pgservicefile` revision `5a60cdf6a761`, `puddle/v2` v2.2.3,
  `golang.org/x/sync` v0.22.0, and `golang.org/x/text` v0.41.0.

## Recovered historical web application (external reference)

- Next.js 16, React 19, TypeScript 6, Tailwind CSS 4.
- Eve 1.0.1 with the Eve React client and generated Next.js channel.
- Better Auth and `@vercel/oidc`; Vercel OAuth is configured as the social
  provider.
- Agent model identifier is `google/gemini-2.5-flash-lite`.
- A Vercel MCP connection is configured with automatic provisioning.
- This source is kept outside the Go repository as a private review copy. It
  is historical context, not part of the current Go build graph.
