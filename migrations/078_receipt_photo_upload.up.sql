ALTER TABLE receipt_photo_requests ADD COLUMN image bytea, ADD COLUMN uploaded_at timestamptz;
CREATE INDEX receipt_photo_requests_uploaded_user_idx ON receipt_photo_requests (user_id) WHERE uploaded_at IS NOT NULL;
