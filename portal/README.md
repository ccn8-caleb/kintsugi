# Kintsugi Portal

The operator portal: a Go server that serves a JSON API and the Astro UI (embedded in the binary), backed by PostgreSQL.

## Run it locally

Requirements: Docker (with Compose), Go 1.26+, Node 22+.

```sh
cp .env.example .env    # once: set POSTGRES_PASSWORD (see below)
npm run dev
```

Compose takes the local database's password from `portal/.env` (gitignored), never from `docker-compose.yml`. `npm run dev` and the browser tests read it from there too (dev mode builds its default `DATABASE_URL` from `POSTGRES_PASSWORD`), so it is set in one place. Generate one with `openssl rand -hex 24`. The password is fixed when the database volume is first created (see the note in `.env.example` to change it later).

This starts Postgres (`docker compose`), builds the UI, and runs the server in **dev mode** at <http://localhost:9500>. Sign in as `admin@kintsugi.local`, password `kintsugi-dev`, code `000000`. The steps are also separate scripts in [`package.json`](./package.json) (no dependencies to install):

| Script | Does |
| --- | --- |
| `npm run db` | `docker compose up -d --wait postgres` |
| `npm run ui:build` | installs the UI's packages if needed, then builds `ui/dist` (the server embeds it) |
| `npm run server:dev` | `KINTSUGI_DEV_MODE=true DEV_BYPASS_2FA=true go run ./cmd/server` |

For UI work with hot reload, keep the server running and start `npm --prefix ui run dev` (port 4321, proxies `/api` to the server).

**Dev mode** fills in well-known local defaults for every secret and makes cookies work over plain HTTP. `DEV_BYPASS_2FA` accepts `000000` as an authenticator code. Both are **localhost only**:

- In dev mode the server listens on 127.0.0.1 and ::1 only and refuses a non-loopback `LISTEN_ADDR`, so the LAN and your tailnet can't reach it. Port forwarding to localhost (VSCode, `ssh -L`) still works.
- The `000000` code is only accepted on connections from loopback, so it doesn't apply through a proxy container either.

Without dev mode, the server listens on every interface (or `LISTEN_ADDR`) and refuses to start until the required settings are provided.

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

KINTSUGI_TEST_DATABASE_URL="postgres://kintsugi:$(sed -n 's/^POSTGRES_PASSWORD=//p' .env)@localhost:5432/kintsugi_test?sslmode=disable" \
  go test ./...

npm --prefix ui test         # front-end unit tests (Vitest)
npm --prefix ui run build    # also type-checks the UI (astro check)

