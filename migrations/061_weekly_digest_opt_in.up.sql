ALTER TABLE users ALTER COLUMN weekly_digest_enabled SET DEFAULT FALSE;
UPDATE users SET weekly_digest_enabled = FALSE WHERE weekly_digest_enabled = TRUE;
