ALTER TABLE users
  ADD COLUMN entry_reminder_zone TEXT,
  ADD COLUMN entry_reminder_sent_on DATE;

UPDATE users SET weekly_digest_enabled = FALSE WHERE weekly_digest_enabled;
