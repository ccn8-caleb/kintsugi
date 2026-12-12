# Design: Repositories, pull requests and CI runs from GitHub

**Status:** decided, built (steps 2–5 of §10) · decision [006](../decisions/006-kintsugi-reads-repositories-pull-requests-and-ci-runs-from-github.md) · **Owner:** portal · **Last updated:** 2026-12-12

The portal syncs a copy of what's happening in a set of GitHub repositories: open pull requests and their checks, branches, what's waiting to be released, and the `bh` reports their CI saves. A *Repositories* page shows it, *Pipelines* gets real data from it, and Claude sessions read and refresh it through the API as they open pull requests. Why it works this way: decision 006.

## Decisions so far

| Question | Decision |
|---|---|
| How data comes in | **The portal syncs from GitHub's REST API**, on a schedule and when `POST /api/v1/github/sync` is called (owner 2026-12-11) |
| Which repositories | **Sources**: a token plus either all the repositories it can read or a named list; several sources allowed (owner 2026-12-11) |
| Scope of the first version | **Pull requests and branches together with real Pipelines data** from CI artifacts (owner 2026-12-11) |
| Process | **This design and decision 006 first**, reviewed as a docs pull request, then built in the order of §10 (owner 2026-12-11) |
| Which repositories first | **Public repositories only**, with a token that's granted no repositories, so it can't read anything private. Private repositories are added later, one at a time, each by choice (owner 2026-12-11, §2) |
| The open questions | Settled with the defaults in §11 so the build can start (owner 2026-12-11: "I just want to get the GitHub pipeline and PR visibility working"); each can change later |

---

## 1. What it's for

Three readers, one copy of the data:

- **The owner**, seeing every repository at once: what's open, what's failing, what's waiting for a release, which branches have no pull request.
- **Claude sessions**, which open most of the pull requests. After opening one, a session asks the portal to sync that repository, and at the start of a session it reads what's open instead of asking. The owner's notes say what was decided; this says what happened on GitHub.
- **Kintsugi itself**, tested every day on real data, including *Pipelines*, which has had only synthetic records so far.

GitHub stays the source of truth. Kintsugi never writes to GitHub, and every view says when its copy was taken.

## 2. What's read, and the token's permissions

Fine-grained personal access tokens, read-only. Permissions are from GitHub's table of [permissions required for fine-grained personal access tokens](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens) (read 2026-12-11):

| Call | For | Permission |
|---|---|---|
| `GET /user/repos` | the repositories an `all_accessible` source covers | Metadata: read |
| `GET /repos/{o}/{r}` | default branch, visibility, archived | Metadata: read |
| `GET /repos/{o}/{r}/tags` | latest version tag | Metadata: read |
| `GET /repos/{o}/{r}/branches` | branches and their head commits | Contents: read |
| `GET /repos/{o}/{r}/compare/{base}...{head}` | ahead/behind for each branch, and `development` against `master` | Contents: read |
| `GET /repos/{o}/{r}/releases` | the latest release | Contents: read |
| `GET /repos/{o}/{r}/pulls` | open pull requests, and recently closed ones | Pull requests: read |
| `GET /repos/{o}/{r}/pulls/{n}/reviews` | review state | Pull requests: read |
| `GET /repos/{o}/{r}/actions/runs?head_sha=…` | CI state of a pull request's head commit, and runs to import | Actions: read |
| `GET /repos/{o}/{r}/actions/runs/{id}/jobs` | each job's result | Actions: read |
| `GET /repos/{o}/{r}/actions/runs/{id}/artifacts` and `…/artifacts/{id}/zip` | the `bh-report` artifact (§6) | Actions: read |
| `GET /repos/{o}/{r}/commits/{sha}/status` | CI outside GitHub Actions that reports commit statuses | Commit statuses: read |

So a token for **private** repositories needs **Metadata, Contents, Pull requests, Actions and Commit statuses, all read-only**, and nothing else. A token for **public** repositories needs no repository permissions at all (next list).

- **No Checks API.** GitHub's token limitations say fine-grained tokens can't call it, so check runs (`/commits/{ref}/check-runs`) are out. GitHub Actions results come from the Actions API instead, which gives the same pass/fail per workflow and job. Checks from other GitHub Apps aren't seen. None of the repositories uses one today.
- **Contents: read can read code.** The portal never asks for file contents, but the token could. This is the main reason the token is kept to the repositories it needs, and why it isn't a classic token (whose `repo` scope also grants write).
- **Public repositories need no grants.** GitHub says fine-grained tokens "always include read-only access to all public repositories". Checked on 2026-12-11 against this repository with no token at all: every call in the table answered `200` except the artifact download, which answered `401`, since GitHub only serves artifacts to a signed-in caller. So the token for public repositories is a fine-grained token with *Repository access: Public repositories*, granted nothing, and that's what the first version uses. **[guess]** That such a token is accepted for the artifact download is checked when the owner has made one.
- **Expiry:** fine-grained tokens expire after 1 to 366 days, or never if the account allows it. A sync that gets `401` marks the source *token expired or revoked* and keeps the last copy.

