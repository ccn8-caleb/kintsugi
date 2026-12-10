-- Pipeline records: one row per command a build-helpers (bh) step ran, from
-- the JSON reports `bh run` writes (schema 1). A pipeline run is not a table:
-- it's the records sharing (repository, run_key).
CREATE TABLE IF NOT EXISTS pipeline_records (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    repository TEXT NOT NULL,            -- OWNER/REPO, given by the uploader (bh records name none)
    run_key TEXT NOT NULL,               -- "ci:<platform>:<pipeline>", or "run:<run_id>" outside CI
    run_id TEXT NOT NULL,                -- shared by the records of one bh run (an --each run's directories)
    name TEXT NOT NULL,
    command TEXT[] NOT NULL DEFAULT '{}', -- leading words and flag names only; bh leaves flag values out
    omitted_args INT NOT NULL DEFAULT 0,
    dir TEXT NOT NULL,
    started TIMESTAMPTZ NOT NULL,
    duration_ms BIGINT NOT NULL,
    exit_code INT NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('ok', 'changes', 'failed', 'error')),
    signal TEXT NOT NULL DEFAULT '',
    error TEXT NOT NULL DEFAULT '',
    summary JSONB NOT NULL DEFAULT '{}', -- a tool's own counts, e.g. {"passed": 3, "failed": 0}
    bh_version TEXT NOT NULL DEFAULT '',
    bh_build TEXT NOT NULL DEFAULT '',
    ci_platform TEXT NOT NULL DEFAULT '',
    ci_pipeline TEXT NOT NULL DEFAULT '',
    ci_job TEXT NOT NULL DEFAULT '',
    ci_commit TEXT NOT NULL DEFAULT '',
    ci_ref TEXT NOT NULL DEFAULT '',
    ci_url TEXT NOT NULL DEFAULT '',
    record JSONB NOT NULL,               -- the record as received, for fields added to schema 1 later (deploys)
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    position INT NOT NULL DEFAULT 0,     -- index in the uploaded report: bh appends records in the order they ran,
                                         -- and records only start times to the second
    received_via TEXT NOT NULL DEFAULT 'upload' CHECK (received_via IN ('upload', 'import')),
    -- Later jobs re-upload a shared report with the earlier jobs' records in it.
    UNIQUE (repository, run_id, dir, name, started)
);

CREATE INDEX IF NOT EXISTS idx_pipeline_records_run ON pipeline_records (repository, run_key);
CREATE INDEX IF NOT EXISTS idx_pipeline_records_started ON pipeline_records (started);
