CREATE TABLE statement_drafts (
 token text PRIMARY KEY CHECK (token ~ '^[0-9a-f]{32}$'),
 user_id bigint NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
 rows jsonb NOT NULL,
 skipped integer NOT NULL CHECK (skipped >= 0),
 expires_at timestamptz NOT NULL,
 saved boolean NOT NULL DEFAULT false
);
CREATE INDEX statement_drafts_expiry_idx ON statement_drafts (expires_at);
