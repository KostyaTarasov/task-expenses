ALTER TABLE statement_photo_batches
  DROP COLUMN edit_token,
  DROP COLUMN result,
  DROP COLUMN account_id;

ALTER TABLE receipt_photo_requests
  DROP COLUMN edit_token,
  DROP COLUMN result,
  DROP COLUMN account_id;
