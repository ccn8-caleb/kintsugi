# 006 Kintsugi reads repositories, pull requests and CI runs from GitHub, by a sync it runs on a schedule and on request

## Status

Decided (2026-12-11): option D, starting with public repositories only. The owner settled the design's open questions with their defaults (design §11). Design: [`github-repositories.md`](../design/github-repositories.md). Extends the import plan in [`delivery-data-and-public-demo.md` §2.2](../design/delivery-data-and-public-demo.md#22-getting-reports-in) from the demo build to the portal.

## Context

The owner works across about a dozen repositories, each with the same flow: a branch per change, a pull request into `development`, checks, then a release pull request into `master`. Several pull requests are in flight at once, opened partly by Claude sessions, and what's open, what's failing and what's waiting to be released is only visible repository by repository on GitHub.

The owner asked (2026-12-11) whether Kintsugi could track the GitHub branches of all the repositories as pull requests run, for three reasons: to test Kintsugi with real data, to give Claude a place to record and recall which work has been done, and to show the owner the open pull requests and progress in each repository.

What exists today doesn't cover it:

- **The *Pipelines* page holds `bh run` step records** (a command, its outcome and duration, grouped by CI run). It has no notion of a branch, a pull request or a review. Putting pull requests into it would mean inventing records in a shape they don't fit.
- **Pipelines has no real data yet.** No repository's CI runs its steps through `bh run --report`, so the only pipeline records are the demo's synthetic ones.
- **GitHub can't reach the portal.** A portal deployment isn't expected to accept connections from the internet, so a webhook or an upload from a GitHub-hosted runner has nowhere to go.

Constraints:

- **Security first** (`CLAUDE.md`): least access, every operator action in the audit log, no secrets in the UI, logs or repository.
- **Public repositories take pull requests from anyone.** Titles, branch names, authors and a fork's CI artifacts are untrusted input.
- **Settings come from the environment** and are documented in `portal/.env.example`.

## Criteria

- **GitHub stays the source of truth.** Kintsugi keeps a dated copy, shows how old it is, and never edits anything on GitHub.
- **Least privilege:** one read-only token per source, with the narrowest fine-grained permissions the calls need, checked against GitHub's documentation.
- **Nothing exposed:** no endpoint GitHub has to reach.
- **Fresh when it matters:** right after a pull request is opened or merged, the page can show it within seconds, without waiting for a schedule.
- **Several tokens:** a source can be all the repositories a token can read, or a named list, and a deployment can have more than one source.
- **Partial failure:** one repository or token failing doesn't hide the others, and says why.
- **Real pipeline data:** Kintsugi's own CI, at least, produces `bh` reports that reach *Pipelines* without anyone uploading them.

## Options

**A. Pull requests as pipeline records.** Nothing new to build, but the records would be made up, the page would show the wrong things, and it wouldn't test Pipelines. Rejected.

**B. Webhooks.** GitHub sends each event as it happens. The portal would need a public endpoint (or a relay), which it doesn't have and shouldn't get for this. Rejected for now.

**C. A CLI pushes snapshots.** `kintsugi-audit github-sync` runs where `gh` is signed in and uploads with the CLI token, like scan reports. The portal never talks to GitHub, but the page is only as fresh as the last run, and the data arrives in whatever shape the CLI chose.

**D. The portal syncs, on a schedule and on request (recommended, the owner's choice).** The portal holds read-only tokens and asks GitHub's REST API itself: every few minutes, and whenever an operator, or Claude after opening a pull request, calls `POST /api/v1/github/sync` for one or more repositories. One code path, always current when asked, and outbound only.

## Decision

Option D:

- **Sources.** `GITHUB_SOURCES_FILE` names a JSON file listing sources. Each has a name, the environment variable holding its token, and either `"repositories": [...]` or `"all_accessible": true` (every repository the token can read, minus an optional `exclude`). The portal reads tokens from the environment, like its other secrets; their values belong in the secret store ([`config-placement.md`](../config-placement.md)), never in the file or the repository. Entering them in *Settings* waits for encrypted application secrets, as in decision 004.
- **Public repositories first, with a token granted nothing.** Every read the sync makes works on a public repository without any grant; only downloading an artifact needs a signed-in caller (checked 2026-12-11). So the first token can't read any private repository. Private repositories come later, one at a time, each with its own token limited to them: *Metadata*, *Contents*, *Pull requests*, *Actions* and *Commit statuses*, all read. Fine-grained tokens can't call the Checks API, so the state of a pull request's checks comes from the Actions API (workflow runs and jobs for its head commit).
- **Sync.** A scheduled sync every `GITHUB_SYNC_INTERVAL` (default 10 minutes), and `POST /api/v1/github/sync` for operators and personal access tokens with the operator role, optionally limited to some repositories. One sync per repository at a time, conditional requests (ETags) to spare the rate limit, and an audit entry for each requested sync.
- **What's kept:** repositories, branches (ahead and behind the default branch), pull requests (open, and closed or merged for `GITHUB_RETENTION_DAYS`, default 365) with their review state and CI state, releases and tags, and each sync's result. No code, diffs, pull request bodies or comments.
- **Real pipeline data:** for finished workflow runs, an artifact named `bh-report` is downloaded and stored through the same parser as uploads (`received_via = import`). Only runs from the repository itself, never from a fork, and with size limits. Kintsugi's and build-helpers' CI then run their steps through `bh run --report` and upload that artifact. The artifact name is Kintsugi's convention; nothing Kintsugi-specific goes into bh.
- **A *Repositories* page** shows each repository's open pull requests and their checks, branches without a pull request, and what's merged into `development` but not released. A pull request links to its CI runs and their `bh` steps.

## Consequences

- **Better:** one page for work across every repository; Pipelines gets real data from real CI; Kintsugi is tested daily by its owner and by Claude; Claude can check what's open and what was done through the API instead of asking.
- **Worse:** the portal makes outbound calls to GitHub and holds a token. With public repositories only, the token can read nothing that isn't public; adding a private repository gives it read access to that repository's code. A sync spends rate limit (about 250 requests per full sync of 12 repositories before ETags, against 5,000 an hour; [design §4.4](../design/github-repositories.md#44-rate-limit)). Untrusted text from public pull requests reaches the UI, so it's always treated as text.
- **Next:** the public demo could show the public repositories' real pull request data, as decision 002 allows public data (open question in the design).
- **Undo:** unset `GITHUB_SOURCES_FILE`. The page then says GitHub isn't configured; the stored copy stays until retention removes it, or the tables are dropped by a later migration.

## Input

On 2026-12-11 the owner asked: "could we use the pipelines feature of kintsugi (the development one) to track the GitHub branches of all our repos as we run PRs? This seems like an effective way to test Kinstugi while also allowing you to record and recall which work has been done, while also communicating to me the open PRs and progress in each repo". Asked how the data should come in, the owner chose both: "Kintsugi's API has a call that can be scheduled to query a user's GitHub repositories or a specified set of repositories a token or set of tokens can access. Whenever you make a PR, you can hit Kintsugi's API with the query and it records the information." Scope: pull requests and branches together with real Pipelines data. Process: this decision record and design first.
