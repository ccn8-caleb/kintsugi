# Changelog

Releases of Kintsugi, newest first. The version lives in `VERSION`, and every release is tagged
`v<version>` (decision [003](docs/decisions/003-kintsugi-is-versioned-and-released-with-bh-changelog.md)).
Every release bumps the patch number; the minor number only moves for a milestone. 0.x is early
development: settings, policy files and the API may change in any release, so read the entries
since the version you run before upgrading. An item that needs you to change something says so.

## [0.7.0] — 2026-12-10 — Kintsugi 0.7.0

The first versioned release of Kintsugi, with a public demo at kintsugi-demo.concatn8.com. The demo is the portal built as a static site, with synthetic data and public scans of infra-nexus. This release also adds the Pipelines page, which shows bh run reports, and fixes to the scanner and the OpenBao setup.

### Added

- **`kintsugi-audit`: `-k8s-dir` and `-terraform-dirs`** for repositories laid out differently
  from Kintsugi (defaults `gitops` and `infra,terraform`; `.` scans everything). A directory you
  name must exist and stay inside the repository, otherwise the CLI exits 2, so a typo can't give
  an empty, passing scan.
- **`kintsugi-demo`: the public demo's recorded API responses.** `go run ./cmd/kintsugi-demo
  -infra-nexus <checkout>` runs the real portal once against a throwaway database (created and
  dropped on the server in `DEMO_BUILD_DATABASE_URL`) with a synthetic organisation, seeded
  containers and host metrics, and real scans of infra-nexus, and writes every API response per
  role as files. It refuses a database that already has tables and any outgoing connection. See
  "Public demo build" in `portal/README.md`. The demo site itself isn't published yet.
- **`infra/openbao`: cloud secrets engines for other projects.** `baosetup -cloud-engines`
  downloads OpenBao's AWS and Azure secrets engine plugins at pinned, checksum-verified releases
  and mounts them. `-aws-root` and `-azure-root` read the engines' first credential from stdin and
  rotate it at once. `-consumer <project>` gives a project its own engine roles, policy and token,
  with credentials capped by `-consumer-ttl` (default 3h). See "Cloud credentials for other
  projects" in `infra/openbao/README.md`.
- **Portal: Pipelines page.** Shows the JSON reports of build-helpers' `bh run --report` (bh
  v0.1.18+): each run's steps, outcomes and tool summaries, and which steps are slowest and fail
  most over the last 30 runs. A *Pipeline runs (7d)* card is available on the Overview.
- **`kintsugi-audit upload-bh-report [FILE]`** uploads a report from CI or a local run (file
  defaults to `$BH_REPORT`, repository to `GITHUB_REPOSITORY` or `CI_PROJECT_PATH`).
- **Portal: `PIPELINE_RETENTION_DAYS`** (default 400) sets how long pipeline records are kept.
  Run the portal once to apply migration 018.
- **Demo: the public demo site.** A build of the UI with `PUBLIC_KINTSUGI_DEMO=true` answers the
  API in the browser from `kintsugi-demo`'s recordings: a banner with a role switcher (viewer,
  operator, admin), template and block versions through their whole review kept in the tab with
  their audit log entries, dashboard cards and the container view kept too, and template
  previews and policy dry-runs answered for the values the pages start with. Users, tokens,
  settings, scans and policy changes say they aren't available in the demo. A normal build
  doesn't include any of it. CI publishes the demo to GitHub Pages (kintsugi-demo.concatn8.com)
  when a release is tagged.
- **`kintsugi-demo -check DIR`** fails on anything in a built demo that looks real: an email
  outside the example domains, an IP address outside the documentation and private ranges, or a
  URL to a host not on a short list.
- **Policy rules: `exclude`.** A rule can leave out kinds, names or namespaces, with the same
  matching as `match`; Policy Studio edits it too. The `k8s-workload-labels` rule now excludes
  Flux's objects; a repository with its own copy of that rule keeps reporting them until it
  adds the same `exclude`.
- **Versions and a changelog.** Kintsugi is now released as versions, starting at 0.7.0 with the
  public demo: `VERSION` holds the version, `CHANGELOG.md` lists what each release changed, and
  every release is tagged `v<version>` (decision 003).

### Fixed

- **`infra/openbao`: tokens last a year, as documented.** OpenBao capped the portal's and the
  consumers' periodic tokens at the token mount's 32-day maximum, so they expired after 32 days
  unless `baosetup` ran again in time. `baosetup` now raises the mount's maximum lease to a year
  before issuing or renewing them. Run `go run ./cmd/baosetup` once (with your usual flags) to
  renew existing tokens to a full year.
- **`kintsugi-audit`: Terraform resource types that take no tags are skipped**, and the summary
  says how many, instead of each being reported as drift. Unknown types are still checked.
- **`kintsugi-audit`: labels from `kustomization.yaml` count.** `labels` and `commonLabels` apply
  to the files a kustomization includes, through overlays to their bases. A file built several
  ways only keeps the labels every way sets.
- **`kintsugi-audit`: generated and tool files are skipped.** Files whose leading comments say
  `DO NOT EDIT` are skipped with a warning, and `kind.x-k8s.io` configs like kustomize's.
