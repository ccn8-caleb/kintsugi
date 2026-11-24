-- Hidden template/block versions: kept (generations and other templates may
-- reference them) but left out of the library and pickers.
ALTER TABLE templates ADD COLUMN IF NOT EXISTS hidden_at TIMESTAMPTZ;
ALTER TABLE templates ADD COLUMN IF NOT EXISTS hidden_by TEXT;
ALTER TABLE template_blocks ADD COLUMN IF NOT EXISTS hidden_at TIMESTAMPTZ;
ALTER TABLE template_blocks ADD COLUMN IF NOT EXISTS hidden_by TEXT;
