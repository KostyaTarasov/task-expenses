ALTER TABLE users
  DROP COLUMN IF EXISTS dashboard_is_widget,
  DROP COLUMN IF EXISTS dashboard_message_id,
  DROP COLUMN IF EXISTS widget_unseen,
  DROP COLUMN IF EXISTS widget_awaiting_seen;
