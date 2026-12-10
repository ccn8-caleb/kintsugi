### Added

- **Portal: Pipelines page.** Shows the JSON reports of build-helpers' `bh run --report` (bh
  v0.1.18+): each run's steps, outcomes and tool summaries, and which steps are slowest and fail
  most over the last 30 runs. A *Pipeline runs (7d)* card is available on the Overview.
- **`kintsugi-audit upload-bh-report [FILE]`** uploads a report from CI or a local run (file
  defaults to `$BH_REPORT`, repository to `GITHUB_REPOSITORY` or `CI_PROJECT_PATH`).
- **Portal: `PIPELINE_RETENTION_DAYS`** (default 400) sets how long pipeline records are kept.
  Run the portal once to apply migration 018.