# Browser tests (Playwright): build the UI, start the real portal on :9594 in dev
# mode against its own database, and click through every page and the
# template builder flows. One-time setup:
#   docker exec kintsugi-postgres createdb -U kintsugi kintsugi_e2e
#   npx --prefix ui playwright install chromium
npm --prefix ui run test:e2e
```

In CI (`CI` set), the browser tests also log every request the portal receives (`LOG_REQUESTS=true`), with the portal's output in `ui/e2e-logs/server.log`. When a test fails, the e2e job prints the end of that log and uploads the file with the Playwright results. A request with a "request started" line and no "request finished" line got stuck in the portal; one with neither never reached it. Run `CI=1 npm --prefix ui run test:e2e` to get the same log locally.

A new API route goes into the table in `internal/server/routes.go` with an access rule (public, session, viewer, operator, admin or CLI) and a demo mode. The router applies the access rule. Tests call every route as each caller it must turn away. `internal/server/testdata/routes.txt` lists every route's access rule and demo mode, so a change to who may call what shows in the diff. After a deliberate change, rewrite it with `go test ./internal/server -run TestRouteTableSnapshot -update-routes`. A new public route must also be added to `publicRoutes` in `routes_test.go`.

Without `KINTSUGI_TEST_DATABASE_URL`, the database-backed tests are skipped. The tests refuse to run against a database whose name doesn't contain `test`. The OIDC tests run against an in-process mock identity provider.

## Layout

| Path | Contents |
|---|---|
| `cmd/server` | Entry point: loads config, connects to the database, starts the server |
| `cmd/kintsugi-audit` | CLI that runs the policy scan and uploads results to the portal; `upload-bh-report` uploads `bh run` reports |
| `cmd/kintsugi-demo` | Builds the public demo's recorded API responses, and checks a built demo site (see *Public demo build*) |
| `internal/pipeline` | Parses and checks `bh run` reports (schema 1) |
| `internal/github` | Reads repositories, branches, pull requests and Actions runs from GitHub's REST API (sources file, client, sync); `githubtest` is a fake GitHub for tests |
| `internal/demo` | The demo's synthetic organisation (seeded through the API), its findings example repository, seeded containers and host metrics, the recorder and the site check |
| `internal/config` | All settings, read once at startup (`config.go`, `oidc.go`) |
| `internal/server` | HTTP server (`server.go`), middleware, handlers by area, OIDC, admin, invitations |
| `internal/server/routes.go` | Every API route in one table: pattern, who may call it, handler, and what the public demo does with it |
| `internal/server/sources.go` | Interfaces the server reads containers and host metrics through (Docker and `/proc` in a real install, seeded data in the demo) |
| `internal/server/demo.go` | **Placeholder data** shown with a *Sample data* badge in the UI |
| `internal/db` | PostgreSQL access; `migrations/` are applied automatically at startup |
| `internal/auth` | TOTP and token helpers |
| `internal/audit` | Policy scan (Docker labels, Kubernetes labels, Terraform tags) |
| `internal/docker` | Reads containers labelled `kintsugi.watch=true` from the Docker socket |
| `ui/src/pages` | One Astro page per route; `layouts/ControlTowerLayout.astro` is the shared frame |
| `ui/src/scripts` | Per-page behaviour (`<page>.ts`) |
| `ui/src/lib` | Shared front-end code: `api` (data), `shell` (page frame), `drawer`, `modal`, `html` (escaping), `status`, `sso`, `theme`, `vscode`; template builder: `catalog` (API client), `editor` (Monaco), `frames` and `frame-editor` (a file's text and the frames of its blocks), `undo`, `params` (forms and schema editor), `preview`; public demo: `demo` (installs it in the page), `demo-api` (answers the API from the recordings) |
| `ui/e2e` | Playwright browser tests |
| `internal/templates` | Template engine (render + merge) and the starter blocks (`starter/`) |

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

The image is a distroless, non-root static binary listening on port 9500.

`docker compose --profile container up -d --build` runs it against the local Postgres, **not** in dev mode (no well-known credentials, no 2FA bypass, HTTPS-only cookies):

1. `cp .env.container.example .env.container` and fill it in (`.env.container` is gitignored; only the container reads it, not `npm run dev`). If `ADMIN_EMAIL` is an existing admin, no account is created.
2. Give it the Docker socket's group, or it can't read containers ("permission denied on the Docker socket"): `echo "DOCKER_SOCKET_GID=$(stat -c %g /var/run/docker.sock)" >> .env`. Compose reads `portal/.env` (gitignored) for this and for `POSTGRES_PASSWORD`, which also goes into the container's `DATABASE_URL`; the server doesn't read that file.
3. It joins the external `proxy` network and carries Traefik labels for `https://kintsugi.concatn8.net`; port 9500 is published on 127.0.0.1 only.

It shares the `kintsugi_portal` database with `npm run dev`, which uses the same port, so run one or the other. `npm run dev` stays in dev mode, but only on localhost (see *Run it locally*).

## Audits

Policy rules live in the repository, one file per rule: [`.kintsugi/policies/<id>.yaml`](../.kintsugi/policies) (format and JSON Schema: [`policy-studio.md`](../docs/design/policy-studio.md), `schema.json`). The portal's **Run Audit Scan** reads them from its checkout (`KINTSUGI_REPO_ROOT`), and the `kintsugi-audit` CLI from the checkout it runs in, so both evaluate exactly the same rules. A rule requires keys (labels or tags), optionally with allowed values (`oneOf`, `pattern`), and can be narrowed with `match` (kinds/resource types, names, namespaces or Compose projects) and `exclude` (the same fields: resources matching every filled one are skipped). A file that fails to load is skipped and listed as a warning; `go test ./internal/audit` fails if the repository's own rules don't load.

