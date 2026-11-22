-- 1. Policy rules for tags, labels, and fleet alignment
CREATE TABLE IF NOT EXISTS policy_rules (
    id TEXT PRIMARY KEY,
    scope TEXT NOT NULL CHECK (scope IN ('terraform_tag', 'k8s_label', 'docker_label', 'fleet_alignment')),
    environment TEXT NOT NULL DEFAULT 'all',
    severity TEXT NOT NULL DEFAULT 'warn' CHECK (severity IN ('info', 'warn', 'block')),
    description TEXT NOT NULL,
    required_keys TEXT[] NOT NULL DEFAULT '{}',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Seed baseline Kintsugi governance rules
INSERT INTO policy_rules (id, scope, environment, severity, description, required_keys)
VALUES
    ('tf-required-tags', 'terraform_tag', 'all', 'block', 'Terraform resources must declare env, owner, and managed-by tags', ARRAY['env', 'owner', 'managed-by']),
    ('k8s-workload-labels', 'k8s_label', 'all', 'warn', 'Kubernetes manifests must include app.kubernetes.io/part-of and kintsugi.tier labels', ARRAY['app.kubernetes.io/part-of', 'kintsugi.tier']),
    ('docker-watch-labels', 'docker_label', 'development', 'info', 'Watched local containers must declare kintsugi.watch and kintsugi.tier labels', ARRAY['kintsugi.watch', 'kintsugi.tier']),
    ('gitops-revision-alignment', 'fleet_alignment', 'all', 'block', 'Cluster observed Git revision and FinOps schedule must match desired state', ARRAY['desired_revision', 'observed_revision'])
ON CONFLICT (id) DO NOTHING;

-- 2. Point-in-time compliance findings per resource
CREATE TABLE IF NOT EXISTS policy_findings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id TEXT NOT NULL REFERENCES policy_rules(id) ON DELETE CASCADE,
    environment TEXT NOT NULL,
    resource_kind TEXT NOT NULL,
    resource_name TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pass', 'drift', 'violation')),
    missing_keys TEXT[] NOT NULL DEFAULT '{}',
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    source TEXT NOT NULL DEFAULT 'cli',
    observed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_policy_findings_env_status
    ON policy_findings (environment, status, observed_at DESC);

-- 3. Fleet alignment snapshots per cluster
CREATE TABLE IF NOT EXISTS fleet_snapshots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    cluster_name TEXT NOT NULL,
    environment TEXT NOT NULL,
    desired_revision TEXT NOT NULL,
    observed_revision TEXT NOT NULL,
    k8s_version TEXT NOT NULL,
    alignment_state TEXT NOT NULL CHECK (alignment_state IN ('aligned', 'drifted', 'sleeping', 'degraded')),
    summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_fleet_snapshots_cluster_time
    ON fleet_snapshots (cluster_name, recorded_at DESC);