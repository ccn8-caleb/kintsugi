# Next steps (working list)

Things that can be done by hand, in roughly this order. Kept up to date at the end of each work session.

## Verify what's built

- [ ] **Push `development` and watch the first CI run** (`.github/workflows/ci.yml`). Every job passed when replayed locally, but it has never run on GitHub, and `actionlint` was not run. Fix anything GitHub reports.
- [ ] **Restart the dev server** (`portal/startup.sh`). This applies migrations `007` and `008` to your dev database: old findings and fake cluster snapshots are removed, `template_snippets` becomes `template_blocks`, and the 15 starter blocks are loaded (both tested on a copy of your database). Then click **Run Audit Scan** on *Audits & Policy*.
- [ ] **Click through the UI in a browser.** Playwright now opens every page (`npm --prefix portal/ui run test:e2e`, needs the `kintsugi_e2e` database) and the main flows are browser-tested, but a human look is still worth it. Look at:
  - Login: password + code, wrong code, the SSO error message (open `/login?sso_error=not_linked`)
  - *Users & Access*: invite (link modal + copy), change role, disable/enable, reset sign-in, delete, revoke; the confirmation code prompt
  - Invite page: QR code, manual key, finishing setup signs you in
  - *Audits & Policy*: latest scans table with warnings (expand), findings filter (Issues/All/Passing), "Load older entries"
  - *Platform Containers*: health/exit pills, the error banner (stop Docker or set `DOCKER_HOST=unix:///nope`), auto-refresh
  - *Sample data* badges on Overview, Clusters, Configs & Secrets, Template Catalog
  - Command drawer: Logs/Stats/Inspect switching on a container, Copy, Run in VSCode
  - Theme toggle, mobile layout (narrow window: menu button, bottom dock)
- [ ] **Authentik SSO:** set it up following `docs/authentication.md`. Check the **Signing Key** setting. Then check what `amr` values your flow sends before setting `OIDC_AUTHENTIK_REQUIRED_AMR=mfa` (a refused sign-in logs the values).
- [ ] **`npm --prefix portal/ui audit fix`**: a moderate Astro advisory, for features this site doesn't use. Rebuild and click through afterwards.

## Decisions waiting on you

- [ ] **Docker access outside local development:** put a read-only socket proxy in front of Docker (see `portal/README.md`, *Containers*).
- [ ] **Template builder:** review `docs/design/template-builder.md`, especially §4 (merge rules) and §6 (repo write security).
- [ ] **Review the starter blocks** in `portal/internal/templates/starter/` (one YAML file per block). In particular: the AWS provider version constraint (`~> 6.0`), the default region (`ap-northeast-1`), resource requests in `k8s-deployment`, and whether the `gha-kintsugi-audit-job` fits your CI. `go test ./internal/templates/` renders them all.

- [ ] **Try the template API** while the UI doesn't exist yet: `GET /api/v1/template-blocks` lists the starter blocks; `POST /api/v1/templates/preview` with a `composition` renders files and runs the policy rules. Request shapes are in `portal/internal/server/templates_test.go`.

## Backlog (not started)

- Trusted-proxy setting so per-IP login limits work behind a reverse proxy (`X-Forwarded-For` is ignored today).
- Block reuse of a TOTP code within its 90-second window.
- Typed status constants in Go (finding statuses, alignment states, roles).
- Kubernetes label check: also check pod template labels of workloads (`spec.template.metadata.labels`).
- Real fleet alignment: a cluster integration (e.g. read Flux `Kustomization` status with `kubectl`) that uploads snapshots via `/api/v1/cli/report`.
- Policy rules editor in the portal (rules are only editable in the database today).

## Template builder progress

See `docs/design/template-builder.md` §10 for the phases.

| Phase | Status |
|---|---|
| 1. Engine (render + merge, CRUD, review workflow, preview API) | **done**: `portal/internal/templates` (engine + 15 starter blocks), migration `008`, `/api/v1/template-blocks`, `/api/v1/templates`, `/api/v1/templates/preview` |
| 2. Builder UI | in progress: library + review queue and "use template" page done (Monaco, live preview, policy panel; browser-tested); next: block editor, composer |
| 3. Repo write via VSCode extension | not started |
| 4. Extensions (Dockerfile, existing files, schema validation) | not started |
