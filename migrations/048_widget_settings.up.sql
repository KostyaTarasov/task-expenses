ALTER TABLE users
  ADD COLUMN telegram_version TEXT NOT NULL DEFAULT '',
  ADD COLUMN telegram_platform TEXT NOT NULL DEFAULT '',
  ADD COLUMN telegram_seen_at TIMESTAMPTZ,
  ADD COLUMN widget_mode TEXT NOT NULL DEFAULT 'auto' CHECK (widget_mode IN ('auto', 'on', 'off'));
