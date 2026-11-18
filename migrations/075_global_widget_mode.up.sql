CREATE TABLE IF NOT EXISTS bot_widget_settings (
  id BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (id),
  global_mode TEXT NOT NULL DEFAULT 'off' CHECK (global_mode IN ('auto', 'on', 'off'))
);

INSERT INTO bot_widget_settings (id, global_mode)
VALUES (TRUE, 'off')
ON CONFLICT DO NOTHING;
