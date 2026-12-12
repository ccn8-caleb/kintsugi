# Changelog

Releases of Kintsugi, newest first. The version lives in `VERSION`, and every release is tagged
`v<version>` (decision [003](docs/decisions/003-kintsugi-is-versioned-and-released-with-bh-changelog.md)).
Every release bumps the patch number; the minor number only moves for a milestone. 0.x is early
development: settings, policy files and the API may change in any release, so read the entries
since the version you run before upgrading. An item that needs you to change something says so.

## [0.7.3] — 2026-12-12 — A text editor for templates

The template builder now shows the template's actual text, and you edit it directly. Text added by a building block keeps a labelled frame however much it changes, until you remove it. The builder is one page with tabs for the template, its inputs, its output and its version history, with undo and redo, and it works on a tablet or phone. The demo gains data for the Repositories page.

### Added

- **Demo: the Repositories page has data.** Four invented repositories show pull requests, branches,
  CI runs and commits waiting for a release. A pull request's CI runs lead to their steps in
  Pipelines, and the *Open pull requests* card has numbers.
- **Portal: version history for templates.** The template builder's History tab lists every version and
  shows what changed between any two, or since the last save: the inputs and files, or what they
  generate. *Review* in the library opens it.
- **Portal: build templates on a tablet or phone.** Blocks are added from a list instead of dragged.
  Editing templates needed a wide screen before. The block editor still does.
- **Portal: undo and redo in the template builder**, with buttons or Ctrl+Z and Ctrl+Shift+Z (Ctrl+Y).
  They cover the text, files and inputs, and still work after saving.

### Changed

- **Portal: the template builder is one page with tabs.** Template, Inputs, Output and History replace
  the long page, and switching between them keeps unsaved changes. On a
  wide screen the output can stay beside what you're editing. Ctrl+S (⌘S) saves the draft.
- **Demo: the Web service template has a second version waiting for review.**
- **Portal: the template builder shows the template's text, and you edit it directly.** Adding a block
  asks for its settings and puts its text where it belongs, in a frame with the block's name. The frame
  stays however much you change the text, until you remove it, and *Show original* shows what changed.
  Templates saved before open as text; versions already published generate the same files as before.

## [0.7.2] — 2026-12-12 — GitHub repositories, a new Overview and HUD mode

Kintsugi now shows what's happening in your GitHub repositories: open pull requests with their review and CI state, branches, and commits waiting for a release, with `bh` reports imported from Actions artifacts. The Overview is redesigned, with three styles to choose from, cards that open what's behind their number, and a full-screen HUD mode that lists what changes. Phones get shorter pages and a tidier layout, and the README is new.

### Added

- **Portal: three styles for the Overview summary.** *Customize* now also picks how the cards are
  drawn: *Quiet* (colour only on cards that need attention), *Meters* (the same, plus a small bar on
  values with a limit; the default) or *Grouped* (what needs attention as a list, then the figures
  by topic). Saved per user, with migration 020. `GET /api/v1/dashboard` returns `view`, and each
  card's `group`, `meter` and `subject` (the busiest container, the slowest step); `PUT /api/v1/me/dashboard` takes `view` with or without `cards`.
- **Portal: summary cards open their details in place.** Clicking a card on the Overview shows what's
  behind its number in a pop-up: the busiest container's live details, failing policy findings,
  pipeline runs, open pull requests, sign-ins and so on, with a link to the full page.
- **Portal: HUD mode for the Overview summary.** The *HUD* button shows the summary cards full screen,
  refreshed every 15 seconds, with a bar of what has changed since it opened. Changes and cards open
  their details there too.
- **Portal: GitHub repositories, pull requests and Actions runs.** With `GITHUB_SOURCES_FILE` and a
  token per source (`GITHUB_TOKEN_*`), the portal syncs each repository's branches, pull requests
  (with review and CI state), Actions runs and release state every `GITHUB_SYNC_INTERVAL` minutes
  (default 10), and when an operator calls `POST /api/v1/github/sync`. Read them with
  `GET /api/v1/github/repositories`, `GET /api/v1/github/repositories/{owner}/{repo}` and
  `GET /api/v1/github/pull-requests`. Read-only towards GitHub; data older than
  `GITHUB_RETENTION_DAYS` (default 365) is deleted. Off unless configured. Decision 006.
- **Portal: Settings → GitHub sets the sync interval.** Admins pick it on a slider that shows the
  requests an hour each token would use against its GitHub rate limit, measured from recent syncs;
  an interval that would use up the limit is refused. `GITHUB_SYNC_INTERVAL` is the default.
- **Portal: the Repositories page.** One card per synced repository, the ones needing attention
  first: open pull requests with review and CI state, branches without a pull request and how far
  behind they are, commits waiting to be released, the last sync and its error. A CI pill opens that
  commit's Actions runs and jobs; operators can sync from the page. An *Open pull requests* card
  for the Overview sums them up.
