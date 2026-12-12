# Design: Delivery data from build-helpers and infra-nexus, and the public demo

**Status:** phase 1 built, phase 2 in progress · **Owner:** portal · **Last updated:** 2026-12-10

build-helpers (`bh`) and infra-nexus now produce data that Kintsugi can collect and analyse: a JSON record of every command `bh run` wraps, Flux clusters that follow infra-nexus releases, and tested Terraform modules. This doc covers how Kintsugi takes in that data (pipelines, clusters, modules), and how a public demo shows it with synthetic data and public infra-nexus data. Why the demo is a static site: decision record [002](../decisions/002-the-public-demo-is-a-static-site-built-from-synthetic-and-public-data.md).

## Decisions so far

| Question | Decision |
|---|---|
| Demo form | **Static site**: the normal UI build plus recorded API responses, on static hosting. No server, database or credentials at runtime (decision 002, owner 2026-12-10) |
| Demo data | **Synthetic**, plus **public infra-nexus data** (policy scans of a pinned release; its CI's `bh run` reports once it publishes them). Replaces the masked copy of real data (decision 002, owner 2026-12-10) |
| Boundaries between projects | **Proposed.** bh stays generic: Kintsugi reads bh's report format, and nothing Kintsugi-specific goes into bh. infra-nexus holds no scripts and its workflows only call `bh` (its `CLAUDE.md`), so Kintsugi **pulls** public infra-nexus data and **receives uploads** from private pipelines |
| Order | **Proposed.** Pipelines first, then the demo, then clusters, then modules (§7). The demo comes second so its first version already shows pipelines |
| Demo address | **`kintsugi-demo.concatn8.com`**, on GitHub Pages; not in the shared app picker until it's live and reviewed (owner 2026-12-10) |
| Flux objects and `k8s-workload-labels` | **Excluded**: Flux's own objects are platform plumbing, not workloads. The rule lists their kinds under `exclude` (owner 2026-12-10, §4.2) |
| infra-nexus labels and demo findings | **Fix podinfo in infra-nexus**, so its scan shows clean code, and give the demo a **findings example**: a small repository with deliberate problems, scanned by the real scanner (owner 2026-12-10, §5.2) |

---

## 1. What the other projects provide

As of 2026-12-10:

| Project | What Kintsugi can use | State |
|---|---|---|
| build-helpers | `bh run [--each …] [--report FILE] -- COMMAND`: one JSON record per command run, `"schema": 1` ([`docs/helpers/run.md`](https://github.com/ccn8-caleb/build-helpers/blob/development/docs/helpers/run.md), decision 004). `bh tf fmt-check`, `validate-all` and `test-all` write the same records | Released in v0.1.18; v0.1.19 adds `bh report summary` |
| build-helpers | Deploy records (target, image, previous image, revision, failure reason, time to detect a failure), `bh report summary` and `merge` | Decided in bh decision 004, not built |
| infra-nexus | AWS modules (`network-public`, `ecs-fargate`, `eks`, `github-oidc-role`), the `bh-e2e` environments, Kubernetes overlays for kind, EKS and AKS, reconciled by Flux from release tags (its decision 004) | v0.1.2, public |
| infra-nexus | Checks run through `bh run` with reports, and Flux posting each applied release to GitHub as a commit status | On its roadmap, not built |

---

## 2. Pipelines: `bh run` reports

### 2.1 Input

The input is a bh report file exactly as bh writes it: `{"schema": 1, "records": [...]}`. Each record has `name`, `run_id`, `command`, `omitted_args`, `dir`, `started`, `duration_ms`, `exit_code`, `outcome` (`ok` / `changes` / `failed` / `error`), `signal`, `summary`, `bh_version`, `bh_build` and `ci` (platform, pipeline, job, commit, ref, url).

- **An unknown `schema` is rejected** with a message naming the versions Kintsugi reads. A new bh schema version needs a Kintsugi change; it isn't guessed at.
- **Unknown fields inside a record are kept, not rejected.** bh decision 004 adds per-command fields (deploy records) under the same schema version. Kintsugi stores the known fields as columns and the whole record as `jsonb`, so the fields that arrive later can be read without uploading again.
- bh already leaves flag values and output out of `command` (only flag names and the values of flags it knows are safe). Kintsugi relies on that, and adds its own limits: body ≤ 1 MiB, ≤ 5,000 records, each string ≤ 1 KiB **[guess: limits proposed, not measured against real reports]**.
- bh's `ci` context names no repository. The upload says which repository the report belongs to (§2.2).

### 2.2 Getting reports in

Both ways below use the same parser and storage:

- **Upload, for private pipelines and local runs:** `POST /api/v1/cli/pipeline-report?repository=OWNER/REPO`, with the existing CLI bearer token. The client is a new subcommand of the existing CLI: `kintsugi-audit upload-bh-report FILE`. It takes the repository from `-repository`, else `GITHUB_REPOSITORY` or `CI_PROJECT_PATH`. Without a subcommand, `kintsugi-audit` keeps working as it does today. A pipeline uploads in a last step that always runs (`if: always()` / `when: always`), the step bh decision 004 already reserves for reporting.
- **Import, for public repositories (the demo build):** download the report artifacts of a public repository's workflow runs through the GitHub API, using a token that can only read Actions on public repositories. Nothing is pushed from infra-nexus.

The same records reach Kintsugi again when later jobs append to a shared report and upload it. Records are therefore keyed on `(repository, run_id, dir, name, started)`, and a repeated record is skipped and counted, not stored twice.

Each upload writes an audit entry (`pipeline.report_received`): the repository, and the records added and skipped. The CLI token belongs to no user, so the entry names the portal's admin account (`ADMIN_EMAIL`), as CLI scan uploads already do.

### 2.3 Storage

A migration adds one table:

```
pipeline_records
  id, repository, run_key, run_id, name, command text[], omitted_args, dir,
  started, duration_ms, exit_code, outcome, signal, error, summary jsonb,
  bh_version, bh_build,
  ci_platform, ci_pipeline, ci_job, ci_commit, ci_ref, ci_url,
  record jsonb,              -- the record as received
  received_at, received_via, -- 'upload' | 'import'
  position                   -- index in the uploaded report
  unique (repository, run_id, dir, name, started)
```

A pipeline run is not a table. It's the records sharing `(repository, run_key)`: `run_key` is `ci:<platform>:<pipeline>`, or `run:<run_id>` for local runs (no `ci`). bh records start times to the second, so records of one run are ordered by `started`, then by upload and position in the report. The existing maintenance ticker deletes records older than 13 months (`PIPELINE_RETENTION_DAYS`, default 400, added to `portal/.env.example`).

### 2.4 The *Pipelines* page

A new page, for viewers and up:

- **Runs:** one row per pipeline run, with the repository, ref, commit, platform, overall outcome (failed if any record failed), total and longest step duration, and a link to the CI run. It can be filtered by repository, ref and outcome.
- **A run:** its records in the order they started. Each shows its step line as bh prints it (`terraform test: FAILED (exit 1) in 1.4s (2 passed, 1 failed)`), the tool summary as badges, and `--each` runs grouped under one heading with a row per directory.
- **Steps over time:** for each step name in a repository, the median and 90th-percentile duration and the failure rate over the last 30 runs, with a sparkline (`ui/src/lib/sparkline.ts`). This answers "what makes CI slow" and "what fails most".
- **Overview card:** runs in the last 7 days, the share that failed, and the slowest step.

`GET /api/v1/pipelines` (filters `repository`, `ref`, `outcome=failed`; paged with `before`), `GET /api/v1/pipelines/run?repository=&key=` and `GET /api/v1/pipelines/steps?repository=` serve it. Repository names contain `/`, so they go in the query, not the path. All are read-only, for viewers and up.

### 2.5 Delivery metrics, later

Once bh writes deploy records, the same table gives the DORA measures the README's [inspiration](https://dora.dev/capabilities/flexible-infrastructure/) points to:

- deployment frequency per environment and service;
- change failure rate (deploys that failed or were rolled back);
- time to detect a failed deploy.

Kintsugi reads bh's deploy fields as bh defines them and doesn't invent its own. Lead time for changes needs commit times, which bh doesn't record. That is a later question.

---

## 3. Clusters: Flux status

This replaces the sample data in `portal/internal/server/demo.go`, the last *Sample data* panel. It follows the roadmap's decision to **push** cluster state (portal-roadmap §4), so the portal never holds a kubeconfig.

- **`kintsugi-audit fleet -cluster NAME -environment ENV [-context CTX]`** reads the cluster with `kubectl`. It calls `get` and `list` on Flux `Kustomization`, `GitRepository` and `OCIRepository` objects and on nodes, plus `kubectl version`. It uploads one `FleetSnapshotInput` through the existing `POST /api/v1/cli/report`, which already accepts `fleetSnapshots`.
- **Mapping:**

  | Snapshot field | From |
  |---|---|
  | `desiredRevision` | The source's `status.artifact.revision`: what Flux fetched (a release tag on EKS and AKS) |
  | `observedRevision` | The `Kustomization`'s `status.lastAppliedRevision`: what Flux applied |
  | `alignmentState` | `aligned` when they match and `Ready=True`; `drifted` when they differ; `degraded` when `Ready=False`; `sleeping` with 0 schedulable nodes |
  | `k8sVersion` | `kubectl version` |
  | `summary` | Each `Kustomization`'s name, ready state and message; node count; platform (`eks`, `aks`, `kind`, from the nodes' `providerID`) |

- **Least access:** a `ClusterRole` with `get` and `list` on those resources and nothing else, shipped as an example manifest next to the CLI. It can read no Secrets and no ConfigMaps. It runs from a workstation or as an in-cluster CronJob.
- **The Clusters page** shows each cluster's latest snapshot. The connect command is built from the platform and cluster name instead of stored text. When no snapshots exist, the page says how to send one. It doesn't fall back to sample data: `demo.go`, its *Sample data* badge and the `Cluster` sample fields are deleted, and the README's status table is updated.
- The `gitops-revision-alignment` rule (`.kintsugi/policies/`) checks these snapshots, as it was written to.

---

## 4. infra-nexus as the analysed repository

infra-nexus is public, tested reference infrastructure, so it's the natural first real repository to analyse, and its findings can be shown publicly.

### 4.1 First scan (2026-12-10)

`kintsugi-audit -repo infra-nexus -policies kintsugi/.kintsugi/policies -k8s-dir kubernetes -terraform-dirs modules,environments -no-docker -json`, against infra-nexus `development` at `0f3a056` (v0.1.2). infra-nexus has no `.kintsugi/policies` of its own, so Kintsugi's rules were passed in.

| Rule | Pass | Drift | What the drifts are |
|---|---:|---:|---|
| `tf-required-tags` | 33 | 14 | **All 14 are resource types that can't take tags**: Azure role assignments, Entra ID applications, service principals, owners and federated credentials, `random_string`. Every AWS resource passes, through the providers' `default_tags`, which the scanner already reads |
| `k8s-workload-labels` | 0 | 37 | 22 are Flux's generated `kubernetes/flux-system/gotk-components.yaml` (third-party controllers, "DO NOT EDIT"). 9 are the Flux objects in `clusters/*`. Also the kind cluster config, which isn't a Kubernetes object, and the smoke-test Job. 4 are podinfo's own objects, which genuinely lack `app.kubernetes.io/part-of` and `kintsugi.tier` |

Most of what the scan reports is about **the scanner, not infra-nexus**. Shown as they are, the demo's headline findings would be wrong.

The same scan after the changes in §4.2 (infra-nexus `b3f7618`): 25 Terraform resources pass and 22 of types that take no tags are skipped; Kubernetes has 5 drifts, all genuine. podinfo's four objects lack `kintsugi.tier` (their `app.kubernetes.io/part-of` comes from the base `kustomization.yaml`, which the first scan didn't read), and the smoke-test Job has neither label.

### 4.2 Scanner changes before the scan goes public

1. **Skip Terraform resource types that have no `tags` argument.** The list of taggable types is generated from the providers' own schemas (`terraform providers schema -json`) by a Go generator, committed, and regenerated when a provider version moves. It isn't kept by hand.
2. **Skip generated files** whose first comment lines say `DO NOT EDIT` (Flux, controller-gen and most other generators write this). A warning says which files were skipped, so nothing disappears silently.
3. **Skip YAML that isn't a Kubernetes object.** `kind.x-k8s.io` cluster configs join `kustomize.config.k8s.io`, which is already skipped (`isKustomizeConfig`).
4. **Let a rule exclude resources**, with an `exclude` that has the same fields as `match` (kinds, names, namespaces). `k8s-workload-labels` excludes Flux's kinds (owner 2026-12-10). Excluding by kind rather than by label, because infra-nexus's Flux objects carry no labels.
5. **Count the labels a `kustomization.yaml` sets** (`labels`, `commonLabels`) on the files it includes, following overlays to their bases. A file built several ways keeps only the labels every way sets. Remote resources aren't followed, and a kustomization's `namespace` isn't applied.

### 4.3 Module catalog and pin drift

A *Modules* section on the Templates page lists infra-nexus's modules at each release tag: the description, inputs (type, default, description, validation rules) and outputs. They're read from `variables.tf` and `outputs.tf` with the HCL parser the scanner already uses (`hashicorp/hcl/v2`), not from the generated READMEs.

For any scanned repository, a new rule scope finds `source = "…infra-nexus.git//modules/…?ref=vX"` and compares the pin with the newest release. A pin behind it is reported at info level, with a link to the changelog between the two tags.

### 4.4 Template blocks from modules, later

Each module at each release becomes a read-only, generated template block: a `module` call pinned to that tag, with parameters taken from the module's variables, so the parameter form shows the module's own descriptions and checks its validation rules. This waits for template builder phase 3 (writing into the repository).

---

## 5. Public demo

### 5.1 Shape

```
build (CI, on push to master)                              static hosting
┌──────────────────────────────────────────────────────┐   ┌───────────────────────────┐
│ throwaway Postgres ── migrate ── seed (synthetic)    │   │ ui/dist, built with       │
│ infra-nexus @ INFRA_NEXUS_REF ── real scanner        │──▶│   PUBLIC_KINTSUGI_DEMO    │
│ real server (in process) ── GET every route per role │   │ demo-api/<role>/….json    │
└──────────────────────────────────────────────────────┘   │ no server, no database    │
                                                           └───────────────────────────┘
                                                           browser: the demo layer answers
                                                           /api/v1/* from those files
```

### 5.2 Data

- **Synthetic (`portal/internal/demo`, Go):** an invented shop with `example.com`, `example.net` and `example.org` names. It has users in all three roles (one disabled, one invited), environments, containers and host metrics for the Docker views (with stats, so the sparklines have history), Configs & Secrets metadata, hosting costs, templates at each review stage, a policy change in review, and 30 pipeline runs (§2) for each of two invented repositories, and the GitHub view of four (branches, pull requests, CI runs). The seed goes **through the portal's API** wherever there is one, signed in as each person, so the audit log and stored data are what real use writes. Only users and the GitHub data (which a real portal syncs, not receives) are inserted directly, and the audit log's timestamps are spread over three weeks afterwards. Random values come from fixed seeds, so builds differ only in dates: timestamps are relative to the build date, so the demo always looks current. Clusters keep the sample data with its badge until phase 3 moves them to fleet snapshots (§3).
- **Findings example:** infra-nexus's scan is clean once podinfo is labelled, so a small example repository (`portal/internal/demo/example.go`) shows what findings look like. It has Terraform and manifests with deliberate problems: a missing tag, tags from a variable, a type that takes no tags, a workload without labels, and a container without a tier. The real scanner checks it. It's kept as Go strings, not files, so the portal's own scans of this repository never pick it up. The build writes it to a temporary directory with this repository's `.kintsugi/policies`, and the server uses it as its repository. The demo names it as an example, apart from infra-nexus.
- **Public:** the policy scan of infra-nexus at `INFRA_NEXUS_REF`, a pinned release tag, run with the real scanner after the changes in §4.2. Later, the reports from infra-nexus's CI (§2.2 import), once its checks run through `bh run`. Until then, the pipeline data is synthetic only.

### 5.3 Build: `portal/cmd/kintsugi-demo`

1. **Refuses any database it didn't create.** It creates `kintsugi_demo_build_<random>` on the Postgres given in `DEMO_BUILD_DATABASE_URL`, and stops if that database has any tables before migrating. This is the guard against recording a real database. In CI the Postgres is a service container that exists only for the job.
2. Runs the migrations, then **starts the real server in process** (`httptest`). Docker, container stats, host metrics and the secret store are read through interfaces (`internal/server/sources.go`), and the build swaps in seeded implementations with `Server.UseSources`. SSO and Grafana are left unset.
3. Runs the seed (§5.2) through the API, including the scans of the findings example and of the infra-nexus checkout.
4. **Records every `record` route once per role** (viewer, operator, admin), signed in through the real login. It requests what the pages request: the query strings they build (pipeline filters, `?hidden=1`, audit-log pages per environment), the IDs their lists link to, and every page a "load more" reaches. Responses that refuse a role (403) are recorded too, so the demo answers as the real portal would. Each request is keyed by `demo.Key`: the path, then the query parameters sorted and encoded as `encodeURIComponent` does, which `demo.ts` reproduces. It writes `demo-api/<role>/index.json` (key → file) and the files.
5. Writes `demo-api/manifest.json`: the build date, the infra-nexus ref and commit, and every route's demo mode, which `demo.ts` reads.
6. **Fails** when a `record` route got no successful response for any role, and when the portal tried to make an outgoing connection: the build refuses everything but loopback before a name is looked up, so a recording can't depend on, or reveal, where it was built.

7. **Records what the demo computes.** The two `computed` routes, template preview and policy dry-run, are recorded for the requests the pages send before the visitor changes anything: each template's preview with its example values (as the Use page and the composer send it) and each rule's dry-run (as the policy editor opens it), in `demo-api/computed.json`. Each role also gets a pool of every summary card, computed, so *Customize* can answer any layout. Generations, block render and policy check are only used by the VSCode extension, so they're `absent` from the demo.

### 5.4 In the browser: the demo layer

`PUBLIC_KINTSUGI_DEMO=true` at build time adds `ui/src/lib/demo.ts`. It replaces `window.fetch` for `/api/v1/*` before any page script runs (a module script in `BaseHead.astro`, which comes before every page's own). The pages themselves don't change: today about 18 files call `fetch` directly. The answers come from `demo-api.ts`, which has no DOM, so its rules are unit-tested.

- **GET:** answers from the current role's recorded file. A miss returns a 404 and logs it to the console; CI keeps misses from shipping (§5.6).
- **Signing in:** none. The login and invite pages redirect to the Overview, and a **banner** on every page says *Demo of Kintsugi X.Y.Z: synthetic data and public scans of infra-nexus vX.Y.Z. Changes stay in this tab.* The banner has a **role switcher** (viewer / operator / admin; admin at first, so every page has something to show), so a visitor can see what each role can do, and *Undo my changes*. Sign-out is hidden.
- **Writes the demo keeps:** dashboard cards (from the recorded card pool), container view, theme, and template and block versions with their whole lifecycle (create, edit, submit, request changes, publish, deprecate, new version, hide, delete). They follow the server's rules: the route's role, the status a step needs, one open version per slug, deleting only what nothing uses. They're held in `sessionStorage`, shared by the three roles (so an operator's draft can be published as admin), and gone when the tab closes. Each template or block change also appends the server's audit log entry to the visitor's audit log view. Publishing doesn't re-run the server's checks (a template's blocks published, a clean render).
- **Writes the demo refuses:** users and invites, tokens, SSO, settings, audit runs, policy changes (drafting through landing; the dry-run still answers). Each returns a 403 with *Not available in the demo*, which the UI shows through its existing error path.
- **Computed from the visitor's own input** (a template preview with new values, a dry-run of an edited rule): answered from a recording when the request means the same as a recorded one (compared with empty fields dropped, since a form leaves out what the API sends empty), otherwise *This runs on the server in a full install*. Running the template engine and policy check in the browser (Go compiled to WebAssembly) is phase 5.
- **Links out of the demo** (*Open in VSCode*, *Run in VSCode*, Grafana) show a note saying what they do in a full install instead of leaving.

### 5.5 Hosting

GitHub Pages from this repository, as for concatn8.com and reibun: build in one job, deploy in a separate one (the `actions/deploy-pages#451` workaround both of those workflows already carry). The repository is public (since 2026-12-10), so Pages needs no paid plan. The site's JavaScript is public either way. That's fine for this code, but source maps stay off.

The site is built and checked by CI's `demo` job, and published by its `deploy-demo` job on master once the release is tagged (decision 003), so the demo is always a released version. Running CI on master by hand rebuilds it, which brings its dates (relative to the build) up to date.

### 5.6 Checks (CI, on every pull request)

- **Every GET route has a recording.** The routes are one table (`internal/server/routes.go`) that the router and the tests read. Each route has a demo mode: `record` (a GET recorded per role), `keep` (a write kept in the tab), `computed` (recorded for the inputs the demo offers), `refuse` or `absent` (sign-in, the CLI, the VSCode extension, downloads). The recorder fails when a `record` route has no recording, and `demo.ts` reads the modes from the manifest, so they're defined once. `testdata/routes.txt` lists every route's access rule and mode for review.
- **The demo builds:** the CI `demo` job runs `kintsugi-demo` against a service-container Postgres and infra-nexus at `INFRA_NEXUS_REF`, so an API change that breaks a recording fails the pull request, not the deploy.
- **Nothing real-looking ships** (`kintsugi-demo -check`). What the build adds from data, the recordings and the HTML pages, is searched for patterns, not a list of real values (which would itself publish them): every email is at `example.com`, `example.net` or `example.org`; every IP address is in the documentation ranges (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`, `2001:db8::/32`), loopback, unspecified, or the private ranges (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `fc00::/7`), which infra-nexus's network code uses and which name no real host; every URL's host is `example.*`, the demo's own, or a short list of public hosts (GitHub, its registry, Google Fonts, the licence page). Any other match fails the build. The scripts under `_astro/` aren't searched: they're this repository's public code and its libraries, full of URLs and addresses that are code, not data.
- **Playwright tests on the demo build** (`ui/e2e-demo/`, against the static files served as Pages serves them): every page loads in each role with no request missing from the recordings and no error, and the kept writes (a draft through review across roles, into the audit log), the refused ones, the dry-run and the links out behave as above.

---

## 6. Security

- **Upload endpoint:** CLI token, size and count limits, strict schema check, and an audit entry per upload (§2.1, §2.2). It stores facts about runs, never output. A record's `error` text and `command` words are escaped like any other text in the UI.
- **Fleet:** read-only `ClusterRole`, no Secrets or ConfigMaps, push only; the portal holds no cluster credentials (§3).
- **Demo build:** no credentials beyond what CI gives every job, plus a read-only token for public Actions artifacts once §2.2 import is used. It records only a database it created itself (§5.3), and the pattern check stops anything real-looking (§5.6).
- **Demo site:** static files and nothing else. No endpoint takes visitor input, so there's nothing to abuse or rate-limit.

---

## 7. Phases

| Phase | Work | Depends on |
|---|---|---|
| 1. Pipelines | `pipeline_records` migration, `POST /api/v1/cli/pipeline-report`, `kintsugi-audit upload-bh-report`, *Pipelines* page and Overview card, retention, tests with recorded bh reports | bh v0.1.18 or later (released; tested with v0.1.19 reports) |
| 2. Demo | Route table and recording-coverage test; Docker and host-metrics interfaces; `internal/demo/seed`; `cmd/kintsugi-demo`; scanner changes §4.2; `demo.ts`, banner, role switcher; Pages workflow; pattern check; demo smoke test | 1 (for pipeline pages in the demo); the repository being public (done) |
| 3. Clusters | `kintsugi-audit fleet`, example `ClusterRole`, Clusters page on snapshots, `demo.go` removed, README status table; demo seed moves to snapshots | — |
| 4. Modules | Module catalog, pin-drift rule scope | — |
| 5. In-browser engine | Template engine and policy check compiled to WebAssembly for the demo (`internal/templates`, `internal/audit`); size checked against the editor's ~1 MB gzipped | 2 |
| 6. Delivery metrics | DORA panel from bh deploy records; import of infra-nexus CI reports into the demo | bh deploy records; infra-nexus reports |
| 7. Module blocks | Generated template blocks from infra-nexus modules | 4, template builder phase 3 |

Every new setting goes into `portal/.env.example` in the same change (`PIPELINE_RETENTION_DAYS`). The demo build's variables (`DEMO_BUILD_DATABASE_URL`, `INFRA_NEXUS_REF`, `PUBLIC_KINTSUGI_DEMO`) are build-time only and documented with the demo workflow, not in the portal's settings.

---

## 8. Open questions

1. ~~**Where the demo is hosted**~~ Answered 2026-12-10: GitHub Pages from this repository, which the owner will make public (§5.5).
2. ~~**Demo address**~~ Answered 2026-12-10: `kintsugi-demo.concatn8.com`; the app picker waits until the demo is live.
3. ~~**infra-nexus labels**~~ Answered 2026-12-10: label podinfo in infra-nexus, and show findings with a separate example (§5.2).
4. ~~**Flux objects and `k8s-workload-labels`**~~ Answered 2026-12-10: excluded (§4.2 item 4).
5. **CLI name:** `kintsugi-audit` grows `upload-bh-report` and `fleet`, which aren't audits. Keep the name, or rename to `kintsugi` with `audit` as a subcommand (the old name kept working)?
