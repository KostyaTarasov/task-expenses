WITH parameters AS (
 SELECT now() AS as_of
), tracked AS (
 SELECT receipt_id,owner_id
 FROM receipt_analytics_events,parameters
 WHERE kind='created' AND occurred_at<=as_of
), events AS (
 SELECT e.*,COALESCE(c.source,'unknown') AS source
 FROM receipt_analytics_events e
 JOIN tracked t USING (receipt_id,owner_id)
 LEFT JOIN receipt_analytics_cohorts c ON c.user_id=e.owner_id
 CROSS JOIN parameters p
 WHERE e.occurred_at<=p.as_of
), stages AS (
 SELECT COALESCE(source,'all') AS source,
  count(DISTINCT receipt_id) FILTER (WHERE kind='created') AS drafts_created,
  count(DISTINCT receipt_id) FILTER (WHERE kind='reviewed') AS receipts_reviewed,
  count(DISTINCT receipt_id) FILTER (WHERE kind='published') AS shared_receipts_published,
  count(*) FILTER (WHERE kind='invite_sent') AS invitations_sent,
  count(*) FILTER (WHERE kind='participant_opened') AS participant_opens,
  count(DISTINCT user_id) FILTER (WHERE kind='participant_opened') AS participants_opened,
  count(*) FILTER (WHERE kind='share_saved') AS saved_shares,
  count(DISTINCT receipt_id) FILTER (WHERE kind='completed') AS receipts_completed
 FROM events
 GROUP BY ROLLUP(source)
), first_receipt AS (
 SELECT DISTINCT ON (owner_id) owner_id,receipt_id,occurred_at,source
 FROM events
 WHERE kind='published'
 ORDER BY owner_id,occurred_at,receipt_id
), observations AS (
 SELECT f.*,
  f.occurred_at+interval '30 days'<=p.as_of AS mature,
  EXISTS (SELECT FROM events e WHERE e.user_id=f.owner_id AND e.kind='published'
   AND e.receipt_id<>f.receipt_id AND e.occurred_at>=f.occurred_at
   AND e.occurred_at<f.occurred_at+interval '30 days') AS returned,
  EXISTS (SELECT FROM receipt_analytics_events e WHERE e.user_id=f.owner_id
   AND e.kind='participant_opened' AND e.occurred_at<=f.occurred_at) AS was_participant
 FROM first_receipt f CROSS JOIN parameters p
), retention AS (
 SELECT COALESCE(source,'all') AS source,
  count(*) AS organizers,
  count(*) FILTER (WHERE mature) AS organizers_with_full_30d_window,
  count(*) FILTER (WHERE mature AND returned) AS returned_organizers_30d,
  count(*) FILTER (WHERE NOT mature) AS organizers_still_in_30d_window,
  count(*) FILTER (WHERE returned) AS observed_second_receipt_30d,
  count(*) FILTER (WHERE was_participant) AS participants_who_organized
 FROM observations
 GROUP BY ROLLUP(source)
), sources(source) AS (
 VALUES ('all'),('personal_invite'),('external'),('unknown')
)
SELECT p.as_of,s.source,
 COALESCE(a.drafts_created,0) AS drafts_created,
 COALESCE(a.receipts_reviewed,0) AS receipts_reviewed,
 COALESCE(a.shared_receipts_published,0) AS shared_receipts_published,
 COALESCE(a.invitations_sent,0) AS invitations_sent,
 COALESCE(a.participant_opens,0) AS participant_opens,
 COALESCE(a.participants_opened,0) AS participants_opened,
 COALESCE(a.saved_shares,0) AS saved_shares,
 COALESCE(a.receipts_completed,0) AS receipts_completed,
 COALESCE(r.organizers,0) AS organizers,
 COALESCE(r.organizers_with_full_30d_window,0) AS organizers_with_full_30d_window,
 COALESCE(r.returned_organizers_30d,0) AS returned_organizers_30d,
 COALESCE(r.organizers_still_in_30d_window,0) AS organizers_still_in_30d_window,
 COALESCE(r.observed_second_receipt_30d,0) AS observed_second_receipt_30d,
 COALESCE(r.participants_who_organized,0) AS participants_who_organized
FROM sources s CROSS JOIN parameters p
LEFT JOIN stages a USING (source)
LEFT JOIN retention r USING (source)
ORDER BY s.source;
