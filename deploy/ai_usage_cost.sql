WITH parameters AS (
 SELECT now() AS as_of, now() - interval '30 days' AS since_30d
), events AS (
 SELECT e.*, COALESCE(c.source, 'unknown') AS source
 FROM ai_usage_events e
 LEFT JOIN receipt_analytics_cohorts c ON c.user_id = e.user_id
 CROSS JOIN parameters p
 WHERE e.occurred_at >= p.since_30d AND e.occurred_at <= p.as_of
), by_source AS (
 SELECT COALESCE(source, 'all') AS source,
  count(DISTINCT user_id) AS active_users_30d,
  count(*) AS total_requests_30d,
  count(*) FILTER (WHERE NOT succeeded) AS failed_requests_30d,
  COALESCE(sum(failed_attempts), 0) AS failed_attempts_30d,
  count(*) FILTER (WHERE kind = 'text') AS text_requests_30d,
  count(*) FILTER (WHERE kind = 'voice') AS voice_requests_30d,
  count(*) FILTER (WHERE kind = 'photo') AS photo_requests_30d,
  count(*) FILTER (WHERE kind = 'receipt_ocr') AS receipt_ocr_requests_30d,
  COALESCE(sum(prompt_tokens), 0) AS prompt_tokens_30d,
  COALESCE(sum(cached_tokens), 0) AS cached_tokens_30d,
  COALESCE(sum(completion_tokens), 0) AS completion_tokens_30d,
  COALESCE(sum(request_bytes), 0) AS request_bytes_30d
 FROM events
 GROUP BY ROLLUP(source)
), per_user AS (
 SELECT source, user_id,
  count(*) AS user_requests,
  count(*) FILTER (WHERE kind = 'receipt_ocr') AS user_receipt_ocr,
  COALESCE(sum(prompt_tokens + completion_tokens), 0) AS user_tokens
 FROM events
 GROUP BY source, user_id
), heavy_by_source AS (
 SELECT source,
  max(user_requests) AS max_user_requests_30d,
  max(user_receipt_ocr) AS max_user_receipt_ocr_30d,
  max(user_tokens) AS max_user_tokens_30d
 FROM per_user
 GROUP BY source
 UNION ALL
 SELECT 'all' AS source,
  COALESCE(max(user_requests), 0),
  COALESCE(max(user_receipt_ocr), 0),
  COALESCE(max(user_tokens), 0)
 FROM per_user
), storage AS (
 SELECT COALESCE(c.source, 'all') AS source,
  count(*) AS stored_receipt_images,
  COALESCE(sum(octet_length(i.data)), 0) AS stored_receipt_image_bytes
 FROM receipt_images i
 JOIN receipt_drafts d ON d.id = i.receipt_id
 LEFT JOIN receipt_analytics_cohorts c ON c.user_id = d.user_id
 GROUP BY ROLLUP(c.source)
), support AS (
 SELECT COALESCE(c.source, 'all') AS source,
  count(*) AS feedback_threads_30d
 FROM feedback f
 LEFT JOIN receipt_analytics_cohorts c ON c.user_id = f.user_id
 CROSS JOIN parameters p
 WHERE f.created_at >= p.since_30d AND f.created_at <= p.as_of
 GROUP BY ROLLUP(c.source)
), sources(source) AS (
 VALUES ('all'), ('personal_invite'), ('external'), ('unknown')
)
SELECT p.as_of, s.source,
 COALESCE(b.active_users_30d, 0) AS active_users_30d,
 COALESCE(b.total_requests_30d, 0) AS total_requests_30d,
 COALESCE(b.failed_requests_30d, 0) AS failed_requests_30d,
 COALESCE(b.failed_attempts_30d, 0) AS failed_attempts_30d,
 COALESCE(b.text_requests_30d, 0) AS text_requests_30d,
 COALESCE(b.voice_requests_30d, 0) AS voice_requests_30d,
 COALESCE(b.photo_requests_30d, 0) AS photo_requests_30d,
 COALESCE(b.receipt_ocr_requests_30d, 0) AS receipt_ocr_requests_30d,
 COALESCE(b.prompt_tokens_30d, 0) AS prompt_tokens_30d,
 COALESCE(b.cached_tokens_30d, 0) AS cached_tokens_30d,
 COALESCE(b.completion_tokens_30d, 0) AS completion_tokens_30d,
 COALESCE(b.request_bytes_30d, 0) AS request_bytes_30d,
 COALESCE(h.max_user_requests_30d, 0) AS max_user_requests_30d,
 COALESCE(h.max_user_receipt_ocr_30d, 0) AS max_user_receipt_ocr_30d,
 COALESCE(h.max_user_tokens_30d, 0) AS max_user_tokens_30d,
 COALESCE(st.stored_receipt_images, 0) AS stored_receipt_images,
 COALESCE(st.stored_receipt_image_bytes, 0) AS stored_receipt_image_bytes,
 COALESCE(sp.feedback_threads_30d, 0) AS feedback_threads_30d
FROM sources s CROSS JOIN parameters p
LEFT JOIN by_source b USING (source)
LEFT JOIN heavy_by_source h USING (source)
LEFT JOIN storage st USING (source)
LEFT JOIN support sp USING (source)
ORDER BY s.source;