## 3. Configuration

```json
{
  "sources": [
    {
      "name": "ccn8-caleb",
      "token_env": "GITHUB_TOKEN_CCN8",
      "all_accessible": true,
      "exclude": ["ccn8-caleb/terraform-nexus", "ccn8-caleb/ccn8-caleb"]
    },
    {
      "name": "upstream",
      "token_env": "GITHUB_TOKEN_UPSTREAM",
      "repositories": ["some-org/some-repo"]
    }
  ]
}
```

| Setting | Meaning |
|---|---|
| `GITHUB_SOURCES_FILE` | The file above. Unset: GitHub sync is off, and the page says how to turn it on |
| `GITHUB_TOKEN_*` (any name a source gives in `token_env`) | A source's token. From the secret store, injected as an environment variable like `OIDC_*_CLIENT_SECRET`; never in the sources file |
| `GITHUB_SYNC_INTERVAL` | Minutes between scheduled syncs. Default 10; `0` turns the schedule off (on-request syncs still work) |
| `GITHUB_RETENTION_DAYS` | How long closed and merged pull requests, deleted branches and sync results are kept. Default 365 |
| `GITHUB_API_URL` | Default `https://api.github.com`; for GitHub Enterprise Server later |

The file is decoded strictly: an unknown field, a source with both or neither of `repositories` and `all_accessible`, two sources with one name, or a `token_env` that isn't set is an error at startup that names the source. A repository two sources cover is synced once, with the first source's token.

All of these go into `portal/.env.example` in the build pull request. Entering tokens in *Settings* waits for encrypted application secrets (decision 004; cloud hosting phase 1).

## 4. Sync

### 4.1 When

- **On a schedule:** every `GITHUB_SYNC_INTERVAL` minutes, every repository, starting a minute after the portal starts. An admin can change the interval under *Settings → GitHub* without a restart (§4.4); `GITHUB_SYNC_INTERVAL` is then only the default.
- **On request:** `POST /api/v1/github/sync`, optionally with `{"repositories": ["owner/repo"]}`. It runs those repositories now and answers when done, with each repository's result (pull requests and runs read, requests made, errors). A first sync reads a year of pull requests and takes longer than the 60 s the call waits: it then answers `202` with "still running" and carries on. A repository no source covers is a `400` naming it.

### 4.2 Who may call it

- **Operators and admins**, signed in or with a personal access token (Settings → *Access tokens*, which act with their user's role).
- **Viewers** read everything (§7) but can't start a sync.
- **The CLI token can't.** It belongs to no user, and a sync isn't an upload.

Each requested sync writes an audit entry (`github.sync_requested`: who, which repositories). Scheduled syncs don't, but their results are kept (§5) and shown.

### 4.3 How

For each repository, one at a time per repository (a second request for a repository already syncing waits for it rather than starting another):

1. The repository: default branch, visibility, archived. An archived repository is kept but not synced further.
2. Branches, then a compare of each branch's head against the default branch for ahead/behind, only when its head commit changed since the last sync.
3. `development` against `master` (where both exist): commits waiting to be released, compared again only when either head moved. The latest release and tag.
4. The Actions runs on the default branch's, `development`'s and `master`'s heads, with their jobs (a run's jobs are read again only when the run changed).
5. Open pull requests, and pull requests updated since the last sync (to catch merges and closes). Reviews, and the Actions runs and commit statuses on the head commit, only for pull requests still in play: open, or closed in the last 7 days. Older ones (a first sync goes back a year) are stored without them, to spare the rate limit.
6. Finished runs read in steps 4 and 5 that haven't been looked at since they last changed: import their `bh-report` artifacts (§6).

A failure in one step is recorded for that repository and the sync moves on: an error in one repository never stops the others.

### 4.4 Rate limit

A personal access token gets 5,000 requests an hour. A first full sync of 12 repositories with 3 open pull requests and 5 branches each is about 12 × (1 + 1 + 5 + 2 + 3 × 3 + 2 + 1) ≈ 250 requests. After that, most calls are **conditional** (`If-None-Match` with the stored ETag), and GitHub doesn't count a `304` against the limit. So the schedule costs little more than the requests whose answers changed.

The portal reads `X-RateLimit-Remaining` from every response and stops a sync early with *rate limit low* below 200, leaving room for on-request syncs.

