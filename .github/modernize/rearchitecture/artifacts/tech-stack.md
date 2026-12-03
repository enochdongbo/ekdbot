# Existing Technology Stack

## Languages and runtimes

- Go module targets Go `1.27.0`; README requires Go 1.27 or newer.
- Browser source is TypeScript and Svelte 5; Node.js/npm runtime versions are
  not pinned in `package.json`.
- Spark worker is Python 3 and imports NumPy, PyTorch, and Transformers. No
  Python requirements or project manifest was found in the repository paths
  inspected, so package versions are not pinned here.
- PostgreSQL is the persistence engine; README requires PostgreSQL 14 or newer.

## Go dependencies

Declared in `go.mod`:

| Dependency | Version | Role |
|---|---:|---|
| `github.com/jackc/pgx/v5` | `v5.13.0` | PostgreSQL driver and connection pool |
| `github.com/joho/godotenv` | `v1.5.1` | Optional local `.env` loading |
| `github.com/jackc/pgpassfile` | `v1.0.0` | Indirect PostgreSQL credential support |
| `github.com/jackc/pgservicefile` | `v0.0.0-20240606120523-5a60cdf6a761` | Indirect PostgreSQL service configuration |
| `github.com/jackc/puddle/v2` | `v2.2.3` | Indirect pool support |
| `golang.org/x/sync` | `v0.22.0` | Indirect synchronization support |
| `golang.org/x/text` | `v0.41.0` | Indirect Unicode/text support |

No ORM is present; PostgreSQL statements are written directly in store code and
versioned SQL migrations.

## Browser dependencies

`apps/web/package.json` declares the following development dependencies. The
root npm lockfile is version 3 and records resolved transitive packages.

| Dependency | Declared version |
|---|---:|
| `@sveltejs/adapter-static` | `^4.0.1` |
| `@sveltejs/kit` | `^3.2.0` |
| `@sveltejs/vite-plugin-svelte` | `^7.3.1` |
| `@tailwindcss/vite` | `^4.1.13` |
| `svelte` | `^5.57.3` |
| `svelte-check` | `^4.7.8` |
| `tailwindcss` | `^4.1.13` |
| `typescript` | `^6.0.3` |
| `vite` | `^8.3.8` |

SvelteKit builds a static SPA with Tailwind CSS 4. The Go service embeds and
serves the generated assets. The Vite development server proxies `/v1` to the
local Go API.

## Python worker dependencies

`workers/spark/voice_worker.py` imports `numpy`, `torch`, and
`transformers`. Whisper is loaded from a local model directory and inference
requires CUDA; the worker explicitly rejects CPU fallback. The repository has
no pinned Python dependency manifest, so exact versions and a supported Python
minor version are not established by source configuration.

## Runtime configuration and deployment

- Environment settings and protected-file secret alternatives are validated
  in `internal/config/config.go`; remote PostgreSQL connections require TLS.
- `vercel.json` uses the Go framework runtime and runs `npm ci --include=dev`
  followed by `npm run build:vercel`.
- Worker processes are deployed/run separately from the API and use role-
  specific bearer credentials.
- The repository requires Node.js/npm compatible with the lockfile but does
  not pin a Node.js engine.

No dependency end-of-life or vulnerability scan was performed as part of this
architecture refresh; this document records the declared stack only.