| Scope | Checks | How |
|---|---|---|
| `k8s_label` | `metadata.labels` of every Kubernetes object under `gitops/` (the CLI's `-k8s-dir`) | YAML is parsed per object. Labels a `kustomization.yaml` sets (`labels`, `commonLabels`) count for the files it includes, also through overlays: when a file is built several ways, a label counts only if every way sets it. Skipped: kustomization and patch files, templated (Helm) files, tool configs that aren't cluster objects (kind), and generated files whose first comments say `DO NOT EDIT` (listed as warnings) |
| `terraform_tag` | `tags` (`labels` for Google) of every resource under `infra/` or `terraform/` (the CLI's `-terraform-dirs`) | HCL is parsed; tags may be literal, `local.*`, `merge(...)` or provider `default_tags`. Resource types that take no tags are skipped, from a list generated from the providers' schemas (`internal/audit/tagtypes.txt`; regenerate with `go run ./internal/audit/gentaggable`, which needs `terraform`, when a provider releases). Tags from variables or other functions can't be checked statically and are reported as drift, as are resources of types the list doesn't know that set no tags |
| `docker_label` | labels of local containers that carry any `kintsugi.*` label or belong to `AUDIT_COMPOSE_PROJECTS` | Docker Engine API |

A rule's **severity** decides the result for a failing resource (a missing key, or a value that isn't allowed): `block` → **violation** (the scan exits 1), `warn`/`info` → **drift**. A Terraform tag value that comes from a variable can't be checked against allowed values and is reported as drift. Checks that can't run (unreadable files, Docker unreachable) are listed as **warnings** on the scan rather than silently skipped.

Each scan is stored as a **run**. The *current* findings are those of the latest run per source (`portal-scan`, `go-cli`) and environment, so fixed or deleted resources disappear on the next scan. Old runs are pruned after `AUDIT_RETENTION_DAYS`.

### Audit CLI

```sh
go run ./cmd/kintsugi-audit -env development            # scan, print problems, upload to the portal
go run ./cmd/kintsugi-audit -json                       # print the full report
go run ./cmd/kintsugi-audit -no-docker                  # skip container checks (e.g. in CI)
# -repo <path>  -policies <dir>  -portal <url>  -token <CLI_API_TOKEN>   (or KINTSUGI_PORTAL_URL / KINTSUGI_CLI_TOKEN)

# another repository's layout: Terraform in testenv/, manifests in deploy/
go run ./cmd/kintsugi-audit -repo ../../other -terraform-dirs testenv -k8s-dir deploy
```

`-k8s-dir` (default `gitops`) and `-terraform-dirs` (comma-separated, default `infra,terraform`) say where to look, relative to the repository root; `.` scans the whole repository. A default directory that doesn't exist is skipped, but one you name must exist, so a typo can't produce a scan that checks nothing and passes. Paths outside the repository are refused.

The CLI reads rules from `<repo>/.kintsugi/policies` (override with `-policies`); it needs the portal only to upload the report. Exit codes: `0` no violations, `1` violations found (use it to gate CI), `2` could not run or upload.

## Pipelines

The **Pipelines** page shows the JSON reports that [build-helpers](https://github.com/ccn8-caleb/build-helpers)' `bh run --report FILE` writes (schema 1, bh v0.1.18 or later): each pipeline run with its steps, outcomes and tool summaries (`--each` runs grouped by directory), and per step the median and 90th-percentile duration and failure rate over the last 30 runs. Records of one CI run are grouped by platform and pipeline number; local runs by bh's `run_id`.

Upload a report with the CLI token:

```sh
go run ./cmd/kintsugi-audit upload-bh-report -repository OWNER/REPO bh-report.json
# the file defaults to $BH_REPORT, the repository to GITHUB_REPOSITORY or CI_PROJECT_PATH
# -portal <url>  -token <CLI_API_TOKEN>   (or KINTSUGI_PORTAL_URL / KINTSUGI_CLI_TOKEN)
```

In CI, upload in a last step that always runs (`if: always()` on GitHub, `when: always` on GitLab), so failed runs arrive too. Uploading the same report again is harmless: records already stored (same repository, run, directory, step and start) are counted as skipped. The portal refuses reports with an unknown schema, more than 5000 records or fields it can't trust (for example a CI link that isn't http(s)); the error says which. Each upload is written to the audit log, and records older than `PIPELINE_RETENTION_DAYS` are deleted.

### From GitHub Actions artifacts

With [GitHub sync](#github-repositories) on, the portal also imports reports from the synced repositories' Actions runs, with no upload step and no portal token in CI. Save the report as an artifact named `bh-report`, or `bh-report-<job>` when several jobs write one each, in a last step that always runs:

```yaml
    env:
      BH_REPORT: ${{ github.workspace }}/bh-report.json
    steps:
      # ...
      - run: bh run --name "go test" -- go test ./...
      - name: Save the bh report
        if: always()
        uses: actions/upload-artifact@v7
        with:
          name: bh-report-${{ github.job }}
          path: ${{ env.BH_REPORT }}
          retention-days: 7
          if-no-files-found: ignore
```

Each sync looks at the artifacts of finished runs it hasn't looked at since they last changed (at most 20 runs a sync, newest first), so a re-run's new report arrives too. Because anyone can open a pull request on a public repository and make its workflow upload anything, runs from forks are skipped, and an artifact is imported only if it's at most 1 MiB compressed and holds exactly one `.json` file of at most 2 MiB that passes the same checks as an upload. The download follows GitHub's redirect to its storage without the token. A report that fails a check is logged and skipped; it doesn't fail the sync. Imports are written to the audit log as `pipeline.report_received` by `github-sync`, and on the *Repositories* page a run with an imported report links to its steps.

## GitHub repositories

The portal keeps a dated copy of its GitHub repositories' branches, pull requests and Actions runs ([decision 006](../docs/decisions/006-kintsugi-reads-repositories-pull-requests-and-ci-runs-from-github.md), [design](../docs/design/github-repositories.md)). It only reads from GitHub: no file contents, diffs, pull request bodies or comments, and nothing is written back.

Turn it on with a sources file (`GITHUB_SOURCES_FILE`) and a token per source:

```json
{
  "sources": [
    { "name": "public", "token_env": "GITHUB_TOKEN_PUBLIC", "repositories": ["OWNER/REPO", "OWNER/OTHER"] },
    { "name": "mine", "token_env": "GITHUB_TOKEN_MINE", "all_accessible": true, "exclude": ["OWNER/SCRATCH"] }
  ]
}
```

A source lists its repositories, or takes every repository its token can read (`all_accessible`, archived ones skipped). The file is checked at startup: an unknown field, a source with both or neither, a repeated name, or a `token_env` that isn't `GITHUB_TOKEN_*` or isn't set stops the portal with an error naming the source. A repository two sources cover is read with the first one's token.

Use fine-grained personal access tokens, read-only. For public repositories, one with *Repository access: Public repositories* and no permissions is enough, and it can't read anything private. A private repository needs *Metadata*, *Contents*, *Pull requests*, *Actions* and *Commit statuses* (read) on that repository.

Each sync reads, per repository: the repository and its latest release and tag; branches, with how far each is ahead of and behind the default branch; how many commits `development` has that `master` doesn't; pull requests updated since the last sync plus every open one, with their review state; and the Actions runs (with jobs) and commit statuses on open pull requests and on the default, `development` and `master` heads. Repeated requests are conditional (`If-None-Match`), which GitHub doesn't count against the 5,000-an-hour limit, and a sync stops early with fewer than 200 requests left. A failed step keeps what the earlier steps read and shows the error on the repository.

Syncs run every `GITHUB_SYNC_INTERVAL` minutes (a minute after start first). An admin can change the interval under **Settings → GitHub**: a slider from off to once a day that shows, for each source, the requests an hour it would use against the token's limit (the average of each repository's last 10 syncs, counting only what GitHub counts: 304s are free). It warns past half the limit, since a GitHub account's tokens and tools share it, and the portal refuses an interval that would leave fewer than 200 requests an hour for syncs people ask for (`PUT /api/v1/settings/github-sync`, admin, audited as `settings.github_sync_interval`; `{"intervalMinutes": null}` returns to the default).

The **Repositories** page shows one card per repository, the ones needing attention first (failing checks or a failed sync, then open pull requests, then commits waiting to be released): its open pull requests with review and CI state, branches without a pull request and how far behind the default branch they are, and the last sync. A CI pill opens that commit's Actions runs and jobs. Operators can sync from the page. The *Open pull requests* summary card can be added to the Overview.

Syncs also run on request:

```sh
curl -X POST -H "Authorization: Bearer $KINTSUGI_TOKEN" -d '{"repositories": ["OWNER/REPO"]}' \
  https://kintsugi.example/api/v1/github/sync
```

| Endpoint | Who | What |
|---|---|---|
| `POST /api/v1/github/sync` | operator | Syncs the named repositories (all when the body is empty) and answers with each one's result, or `202` after 60 s while it carries on. A repository no source covers is a `400`. Written to the audit log (`github.sync_requested`). |
| `GET /api/v1/github/repositories` | viewer | The synced repositories: source, release state, open and failing pull requests, branches without a pull request (up to 20), default branch CI, last sync and its error |
| `GET /api/v1/github/repositories/{owner}/{repo}` | viewer | One repository: branches, open and the latest 50 closed pull requests, the latest 50 runs, the last 10 syncs |
| `GET /api/v1/github/pull-requests` | viewer | Pull requests across repositories, most recently updated first. Query: `state` (open, closed, merged), `since` (RFC 3339), `repository`, `limit` (≤ 500) |

Pull request titles and branch names come from anyone who can open a pull request on a public repository: show them as text. Data older than `GITHUB_RETENTION_DAYS` is deleted, open pull requests excepted.

## Containers

The portal reads containers from the Docker Engine API (`DOCKER_HOST`: a unix socket or plain `tcp://`; results are cached for 3 seconds). Containers labelled `kintsugi.watch=true` appear on **Platform Containers** with their health check result and exit code; the page explains when Docker can't be reached.

Every 15 seconds the portal samples CPU, memory (without page cache, like `docker stats`), network and block I/O of each running watched container (at most 4 requests at once). The **Resources** column shows the latest sample; CPU and rates appear from the second sample on (100% CPU = one core).

Read access to the Docker socket is effectively root on that host. When the portal runs in a container, give it the socket's group (see `docker-compose.yml`), and for anything beyond local development put a read-only socket proxy in front and point `DOCKER_HOST` at it. The proxy must allow `GET` on `/containers/json`, `/containers/{id}/stats`, `/info` and `/system/df` (for example, Tecnativa's docker-socket-proxy with `CONTAINERS=1 INFO=1 SYSTEM=1`).

