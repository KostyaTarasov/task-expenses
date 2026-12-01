ALTER TABLE receipt_photo_requests
  ADD COLUMN intent text NOT NULL DEFAULT '';
ALTER TABLE receipt_photo_requests
  ADD CONSTRAINT receipt_photo_requests_intent_check CHECK (intent IN ('', 'statement'));