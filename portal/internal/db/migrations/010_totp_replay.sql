-- Authenticator codes are single-use: the 30-second time step of the last
-- accepted code is stored, and only later steps are accepted afterwards
-- (a code stays valid for up to 90 seconds otherwise). NULL = none used yet;
-- reset whenever the TOTP secret changes.
ALTER TABLE users ADD COLUMN IF NOT EXISTS totp_last_step BIGINT;
