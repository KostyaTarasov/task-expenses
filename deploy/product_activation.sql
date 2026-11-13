WITH parameters AS (
    SELECT statement_timestamp() AS as_of, 'Europe/Moscow'::text AS zone
), cohorts AS (
    SELECT s.user_id, s.occurred_at AS started_at,
        (s.occurred_at AT TIME ZONE p.zone)::date AS start_day,
        COALESCE(c.source, 'unknown') AS source,
        s.source_tag,
        CASE WHEN f.occurred_at >= s.occurred_at THEN f.occurred_at END AS first_expense_at
    FROM product_events s
    CROSS JOIN parameters p
    LEFT JOIN product_events f ON f.user_id = s.user_id AND f.kind = 'first_expense'
    LEFT JOIN receipt_analytics_cohorts c ON c.user_id = s.user_id
    WHERE s.kind = 'start' AND s.occurred_at <= p.as_of
        AND (f.occurred_at IS NULL OR f.occurred_at >= s.occurred_at)
), observation AS (
    SELECT c.*,
        (p.as_of AT TIME ZONE p.zone)::date > c.start_day + 7 AS d7_mature,
        (p.as_of AT TIME ZONE p.zone)::date > c.start_day + 30 AS d30_mature,
        (p.as_of AT TIME ZONE p.zone)::date > c.start_day AS activation_mature,
        activity.d7, activity.d30
    FROM cohorts c
    CROSS JOIN parameters p
    CROSS JOIN LATERAL (
        SELECT
            COALESCE(bool_or((e.created_at AT TIME ZONE p.zone)::date = c.start_day + 7), false) AS d7,
            COALESCE(bool_or((e.created_at AT TIME ZONE p.zone)::date = c.start_day + 30), false) AS d30
        FROM expenses e
        WHERE e.user_id = c.user_id
            AND e.transfer_id IS NULL
            AND e.category NOT IN ('комиссии переводов','корректировка остатка')
            AND e.created_at >= ((c.start_day + 7)::timestamp AT TIME ZONE p.zone)
            AND e.created_at < ((c.start_day + 31)::timestamp AT TIME ZONE p.zone)
            AND e.created_at <= p.as_of
    ) activity
)
SELECT
    CASE WHEN GROUPING(source) = 1 THEN 'all' ELSE source END AS source,
    source_tag,
    count(*) AS starts,
    count(*) FILTER (WHERE first_expense_at IS NOT NULL) AS first_expenses_observed,
    count(*) FILTER (WHERE activation_mature) AS starts_with_full_d0,
    count(*) FILTER (WHERE activation_mature AND first_expense_at < ((start_day + 1)::timestamp AT TIME ZONE p.zone)) AS first_expenses_d0,
    count(*) FILTER (WHERE d7_mature) AS starts_with_full_d7,
    count(*) FILTER (WHERE d7_mature AND d7) AS returned_d7,
    count(*) FILTER (WHERE d30_mature) AS starts_with_full_d30,
    count(*) FILTER (WHERE d30_mature AND d30) AS returned_d30
FROM observation
CROSS JOIN parameters p
GROUP BY GROUPING SETS ((), (source), (source, source_tag))
HAVING GROUPING(source_tag) = 1 OR source_tag IS NOT NULL
ORDER BY source, source_tag NULLS FIRST;
