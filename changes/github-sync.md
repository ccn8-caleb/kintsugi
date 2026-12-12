### Added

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
