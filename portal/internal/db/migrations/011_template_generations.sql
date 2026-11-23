-- Template generations (docs/design/template-builder.md §6): one row per
-- "Generate" of a published template version.
--
-- The record is permanent: which template version, which parameter values,
-- who, when, and the manifest of files with a SHA-256 of each. Rendering is
-- deterministic, so the same version and parameters reproduce the same files
-- ("Generate again"). Only the file contents expire (24 h): they exist so the
-- VSCode extension or a .zip download can pick the files up.
CREATE TABLE IF NOT EXISTS template_generations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    -- Published template versions are immutable and never deleted.
    template_id UUID NOT NULL REFERENCES templates(id),
    parameters JSONB NOT NULL,           -- values after defaults
    files JSONB NOT NULL,                -- [{path, format, sha256, size}], kept
    contents JSONB,                      -- [{path, content}]; NULL once expired
    contents_expires_at TIMESTAMPTZ NOT NULL,
    created_by TEXT NOT NULL,            -- email (users can be deleted)
    -- One-time token for the extension, stored hashed like invitation tokens.
    -- It fetches the files once before token_expires_at, then reports what it
    -- wrote; reporting clears it.
    token_hash TEXT UNIQUE,
    token_expires_at TIMESTAMPTZ,
    fetched_at TIMESTAMPTZ,
    applied_at TIMESTAMPTZ,
    applied_summary JSONB,               -- {written: [...], skipped: [...]}
    regenerated_from UUID REFERENCES template_generations(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS template_generations_by_creator
    ON template_generations (created_by, created_at DESC);
CREATE INDEX IF NOT EXISTS template_generations_contents_expiry
    ON template_generations (contents_expires_at) WHERE contents IS NOT NULL;
