-- Per-user preferences (e.g. which summary cards the overview shows, in order).
CREATE TABLE IF NOT EXISTS user_preferences (
    user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    dashboard_cards TEXT[],              -- NULL means "use the default layout"
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Portal-wide settings, one JSON document per key (e.g. "hosting_cost").
CREATE TABLE IF NOT EXISTS portal_settings (
    key TEXT PRIMARY KEY,
    value JSONB NOT NULL,
    updated_by TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
