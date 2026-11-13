CREATE TABLE widget_daily_counts (
  day DATE NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN (
    'dashboard_sent', 'dashboard_seen', 'expense_sent', 'expense_seen',
    'category_changed', 'widget_undo', 'button_undo', 'widget_quick',
    'button_quick', 'auto_fallback', 'text_fallback'
  )),
  count BIGINT NOT NULL CHECK (count > 0),
  PRIMARY KEY (day, kind)
);
