-- Policy Studio: proposed changes to repository rules (.kintsugi/policies).
-- The repository is the source of truth; a change is drafted and reviewed
-- here, then written into a checkout through the VSCode bridge and committed.
CREATE TABLE IF NOT EXISTS policy_rule_changes (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    rule_id TEXT NOT NULL,
    action TEXT NOT NULL CHECK (action IN ('upsert', 'delete')),
    definition JSONB,                         -- the proposed rule (NULL for delete)
    base_revision TEXT NOT NULL DEFAULT '',   -- repo revision it was edited from ('' = new rule)
    status TEXT NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'in_review', 'approved', 'landed', 'withdrawn')),
    review_note TEXT,
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    approved_at TIMESTAMPTZ,
    landed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- At most one open change per rule.
CREATE UNIQUE INDEX IF NOT EXISTS idx_policy_rule_changes_open
    ON policy_rule_changes (rule_id) WHERE status IN ('draft', 'in_review', 'approved');
