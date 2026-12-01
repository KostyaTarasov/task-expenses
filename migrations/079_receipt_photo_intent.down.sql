ALTER TABLE receipt_photo_requests DROP CONSTRAINT IF EXISTS receipt_photo_requests_intent_check;
ALTER TABLE receipt_photo_requests DROP COLUMN IF EXISTS intent;