ETags and answers are cached in memory, per source, not in the database: after a restart the first sync of each repository pays full price once. Measured on 10 public repositories: a first sync about 630 counted requests in 4 minutes, then about 90 requests a sync, all `304`s when nothing changed.

*Settings → GitHub* (admins) sets the interval on a slider and shows, per source, the requests an hour it would use against the token's limit: the average of each repository's last 10 syncs, counting only what GitHub counts (first syncs left out once later ones exist). It warns past half the limit, since a GitHub account's tokens and tools share it, and refuses an interval that would leave fewer than 200 requests an hour. Changes are audited (`settings.github_sync_interval`).

## 5. Storage

Migration `019`:

| Table | Holds | Key |
|---|---|---|
| `github_repositories` | full name, source, default branch, private, archived, latest release and tag, commits waiting to be released, last sync time and result | full name |
| `github_branches` | name, head commit and its time, ahead/behind the default branch, protected, deleted (time) | repository, name |
| `github_pull_requests` | number, title, author, head branch and commit, base, draft, state (open, closed, merged), times (created, updated, closed, merged), review state, CI state, link | repository, number |
| `github_ci_runs` | Actions run: workflow name, event, head commit, branch, status, conclusion, times, link, its jobs as JSON (name, conclusion, times), run number, whether its artifacts were looked at, and the Pipelines run imported from them | repository, run id |
| `github_sync_results` | each repository's sync: time, trigger (schedule or who requested it), duration, requests made and how many were `304`s, whether it was the first, errors, rate limit and what was left | id |

What isn't stored: file contents, diffs, pull request descriptions and comments, review text. Titles and branch names are stored up to 300 characters.

`bh` reports from artifacts go into the existing `pipeline_records` table (§6). bh records GitHub's run *number* as the pipeline, so the import stores the Pipelines run key on the `github_ci_runs` row it came from, and pull requests reach it through their head commit.

## 6. Real pipeline data: `bh` reports from CI artifacts

### 6.1 The convention

A repository's CI runs its steps through `bh run --report "$BH_REPORT"`, and in a last step that always runs uploads the report as an artifact named **`bh-report`** (or `bh-report-<job>` when several jobs write one each):

```yaml
      - name: Save the bh report
        if: always()
        uses: actions/upload-artifact@v7
        with:
          name: bh-report-${{ github.job }}
          path: ${{ env.BH_REPORT }}
          retention-days: 7
          if-no-files-found: ignore
```

The name is Kintsugi's convention, documented in its README. bh stays generic: nothing Kintsugi-specific goes into bh (as in the delivery-data design).

### 6.2 Import

For each finished run found in §4.3 step 6, newest first and at most 20 a sync, the portal lists its artifacts, downloads those whose name is `bh-report` or starts with `bh-report-`, and stores their records with the parser uploads use (`internal/pipeline`), in the same transaction as the rest of the sync. Then `received_via = import`, the repository is the run's, the audit log's actor is `github-sync`, and the existing key skips records already stored. A run is looked at again when it changes, so a re-run's new report arrives too. A report that fails a check is logged and skipped, and a run whose artifacts couldn't be listed is tried next time: neither fails the sync.

Only runs on the release branches' heads and on pull requests in play are read (§4.3), so a run on a commit that stopped being a head between two syncs isn't imported.

Limits, because a public repository's artifacts are untrusted:

- **Only runs from the repository itself.** A run whose head repository is a fork is skipped: anyone can open a pull request on a public repository and make its workflow upload anything.
- **An artifact over 1 MiB compressed is skipped** (GitHub gives the size before download), and decompression stops at 2 MiB. The zip must hold exactly one `.json` file.
- **The usual report checks** (§2.1 of the delivery-data design): known schema, at most 5,000 records, strings at most 1 KiB.
- Artifact downloads redirect to GitHub's storage. The client follows the redirect **without** the `Authorization` header: it removes it on any redirect off the API host, and follows only https redirects (a test against a fake storage host pins that).

Artifacts expire (the example keeps them 7 days), so a run older than that can't be imported. The schedule's 10 minutes is well inside that.

### 6.3 First repositories

- **Kintsugi:** the `go`, `ui` and `e2e` jobs run their steps through `bh run --report` and save the artifact.
- **build-helpers:** its own `check` job does the same, using the bh it just built.

Others follow one pull request each, when the owner wants them.

## 7. API and UI

### 7.1 API

