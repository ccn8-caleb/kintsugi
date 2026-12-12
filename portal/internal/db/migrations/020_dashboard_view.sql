-- How each user's Overview summary is drawn: quiet, meters or grouped.
ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS dashboard_view TEXT; -- NULL means the default
