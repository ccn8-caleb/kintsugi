-- Audit runs: each scan (portal "Run Audit Scan" or kintsugi-audit CLI upload)
-- is one run; its findings belong to it. The current compliance state is the
-- latest run per (source, environment), so findings for deleted or fixed
-- resources disappear with the next scan instead of lingering forever.
CREATE TABLE IF NOT EXISTS audit_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    source TEXT NOT NULL,            -- e.g. portal-scan, go-cli
    environment TEXT NOT NULL,
    actor TEXT NOT NULL,
    command TEXT NOT NULL,
    exit_code INT NOT NULL,
    duration_ms BIGINT NOT NULL DEFAULT 0,
    summary TEXT NOT NULL DEFAULT '',
    warnings TEXT[] NOT NULL DEFAULT '{}',
    repo_revision TEXT,
    repo_branch TEXT,
    repo_dirty BOOLEAN,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_runs_latest ON audit_runs (source, environment, created_at DESC);

ALTER TABLE policy_findings ADD COLUMN IF NOT EXISTS run_id UUID REFERENCES audit_runs(id) ON DELETE CASCADE;
CREATE INDEX IF NOT EXISTS idx_policy_findings_run ON policy_findings (run_id);

-- Findings recorded before runs existed can't be attributed to a scan (and came
-- from the old text-matching scanner); a new scan repopulates them.
DELETE FROM policy_findings WHERE run_id IS NULL;
ALTER TABLE policy_findings ALTER COLUMN run_id SET NOT NULL;

-- The old scanner wrote a made-up "<env>-local-01 / aligned" snapshot on every
-- scan (identifiable by its dockerDaemon summary key). Remove them.
DELETE FROM fleet_snapshots WHERE cluster_name LIKE '%-local-01' AND summary ? 'dockerDaemon';

-- Keyset pagination of the audit log (newest first).
CREATE INDEX IF NOT EXISTS idx_audit_logs_created_id ON audit_logs (created_at DESC, id DESC);