- **Portal: bh reports imported from GitHub Actions artifacts.** For synced repositories, a run's
  `bh-report` or `bh-report-<job>` artifact is imported into Pipelines, without an upload step or a
  portal token in CI. Runs from forks are skipped, artifacts are size-limited and checked like
  uploads, and a run on the Repositories page links to its imported steps.
- **CI: Kintsugi's own `ui`, `go` and `e2e` jobs run their steps through `bh run`** and save the
  reports as artifacts, so the portal shows its own pipelines.

### Changed

- **Portal: container icons on the Overview open that container's details in place**, instead of
  going to Platform Containers. Opening the link in a new tab still goes there.
- **Portal: names in summary cards stand apart.** The busiest or largest container, the fullest disk
  and the slowest pipeline step are set in a chip with their figure beside them, instead of inside
  the sentence.
- **Portal: the fully coloured summary tiles are gone.** The new styles replace them, and cards that
  need attention say so in words as well as colour.
- **README in the concatn8 layout.** A header with the lockup, badges and a screenshot, *At a
  glance* with the tests and what works today (the public demo is live), screenshots from the
  demo, getting started, and credits with every library and font. The roadmap moved to
  `docs/roadmap.md` and covers the portal only: reference infrastructure (the Terraform
  cloud foundation and GitOps cluster state) is in
  [infra-nexus](https://github.com/ccn8-caleb/infra-nexus).

### Fixed

- **Portal: phone layout.** Long tables (Pipelines, Audits & Policy, Templates) show five rows with a
  *Show more* button, instead of pages of scrolling. Long column labels no longer run into the next
  line, buttons in tables have space between them, and the closed menu no longer casts a shadow on
  the page or takes keyboard focus.
- **Demo: the banner fits on phones.** It shows a short commit instead of the full hash.

## [0.7.1] — 2026-12-11 — Microsoft 365 SSO verified, and the platform services moved out

Single sign-on with Microsoft 365 is now verified against a real Entra tenant, with two fixes it turned up: an invitation now needs an email from the provider, and the "sign in again" refusal is a clear dialog. Kintsugi no longer ships its owner's monitoring and OpenBao stacks: it documents what it needs from these services, and gives an example Compose stack for anyone without them. Read-only pop-ups have one close button. Two changes are breaking: Microsoft 365 invitations need the optional `email` claim and a user with a mailbox, and anyone running `infra/monitoring` or `infra/openbao` from a Kintsugi checkout must run them from elsewhere first.

### Added

- Docs: `docs/platform-requirements.md`, what Kintsugi needs from a secret store (OpenBao or
  Vault KV v2, or AWS SSM, with metadata-only permissions), from monitoring (Grafana with the
  `kintsugi-containers` dashboard, fed by Prometheus and cAdvisor) and from Docker.
- `examples/platform-services`: a Docker Compose stack with OpenBao (a metadata-only token
  for the portal) and Grafana, Prometheus and cAdvisor (the `kintsugi-containers` dashboard),
  for trying Kintsugi without your own. Each is a profile, so you start only what you lack;
  CI checks it against the portal's requirements.

### Changed

- **Portal: read-only pop-ups have one close button.** The container and secret details pop-ups close with the ✕ at the top or Escape; the bottom *Close* button that repeated the ✕ is gone. Pop-ups that ask for a choice keep their buttons, and one-time link pop-ups keep *Done*.
- **Portal: the Users & Access refusal after 10 minutes is now a dialog.** When an admin who signs in only with single sign-on signed in more than 10 minutes ago, a *Sign in again to continue* dialog explains that the change wasn't made and offers to sign out. Before, the message appeared in the *Invite a User* card. Errors from the Users and Pending Links tables also now show in those cards.

### Removed

- `infra/monitoring` and `infra/openbao`: the owner's development monitoring stack (Grafana,
  Prometheus, cAdvisor, node-exporter) and OpenBao server are no longer part of Kintsugi.
  **Breaking:** if you ran either stack from a Kintsugi checkout, run it from elsewhere before
  upgrading, with the same Compose project name (`kintsugi-monitoring`, `kintsugi-openbao`) so
  its volumes are kept. Or switch to `examples/platform-services` (new volumes; your entries
  and Grafana settings don't carry over).

### Security

- **Portal: an SSO invitation now needs an email from the provider.** Accepting an invitation through single sign-on is refused with `invite_email_missing` when the ID token has no email. Before, the portal skipped the email check and accepted the invitation as whoever signed in. **Breaking:** on Microsoft 365, add the optional `email` ID claim to the app registration, and invite only users with a mailbox. See `docs/authentication.md`.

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
  "Public demo build" in `portal/README.md`.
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
