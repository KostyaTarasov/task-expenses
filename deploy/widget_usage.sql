WITH totals AS (
  SELECT kind, sum(count)::bigint AS count
  FROM widget_daily_counts
  WHERE day >= (CURRENT_TIMESTAMP AT TIME ZONE 'UTC')::date - 29
  GROUP BY kind
)
SELECT
  coalesce(max(count) FILTER (WHERE kind = 'dashboard_sent'), 0) AS dashboard_sent,
  coalesce(max(count) FILTER (WHERE kind = 'dashboard_seen'), 0) AS dashboard_seen_signals,
  coalesce(max(count) FILTER (WHERE kind = 'expense_sent'), 0) AS expense_sent,
  coalesce(max(count) FILTER (WHERE kind = 'expense_seen'), 0) AS expense_seen_signals,
  coalesce(max(count) FILTER (WHERE kind = 'category_changed'), 0) AS widget_category_changes,
  coalesce(max(count) FILTER (WHERE kind = 'widget_undo'), 0) AS widget_undo,
  coalesce(max(count) FILTER (WHERE kind = 'button_undo'), 0) AS button_undo,
  coalesce(max(count) FILTER (WHERE kind = 'widget_quick'), 0) AS widget_quick_expenses,
  coalesce(max(count) FILTER (WHERE kind = 'button_quick'), 0) AS button_quick_expenses,
  coalesce(max(count) FILTER (WHERE kind = 'auto_fallback'), 0) AS auto_fallback,
  coalesce(max(count) FILTER (WHERE kind = 'text_fallback'), 0) AS dashboard_text_fallback_sent
FROM totals;
