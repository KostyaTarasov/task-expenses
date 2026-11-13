ALTER TABLE users
  ADD COLUMN widget_sent_at TIMESTAMPTZ,
  ADD COLUMN widget_sent_id BIGINT NOT NULL DEFAULT 0,
  ADD COLUMN widget_seen_id BIGINT NOT NULL DEFAULT 0,
  ADD COLUMN widget_incoming_id BIGINT NOT NULL DEFAULT 0,
  ADD COLUMN widget_incoming SMALLINT NOT NULL DEFAULT 0 CHECK (widget_incoming BETWEEN 0 AND 2);

UPDATE users SET widget_awaiting_seen = FALSE WHERE widget_awaiting_seen;
