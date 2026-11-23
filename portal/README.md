# Kintsugi Portal

The operator portal: a Go server that serves a JSON API and the Astro UI (embedded in the binary), backed by PostgreSQL.

## Run it locally

Requirements: Docker (with Compose), Go 1.26+, Node 22+.

```sh
./startup.sh
```

This starts Postgres (`docker compose`), builds the UI, and runs the server in **dev mode** at <http://localhost:9500>. Sign in as `admin@kintsugi.local`, password `kintsugi-dev`, code `000000`.

The same steps by hand:

```sh
docker compose up -d --wait postgres
npm --prefix ui ci && npm --prefix ui run build    # the server embeds ui/dist
KINTSUGI_DEV_MODE=true DEV_BYPASS_2FA=true go run ./cmd/server
```

For UI work with hot reload, keep the server running and start `npm --prefix ui run dev` (port 4321, proxies `/api` to the server).

**Dev mode** fills in well-known local defaults for every secret and makes cookies work over plain HTTP. `DEV_BYPASS_2FA` accepts `000000` as an authenticator code. Never enable either outside your machine. Without dev mode, the server refuses to start until the required settings are provided.

## Configuration

Everything is configured with environment variables, all documented in [`.env.example`](./.env.example). The server does not read `.env` files itself:

```sh
cp .env.example .env    # edit it
set -a; source .env; set +a
go run ./cmd/server
```

Sign-in, roles, and Authentik / Microsoft 365 setup: [`../docs/authentication.md`](../docs/authentication.md).

## Tests

```sh
# One-time: a separate database for integration tests (its schema is wiped on every run)
docker exec kintsugi-postgres createdb -U kintsugi kintsugi_test

KINTSUGI_TEST_DATABASE_URL='postgres://kintsugi:localdevpassword@localhost:5432/kintsugi_test?sslmode=disable' \
  go test ./...

npm --prefix ui run build    # also type-checks the UI (astro check)
```

Without `KINTSUGI_TEST_DATABASE_URL`, the database-backed tests are skipped. The tests refuse to run against a database whose name doesn't contain `test`. The OIDC tests run against an in-process mock identity provider.

## Layout

| Path | Contents |
|---|---|
| `cmd/server` | Entry point: loads config, connects to the database, starts the server |
| `cmd/kintsugi-audit` | CLI that runs the policy scan and uploads results to the portal |
| `internal/config` | All settings, read once at startup (`config.go`, `oidc.go`) |
| `internal/server` | HTTP routes (`server.go`), middleware, handlers by area, OIDC, admin, invitations |
| `internal/server/demo.go` | **Placeholder data** shown with a *Sample data* badge in the UI |
| `internal/db` | PostgreSQL access; `migrations/` are applied automatically at startup |
| `internal/auth` | TOTP and token helpers |
| `internal/audit` | Policy scan (Docker labels, Kubernetes labels, Terraform tags) |
| `internal/docker` | Reads containers labelled `kintsugi.watch=true` from the Docker socket |
| `ui/src/pages` | One Astro page per route; `layouts/ControlTowerLayout.astro` is the shared frame |
| `ui/src/scripts` | Per-page behaviour (`<page>.ts`) |
| `ui/src/lib` | Shared front-end code: `api` (data), `shell` (page frame), `drawer`, `modal`, `html` (escaping), `status`, `sso`, `theme`, `vscode` |

### Front-end conventions

- **Render HTML with `` html`…` `` and `setHtml()`** from `lib/html.ts`. Interpolated values are escaped automatically; never assign untrusted data to `innerHTML`.
- **Page scripts render their own content only.** The header, sidebar, command drawer and mobile dock are handled by `lib/shell.ts`.
- **Status colours come from `lib/status.ts`**, so the same state looks the same on every page.

### Database migrations

Add a new numbered file in `internal/db/migrations/` (e.g. `007_….sql`). Migrations run in filename order, once each, inside a transaction. Never edit a migration that has already been applied anywhere: add a new one.

## Container image

From the repository root:

```sh
docker build -f portal/Dockerfile -t kintsugi-portal .
```

The image is a distroless, non-root static binary listening on port 9500. `docker compose --profile container up` runs it against the local Postgres in dev mode.

## Audit CLI

```sh
go run ./cmd/kintsugi-audit -env development            # scan and upload to the portal
go run ./cmd/kintsugi-audit -json                       # also print the full report
# flags: -repo <path> -portal <url> -token <CLI_API_TOKEN>  (or KINTSUGI_PORTAL_URL / KINTSUGI_CLI_TOKEN)
```

The exit code is non-zero when the scan finds violations, so it can gate CI.
