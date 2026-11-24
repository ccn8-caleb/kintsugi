-- Platform Containers view per user: list | tile | network (NULL = list).
ALTER TABLE user_preferences ADD COLUMN IF NOT EXISTS container_view TEXT;
