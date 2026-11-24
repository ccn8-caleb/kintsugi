-- Generations can also carry an approved policy change (.kintsugi/policies),
-- landed through the VSCode bridge exactly like template files.
ALTER TABLE template_generations ALTER COLUMN template_id DROP NOT NULL;
ALTER TABLE template_generations ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'template'
    CHECK (kind IN ('template', 'policy'));
ALTER TABLE template_generations ADD COLUMN IF NOT EXISTS policy_change_id UUID REFERENCES policy_rule_changes(id) ON DELETE CASCADE;
ALTER TABLE template_generations DROP CONSTRAINT IF EXISTS template_generations_kind_source;
ALTER TABLE template_generations ADD CONSTRAINT template_generations_kind_source CHECK (
    (kind = 'template' AND template_id IS NOT NULL AND policy_change_id IS NULL) OR
    (kind = 'policy' AND template_id IS NULL AND policy_change_id IS NOT NULL));
