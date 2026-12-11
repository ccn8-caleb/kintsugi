# Next steps (working list)

Things that can be done by hand, in roughly this order. Kept up to date at the end of each work session.

## Verify what's built

CI passes on GitHub (last checked on the 0.7.1 release, 2026-12-11).

- [ ] **Update the portal container to 0.7.1.** The one running on this machine was built on 2026-11-24, before 0.7.0: its database is at migration `017`, and `018` (pipeline records) is waiting. In `portal/`: `docker compose --profile container up -d --build portal`; it applies the migration on start. Then sign in and check *Pipelines* and *Configs & Secrets* (OpenBao is running again from dev-tools since 2026-12-11).
- [ ] **Before exposing the portal through Traefik** (`kintsugi.concatn8.net`, `--profile container`): sign in as your own admin and **disable `admin@kintsugi.local`** on *Users & Access* (its password and authenticator secret are public in `portal/internal/config/config.go`). The container is already out of dev mode with secrets in the gitignored `portal/.env.container` (created 2026-11-23). Then start Traefik (`~/docker-hosts/traefik`), add DNS for `kintsugi.` and `grafana.concatn8.net` if not covered by a wildcard, and set `GRAFANA_ROOT_URL=https://grafana.concatn8.net` + `GRAFANA_COOKIE_SECURE=true` in the dev-tools `monitoring/.env`.
- [ ] **Install the VSCode extension 0.2.0** (`tools/vscode-bridge/README.md`): `npm run package` there, then `code --install-extension kintsugi-bridge-0.2.0.vsix` in a terminal of your **Remote-SSH** window. Its review screen and the single-undo write have no automated tests: try it once the Use page has the *Open in VSCode* button.
- [ ] **Set up the summary cards:** on the Overview, **⚙ Customize** → pick cards, and (as admin) enter the hosting cost: average power draw of all your hosts in watts (a smart plug or UPS readout is easiest), electricity price per kWh, currency, and fixed monthly costs (internet, hardware financing, colo).
- [ ] **Try the resource cards:** add *Container CPU/memory/network/disk I/O*, *Host storage/memory/load*. Container cards say "Collecting…" for ~15 s after a restart. If your hosts have more than one disk worth watching, set `METRICS_DISK_PATHS` (see `portal/.env.example`). Check the thresholds suit you (storage 80/90%, memory 85/95%, load 1/2 per CPU; constants in `portal/internal/server/dashboard_resources.go`).
- [ ] **Click through the UI in a browser.** Playwright now opens every page (`npm --prefix portal/ui run test:e2e`, needs the `kintsugi_e2e` database) and the main flows are browser-tested, but a human look is still worth it. Look at:
  - Login: password + code, wrong code, the SSO error message (open `/login?sso_error=not_linked`)
  - *Users & Access*: invite (link modal + copy), change role, disable/enable, reset sign-in, delete, revoke; the confirmation code prompt
  - Invite page: QR code, manual key, finishing setup signs you in
  - *Audits & Policy*: latest scans table with warnings (expand), findings filter (Issues/All/Passing), "Load older entries"
  - *Platform Containers*: CPU/memory columns (values after ~15 s), the **Details** modal (resources, container facts, labels; updates while open), Grafana links, health/exit pills, the error banner (stop Docker or set `DOCKER_HOST=unix:///nope`), auto-refresh
  - *Sample data* badges on Overview, Clusters, Configs & Secrets, Template Catalog
  - Command drawer: Logs/Stats/Inspect switching on a container, Copy, Run in VSCode
  - Theme toggle, mobile layout (narrow window: menu button, bottom dock)
- [ ] **Verify SSO with Authentik:** set it up following `docs/authentication.md` (check the **Signing Key** setting), then work through `docs/sso-verification.md` and record the results there. Microsoft 365 was verified on 2026-12-11.
- [ ] **Monitoring stack** (the private `dev-tools` repository's `monitoring/`, running on this machine since 2026-11-23): sign in at `http://localhost:3300` as `admin`; the password is in its `.env` (gitignored, generated). Look at the *Kintsugi → Docker containers* and *Docker host* dashboards. Then:
  - **Grafana sign-in through Authentik:** follow dev-tools' `monitoring/README.md` → *Sign in with Authentik* (not tested yet; the group claim mapping is the part most likely to need adjusting).
  - Decide how Grafana should be reached (loopback only today; `GRAFANA_BIND=0.0.0.0` or your reverse proxy), and set `GRAFANA_ROOT_URL` to match.
  - Add `/home` to Kintsugi's `METRICS_DISK_PATHS` (it is a separate disk; Grafana shows it, the portal's storage card only watches `/`).
