-- Template builder (docs/design/template-builder.md §5).
-- Each row of template_blocks / templates is one version; published versions
-- are immutable, and editing one creates a new draft row.

-- The unused template_snippets table becomes the blocks table.
ALTER TABLE template_snippets RENAME TO template_blocks;
DROP INDEX IF EXISTS idx_template_snippets_sections;
ALTER TABLE template_blocks DROP CONSTRAINT IF EXISTS template_snippets_category_check;
ALTER TABLE template_blocks DROP CONSTRAINT IF EXISTS template_snippets_category_name_version_key;
ALTER TABLE template_blocks DROP COLUMN IF EXISTS sections;
ALTER TABLE template_blocks DROP COLUMN IF EXISTS owner_id; -- authorship is recorded by email (users can be deleted)
ALTER TABLE template_blocks
    ADD COLUMN slug TEXT NOT NULL DEFAULT '',
    ADD COLUMN format TEXT NOT NULL DEFAULT 'yaml',
    ADD COLUMN body TEXT NOT NULL DEFAULT '',
    ADD COLUMN placement JSONB NOT NULL DEFAULT '{"mode": "document"}',
    ADD COLUMN requires TEXT[] NOT NULL DEFAULT '{}',
    ADD COLUMN status TEXT NOT NULL DEFAULT 'draft',
    ADD COLUMN review_note TEXT,
    ADD COLUMN created_by TEXT NOT NULL DEFAULT '',
    ADD COLUMN reviewed_by TEXT,
    ADD COLUMN published_at TIMESTAMPTZ,
    ADD CONSTRAINT template_blocks_category_check
        CHECK (category IN ('kubernetes', 'terraform', 'cicd', 'dockerfile', 'config')),
    ADD CONSTRAINT template_blocks_format_check
        CHECK (format IN ('k8s-yaml', 'gha-yaml', 'yaml', 'json', 'hcl')),
    ADD CONSTRAINT template_blocks_status_check
        CHECK (status IN ('draft', 'in_review', 'published', 'deprecated')),
    ADD CONSTRAINT template_blocks_slug_version_key UNIQUE (slug, version);

-- At most one unpublished (draft or in review) version per slug.
CREATE UNIQUE INDEX IF NOT EXISTS template_blocks_one_open_version
    ON template_blocks (slug) WHERE status IN ('draft', 'in_review');

CREATE TABLE IF NOT EXISTS templates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    slug TEXT NOT NULL,
    version INT NOT NULL,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'in_review', 'published', 'deprecated')),
    parameters_schema JSONB NOT NULL DEFAULT '{}',
    -- Files → ordered block instances, pinned to block version IDs.
    composition JSONB NOT NULL DEFAULT '{"files": []}',
    -- Parameter values used for previews and checked when publishing.
    example_values JSONB NOT NULL DEFAULT '{}',
    review_note TEXT,
    created_by TEXT NOT NULL,
    reviewed_by TEXT,
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (slug, version)
);

CREATE UNIQUE INDEX IF NOT EXISTS templates_one_open_version
    ON templates (slug) WHERE status IN ('draft', 'in_review');
