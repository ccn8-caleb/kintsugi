### Added

- **Portal: GitHub repositories, pull requests and Actions runs.** With `GITHUB_SOURCES_FILE` and a
  token per source (`GITHUB_TOKEN_*`), the portal syncs each repository's branches, pull requests
  (with review and CI state), Actions runs and release state every `GITHUB_SYNC_INTERVAL` minutes
  (default 10), and when an operator calls `POST /api/v1/github/sync`. Read them with
  `GET /api/v1/github/repositories`, `GET /api/v1/github/repositories/{owner}/{repo}` and
  `GET /api/v1/github/pull-requests`. Read-only towards GitHub; data older than
  `GITHUB_RETENTION_DAYS` (default 365) is deleted. Off unless configured. Decision 006.