- [ ] **`npm --prefix portal/ui audit fix`**: a moderate Astro advisory, for features this site doesn't use. Rebuild and click through afterwards.

## Decisions waiting on you

- [ ] **Cloud hosting:** accept or change decision record `docs/decisions/001-host-the-portal-on-gcp-cloud-run-with-postgres-on-a-free-vm.md` (Draft), then answer the open questions in `docs/design/cloud-hosting-security.md` §7 (region, VM egress, emergency audit notes). The demo no longer depends on it (decision 002).
- [ ] **Scanner: a taggable resource with no tags argument** is still reported as drift ("resource sets no tags; add them if this resource type supports tags…"), though `tagtypes.txt` now knows the type takes tags. It should fail the rule like any other missing tag (found building the demo's findings example, 2026-12-10).
- [ ] **Several secret stores:** decided in decision 004 (2026-12-10). Build in the order of `docs/design/secrets-inventory.md` §5.7, starting with locations. Certificate expiry tracking (§5.8) is part of the same plan.
- [ ] **Release workflow waits for a click:** the Prepare release workflow's version-bump commit is pushed by `github-actions[bot]`, so CI on it waits for **Approve and run** (first seen on 0.7.1). Decide whether to fix it in the workflow (a later pull request) or keep approving by hand.
- [ ] **Docker access outside local development:** put a read-only socket proxy in front of Docker (see `portal/README.md`, *Containers*).
- [ ] **Template builder:** review `docs/design/template-builder.md`, especially §4 (merge rules) and §6 (repo write security).
- [ ] **Review the starter blocks** in `portal/internal/templates/starter/` (one YAML file per block). In particular: the AWS provider version constraint (`~> 6.0`), the default region (`ap-northeast-1`), resource requests in `k8s-deployment`, and whether the `gha-kintsugi-audit-job` fits your CI. `go test ./internal/templates/` renders them all.

- [ ] **Try the template builder:** *Templates* → **+ New template**, drag blocks from the palette onto *Drop a block here*, bind parameters in the inspector, save, submit, publish (as admin), then **Use**. Also try **+ New block**. Screenshots from the browser tests are in `portal/ui/test-results/screens/` after `npm --prefix portal/ui run test:e2e`.
- [ ] **One-time setup for browser tests locally:** `docker exec kintsugi-postgres createdb -U kintsugi kintsugi_e2e` (already done on this machine) and `npx --prefix portal/ui playwright install chromium`.

## Builder polish (noticed in screenshots, not done)

- The parameter table in the block editor is still tight at half width (it scrolls sideways).
- Composer: blocks can only be reordered with ↑/↓ (no drag-to-reorder within a file yet); no undo.
- Resource metrics are point-in-time only: no history or sparklines yet (would need a small samples table with retention).
- Template builder pages load ~4 MB of editor JavaScript (≈1 MB gzipped, cached for a year after the first visit).

## Backlog (not started)

- **Grafana follow-ups:** a Prometheus `/metrics` endpoint on the portal (container samples, scans, sign-ins); scrape app metrics (Authentik, Gitea, Navidrome, Jellyfin; table in dev-tools' `monitoring/README.md`) and add dashboards; container logs with Loki + Alloy; alerting (disk > 90%, unhealthy containers, OOM kills); the Clusters page links to a `k8s-cluster` dashboard that doesn't exist yet.
- Typed status constants in Go (finding statuses, alignment states, roles).
- Kubernetes label check: also check pod template labels of workloads (`spec.template.metadata.labels`).
- Real fleet alignment: a cluster integration (e.g. read Flux `Kustomization` status with `kubectl`) that uploads snapshots via `/api/v1/cli/report`.
- Policy rules editor in the portal (rules are only editable in the database today).

## Cloud hosting progress

See `docs/design/cloud-hosting-security.md` §6. Waiting on decision record 001. Phase 1 is worth doing anyway, cloud or not: it fixes the unencrypted TOTP secrets and the in-memory rate limits.

| Phase | Status |
|---|---|
| 1. Portal changes: TOTP secrets encrypted at rest; `migrate` / `maintenance` subcommands; `MIGRATE_DATABASE_URL`, `DB_MIGRATE_ON_START`, `DB_MAX_CONNS`; rate limiters in Postgres; Docker and host features off when not configured | not started |
| 2. Database roles: bootstrap SQL, `pg_hba.conf`, grants migration, append-only `audit_logs`, tests for the grants | not started |
| 3. Infrastructure: Terraform for GCP (VPC, firewall, e2-micro Postgres, Secret Manager, Cloud Run service and jobs, Scheduler, backups, budget alert) | not started |
| 4. Jobs: `jobs` table, `worker` subcommand, `/api/v1/jobs/{id}` | not started |

## Delivery data and public demo progress

See `docs/design/delivery-data-and-public-demo.md` §7. The demo is a static site with synthetic data and public infra-nexus scans (decision 002, 2026-12-10).

| Phase | Status |
|---|---|
| 1. Pipelines: `bh run` report upload, `pipeline_records`, *Pipelines* page | done (import from public repositories comes with the demo build) |
| 2. Demo: recorded API responses, demo layer in the UI, scanner fixes for infra-nexus, Pages workflow | **done**: live at https://kintsugi-demo.concatn8.com since 0.7.0 (2026-12-10), redeployed by each release |
| 3. Clusters from Flux (`kintsugi-audit fleet`), sample data removed | not started |
| 4. infra-nexus module catalog and pin drift | not started |
| 5. Template engine and policy check in the browser (WebAssembly) | not started |
| 6. Delivery metrics from bh deploy records | not started (waits for bh) |
| 7. Template blocks generated from infra-nexus modules | not started |

**Demo go-live** (done 2026-12-10):

- [x] *Settings → Pages*: source **GitHub Actions**, custom domain `kintsugi-demo.concatn8.com`.
- [x] DNS for `kintsugi-demo`, proxied by Cloudflare. Cloudflare redirects `http://` to `https://` (checked 2026-12-11).
- [x] `master` allowed in *Settings → Environments → github-pages*.
- [x] Kintsugi 0.7.0 released; `deploy-demo` published the demo.
- [ ] **Check Cloudflare's SSL/TLS mode for the zone is *Full*,** so the hop from Cloudflare to GitHub Pages is HTTPS too. GitHub's own *Enforce HTTPS* is off: behind Cloudflare's proxy, GitHub can't issue its certificate. **[guess]** Not checked: the mode is only visible in Cloudflare.

**After the demo is live:** the demo scans infra-nexus at a pinned commit, `INFRA_NEXUS_REF` in `.github/workflows/ci.yml` (9b58d59, the merge of infra-nexus#29), so its banner names a commit, not a version. No infra-nexus release contains that commit yet, and its `development` has since moved to the module layout (infra-nexus#30–#37, merged; no release yet on 2026-12-11), which the scanner hasn't been run against. Once infra-nexus releases the split, move the pin to the release tag in its own pull request: run the scanner against the new layout, fix what it misses, and re-record the demo.

**Releases** (decision 003, 2026-12-10): 0.7.0 (2026-12-10, the demo) and 0.7.1 (2026-12-11, Microsoft 365 SSO verified, platform services moved out). The `no changelog`, `minor` and `maintenance` labels exist. Not done yet: show the version in the portal and the demo.

## Template builder progress

See `docs/design/template-builder.md` §10 for the phases.

| Phase | Status |
|---|---|
| 1. Engine (render + merge, CRUD, review workflow, preview API) | **done**: `portal/internal/templates` (engine + 15 starter blocks), migration `008`, `/api/v1/template-blocks`, `/api/v1/templates`, `/api/v1/templates/preview` |
| 2. Builder UI | **done**: library + review queue, use page, block editor, composer (drag and drop); 17 Playwright browser tests, also run in CI |
| 3. Repo write via VSCode extension | **backend done**: generations (migration `011`, permanent records, contents expire after 24 h, *Generate again*), one-time extension token, `.zip` download, audit entries. **Extension done** (`tools/vscode-bridge` 0.2.0: `apply` link, review with diffs, one undoable edit, report back). Next: the Use page buttons (*Open in VSCode*, *Download .zip*, recent generations with *Generate again*) |
| 4. Extensions (Dockerfile, existing files, schema validation) | not started |
