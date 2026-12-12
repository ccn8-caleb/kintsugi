-- GitHub repositories, branches, pull requests and Actions runs, synced from
-- GitHub's REST API (decision 006, docs/design/github-repositories.md). A
-- dated copy: GitHub stays the source of truth, and nothing here is written
-- back. No file contents, diffs, pull request bodies or comments.
CREATE TABLE IF NOT EXISTS github_repositories (
    full_name TEXT PRIMARY KEY,               -- OWNER/REPO
    source TEXT NOT NULL,                     -- the GITHUB_SOURCES_FILE source it came from
    html_url TEXT NOT NULL DEFAULT '',
    default_branch TEXT NOT NULL DEFAULT '',
    private BOOLEAN NOT NULL DEFAULT FALSE,
    archived BOOLEAN NOT NULL DEFAULT FALSE,
    latest_release TEXT NOT NULL DEFAULT '',  -- tag name of the newest release
    latest_tag TEXT NOT NULL DEFAULT '',
    -- Commits on development that master doesn't have; NULL when the
    -- repository lacks either branch.
    unreleased_commits INT,
    release_heads TEXT NOT NULL DEFAULT '',   -- "master-sha development-sha" the count was taken at
    pulls_since TIMESTAMPTZ,                  -- newest pull request update seen, for the next sync
    synced_at TIMESTAMPTZ,                    -- last sync that finished without an error
    sync_error TEXT NOT NULL DEFAULT ''       -- the last sync's error, '' when it worked
);

CREATE TABLE IF NOT EXISTS github_branches (
    repository TEXT NOT NULL REFERENCES github_repositories (full_name) ON DELETE CASCADE,
    name TEXT NOT NULL,
    head_sha TEXT NOT NULL,
    ahead INT,                                -- against the default branch; NULL until compared
    behind INT,
    protected BOOLEAN NOT NULL DEFAULT FALSE,
    deleted_at TIMESTAMPTZ,                   -- gone from GitHub; kept until retention
    PRIMARY KEY (repository, name)
);

CREATE TABLE IF NOT EXISTS github_pull_requests (
    repository TEXT NOT NULL REFERENCES github_repositories (full_name) ON DELETE CASCADE,
    number INT NOT NULL,
    title TEXT NOT NULL,                      -- untrusted (anyone can open one on a public repository): shown as text
    author TEXT NOT NULL DEFAULT '',
    head_ref TEXT NOT NULL DEFAULT '',
    head_sha TEXT NOT NULL DEFAULT '',
    head_repository TEXT NOT NULL DEFAULT '', -- differs from repository for a pull request from a fork
    base_ref TEXT NOT NULL DEFAULT '',
    draft BOOLEAN NOT NULL DEFAULT FALSE,
    state TEXT NOT NULL CHECK (state IN ('open', 'closed', 'merged')),
    html_url TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    closed_at TIMESTAMPTZ,
    merged_at TIMESTAMPTZ,
    review_state TEXT NOT NULL DEFAULT '' CHECK (review_state IN ('', 'approved', 'changes_requested', 'commented')),
    ci_state TEXT NOT NULL DEFAULT '' CHECK (ci_state IN ('', 'pending', 'success', 'failure')),
    PRIMARY KEY (repository, number)
);

CREATE INDEX IF NOT EXISTS idx_github_pull_requests_state ON github_pull_requests (state, updated_at DESC);

CREATE TABLE IF NOT EXISTS github_ci_runs (
    repository TEXT NOT NULL REFERENCES github_repositories (full_name) ON DELETE CASCADE,
    run_id BIGINT NOT NULL,
    workflow TEXT NOT NULL DEFAULT '',
    event TEXT NOT NULL DEFAULT '',
    head_sha TEXT NOT NULL DEFAULT '',
    head_branch TEXT NOT NULL DEFAULT '',
    from_fork BOOLEAN NOT NULL DEFAULT FALSE,
    status TEXT NOT NULL DEFAULT '',          -- queued, in_progress, completed, ...
    conclusion TEXT NOT NULL DEFAULT '',      -- success, failure, cancelled, ... ('' until completed)
    html_url TEXT NOT NULL DEFAULT '',
    started_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL,
    jobs JSONB NOT NULL DEFAULT '[]',         -- [{"name", "status", "conclusion", "startedAt", "completedAt"}]
    run_number BIGINT NOT NULL DEFAULT 0,     -- what bh records as the pipeline (GITHUB_RUN_NUMBER)
    -- bh-report artifacts imported into Pipelines (design §6.2): looked for
    -- since the run last changed, and the Pipelines run they held.
    artifacts_checked BOOLEAN NOT NULL DEFAULT FALSE,
    pipeline_run_key TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (repository, run_id)
);

CREATE INDEX IF NOT EXISTS idx_github_ci_runs_head ON github_ci_runs (repository, head_sha);

CREATE TABLE IF NOT EXISTS github_sync_results (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    repository TEXT NOT NULL,
    started_at TIMESTAMPTZ NOT NULL,
    trigger TEXT NOT NULL CHECK (trigger IN ('schedule', 'request')),
    requested_by TEXT NOT NULL DEFAULT '',    -- the user's email for a requested sync
    duration_ms BIGINT NOT NULL,
    requests INT NOT NULL,                    -- calls made to GitHub (cached answers included)
    not_modified INT NOT NULL DEFAULT 0,      -- of those, answered 304: GitHub doesn't count them
    initial BOOLEAN NOT NULL DEFAULT FALSE,   -- the repository's first sync: reads everything, so costs most
    error TEXT NOT NULL DEFAULT '',
    rate_remaining INT,                       -- GitHub's X-RateLimit-Remaining after the sync
    rate_limit INT                            -- GitHub's X-RateLimit-Limit (requests an hour)
);

CREATE INDEX IF NOT EXISTS idx_github_sync_results_repo ON github_sync_results (repository, started_at DESC);