| Call | Access | Answer |
|---|---|---|
| `GET /api/v1/github/repositories` | viewer | every repository: open pull requests count, failing count, branches without a pull request, waiting to be released, last sync and its result |
| `GET /api/v1/github/repositories/{owner}/{repo}` | viewer | one repository: its pull requests (open, and recent closed and merged), branches, release state, recent CI runs |
| `GET /api/v1/github/pull-requests?state=open\|merged\|closed&since=…&repository=…` | viewer | pull requests across repositories, newest first: what Claude reads at the start of a session ("what's open?", "what merged since yesterday?") |
| `POST /api/v1/github/sync` | operator | §4.1 |

### 7.2 The *Repositories* page

- **One card per repository**, the ones needing attention first: failing checks, then pull requests waiting for review or merge, then work waiting to be released.
- **A card** shows:
  - its open pull requests: number, title, author, branch → base, draft, review state, and a CI pill (passing, failing, running) that opens the runs;
  - branches with no pull request, and how far behind the default branch they are;
  - *N commits waiting to be released* when `development` is ahead of `master`;
  - when it was last synced, and the error if the last sync failed;
  - its source, latest release or tag, and the default branch's CI.
- **A pull request's runs** (or a branch's) list each workflow's jobs, and where a `bh-report` was imported, link to the run's `bh` steps in *Pipelines* (`/pipelines?repository=…&run=…` opens it).
- **Sync now** (operators) syncs the page's repositories.
- **An Overview card**, *Open pull requests*: open, failing CI, repositories with work to release, sync errors. Not on by default: add it with *Customize*.

Everything from GitHub (titles, branch names, authors, workflow names) is rendered as text through the same `html` template tag the other pages use, never as HTML or Markdown.

### 7.3 The demo

The demo shows four invented repositories (`portal/internal/demo/repositories.go`). They're saved through the same store call as a real sync, since the demo build makes no outgoing connections. Where a repository has seeded pipeline runs, its branches take their commits and CI results from them, so a pull request's runs lead to their `bh` steps in *Pipelines*. The first build (0.7.2) showed the page empty.

## 8. How Claude uses it

- **A personal access token** with the operator role, made by the owner in *Settings → Access tokens* for a "Claude" user. It's stored in a file only the owner's account can read, outside every repository, and never printed.
- **After opening, updating or merging a pull request**, the session calls `POST /api/v1/github/sync` for that repository and checks the pull request's CI state from the answer.
- **At the start of a session**, it reads `GET /api/v1/github/pull-requests?state=open` and recent merges, and reports anything that differs from its notes.
- The owner's notes keep the decisions and reasons. The portal keeps what happened on GitHub. Neither copies the other.

## 9. Security

- **Tokens:** read-only, fine-grained, limited to the repositories needed. Read from the environment and kept in the secret store. Never logged, never sent to the browser, never in an error message: errors name the source, not the token.
- **Outbound only**, to `GITHUB_API_URL` and the artifact storage it redirects to. Nothing new listens.
- **Untrusted input:** titles, branch names and authors are text (§7.2), capped in length. Fork runs' artifacts aren't imported, artifacts have size limits, and reports pass the existing strict parser (§6.2).
- **Access:** viewers read; operators sync; every requested sync is in the audit log (§4.2).
- **Private repositories:** their names, branch names and pull request titles become visible to every portal viewer. The *Repositories* page says which source each repository came from, so an admin can see what's exposed.

## 10. Build order

One pull request each, in this order. Steps 2 to 5 went into one pull request instead: the owner tried the sync on their repositories before it opened and asked for the page and the Pipelines import in the same pass (2026-12-12).

1. **This design and decision 006** (docs).
2. **Sync, storage and API:** sources file, GitHub client (ETags, rate limit, redirects), migration `019`, the sync with its schedule, `POST /api/v1/github/sync` and the read endpoints, audit entries, `.env.example`, README. Tests against recorded GitHub responses. Before it: check the public-repository behaviour (§2) against the real API.
3. **The *Repositories* page** and Overview card, with browser tests and demo recordings for its routes (the demo's data came later, §7.3).
4. **Artifact import into *Pipelines*** (§6.2).
5. **Kintsugi's CI** runs its steps through `bh run --report` and saves the artifacts (§6.3).
6. **build-helpers' CI** does the same (in build-helpers).
7. **Claude's token and routine** (§8): no code; a note in the owner's notes once it works.

## 11. Questions, settled

Settled with these defaults on 2026-12-11 so the build could start; each can change later:

1. **Sources:** one fine-grained token for the owner's public repositories, granted no repositories (§2). Private repositories later, one at a time, with their own token and explicit list.
2. **Sync interval:** 10 minutes, plus a sync on request after each pull request.
3. **History:** closed and merged pull requests kept 365 days.
4. **Claude's user:** a separate portal user with the operator role, so the audit log tells its syncs apart.
5. **Demo:** not in the first version (§7.3).
6. **Other GitHub Apps' checks:** accepted as not shown; Actions runs and commit statuses are.