## Public demo build

The public demo (`kintsugi-demo.concatn8.com`, [design](../docs/design/delivery-data-and-public-demo.md) §5) is the normal UI with recorded API responses and no server. To build and try it locally:

```sh
git clone https://github.com/ccn8-caleb/infra-nexus ../../infra-nexus   # the public scan
npm --prefix ui run build:demo                                          # the UI with the demo layer, into ui/dist-demo
DEMO_BUILD_DATABASE_URL="postgres://kintsugi:$(sed -n 's/^POSTGRES_PASSWORD=//p' .env)@localhost:5432/postgres?sslmode=disable" \
  go run ./cmd/kintsugi-demo -infra-nexus ../../infra-nexus -out ui/dist-demo/demo-api
go run ./cmd/kintsugi-demo -check ui/dist-demo                          # nothing real-looking
npm --prefix ui run test:e2e-demo                                       # browser tests; serves ui/dist-demo on :9595
```

`node ui/e2e-demo/serve.mjs ui/dist-demo 9595` serves it on its own, the way GitHub Pages does.

### Recording (`cmd/kintsugi-demo`)

1. **Creates its own database.** It creates `kintsugi_demo_build_<random>` on the server in `DEMO_BUILD_DATABASE_URL`, runs the migrations and drops the database at the end. It refuses to go on if that database already holds tables, so it can't record a real one. `DEMO_BUILD_DATABASE_URL` only needs to be a server it may create databases on; it's a build setting, not a portal one, so it isn't in `.env.example`.
2. **Starts the real server in process**, with seeded containers, stats, host metrics and secret-store metadata (`internal/demo/sources.go`; `server.UseSources`). Grafana and SSO are left unset.
3. **Seeds an invented shop through the API** (`internal/demo/seed.go`), signed in as its admin, operator and viewer: environments, hosting cost, an invitation, a disabled user, an access token, policy scans, 60 pipeline runs, four GitHub repositories (saved as a sync would save them), templates at each review stage, a policy change in review. The audit log is what those calls write; afterwards its timestamps are spread over three weeks. People are at `example.com`, `example.net` and `example.org`.
4. **Scans with the real scanner:** the findings example (`internal/demo/example.go`, written to a temporary directory with this repository's `.kintsugi/policies`), which has one of each kind of finding on purpose, and the infra-nexus checkout.
5. **Records every GET route whose demo mode is `record`** (`internal/server/routes.go`) as each role, with the query strings and IDs the pages request. It writes `<out>/<role>/index.json`, which maps each request to a file, and `<out>/manifest.json` with the build date, Kintsugi's `VERSION`, the infra-nexus commit, and every route's demo mode and access. Requests are keyed by `demo.Key`: the path, then the query parameters sorted. The build fails if a `record` route got no successful response for any role.
6. **Records what the demo computes from a recording:** each role's pool of every summary card (for *Customize* on the Overview), and in `<out>/computed.json` each template's preview with its example values and each policy rule's dry-run, as the pages first send them.

The build makes no outgoing connections. Anything but loopback is refused before a name is looked up, and an attempt fails the build, so a recording can't depend on, or reveal, where it was built.

### In the browser (`ui/src/lib/demo.ts`, `demo-api.ts`)

Built with `PUBLIC_KINTSUGI_DEMO=true`, every page loads the demo layer before its own scripts. It answers `/api/v1/*` from the recordings, as the role picked in the demo banner (admin at first). Template and block drafts with their review steps, dashboard cards and the container view are kept in the tab (`sessionStorage`), with matching audit log entries; *Undo my changes* forgets them. Users, tokens, settings, scans and policy changes answer *Not available in the demo*. A preview or dry-run with input the demo has no recording for says it runs on the server in a full install. The sign-in pages go to the Overview, and VSCode and Grafana links say what they'd do. A normal build doesn't contain the layer.

### Checks and publishing

The CI `demo` job does all of the above on every pull request: the build, `-check` (every email at an example domain, every IP address in a documentation or private range, every URL host on a short list, in the recordings and the HTML; the scripts are this repository's code and aren't searched), and the browser tests in `ui/e2e-demo/` (every page as every role with no request missing from the recordings, plus the kept, refused and computed requests). On master, `deploy-demo` publishes the site to GitHub Pages once the release is tagged. Running CI on master by hand (*Run workflow*) rebuilds it, so its dates are current again.

## Dashboard cards

Each user picks up to 12 summary cards on the Overview (**Customize**), their order, and how they're drawn:

| Style | What it shows |
| --- | --- |
| Quiet | Plain tiles, with colour only on the ones that need attention |
| Meters (default) | Quiet, plus a small bar on values with a limit: percentages, and items with how many are in trouble |
| Grouped | What needs attention as a list, then the figures by topic, in the order of the user's cards |

Clicking a card opens what's behind it in a pop-up, without leaving the page. A container card (CPU, memory, network, disk I/O) opens the container it names, with the same live details as on Platform Containers. The others list the items behind the number, such as failing findings, pipeline runs or open pull requests, or explain the figure if that's all there is.

**HUD** shows the cards full screen, for a wall display or a quick look from across the room. The cards grow to fill the screen, refresh every 15 seconds and still open their details. A bar lists what changed since the HUD opened, newest first: counts such as containers or policy violations when they change, and measurements such as CPU or storage only when they cross a warning threshold. If the portal stops answering, the cards stay and the header says since when. Escape or *Exit HUD* goes back.

The choice is saved to the account (`PUT /api/v1/me/dashboard` with `view`, `cards` or both). Besides portal data (containers, audits, users, templates, cost estimate), these cards report resource usage:

| Card | Source |
| --- | --- |
| Container CPU / memory / network / disk I/O | the 15-second container samples above; totals across watched containers plus the busiest one |
| Host capacity, Docker disk usage | Docker `/info` (cached 30 s) and `/system/df` (cached 2 min) |
| Host storage | `statfs` on each path in `METRICS_DISK_PATHS` (default `/`); warn at 80%, fail at 90% |
| Host memory | `MemAvailable` from `$HOST_PROC_PATH/meminfo`; warn at 85%, fail at 95% |
| Host load | 5-minute load average from `$HOST_PROC_PATH/loadavg`; warn above 1 per CPU, fail above 2 |

Inside a container, `/` is the disk holding Docker's data and `/proc` already shows host-wide memory and load. To watch other host disks, mount them read-only and list them (see `.env.example`); avoid mounting the host's whole root filesystem.
