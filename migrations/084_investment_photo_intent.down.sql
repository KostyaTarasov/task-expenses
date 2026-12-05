DELETE FROM receipt_photo_requests WHERE intent = 'investments';
ALTER TABLE receipt_photo_requests DROP CONSTRAINT receipt_photo_requests_intent_check;
ALTER TABLE receipt_photo_requests
  ADD CONSTRAINT receipt_photo_requests_intent_check CHECK (intent IN ('', 'statement'));
