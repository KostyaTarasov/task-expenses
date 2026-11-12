INSERT INTO receipt_analytics_cohorts (user_id, source)
SELECT telegram_id, 'personal_invite'
FROM users
ON CONFLICT (user_id) DO NOTHING;
