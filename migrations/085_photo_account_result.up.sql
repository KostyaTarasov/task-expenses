ALTER TABLE receipt_photo_requests
  ADD COLUMN account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
  ADD COLUMN result text NOT NULL DEFAULT '',
  ADD COLUMN edit_token text NOT NULL DEFAULT '';

ALTER TABLE statement_photo_batches
  ADD COLUMN account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
  ADD COLUMN result text NOT NULL DEFAULT '',
  ADD COLUMN edit_token text NOT NULL DEFAULT '';
