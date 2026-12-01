CREATE TABLE operation_edit_sessions (
  id text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{32}$'),
  user_id bigint NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
  expense_ids bigint[] NOT NULL DEFAULT '{}',
  income_ids bigint[] NOT NULL DEFAULT '{}',
  created_at timestamp NOT NULL DEFAULT now(),
  expires_at timestamp NOT NULL
);
CREATE INDEX ON operation_edit_sessions (user_id);
CREATE INDEX ON operation_edit_sessions (expires_at);