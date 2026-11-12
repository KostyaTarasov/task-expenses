ALTER TABLE users
  ADD COLUMN weekly_digest_enabled BOOLEAN NOT NULL DEFAULT TRUE,
  ADD COLUMN weekly_digest_sent_on DATE;
