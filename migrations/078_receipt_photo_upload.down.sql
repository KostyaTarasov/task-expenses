DELETE FROM receipt_photo_requests WHERE uploaded_at IS NOT NULL;
DROP INDEX receipt_photo_requests_uploaded_user_idx;
ALTER TABLE receipt_photo_requests DROP COLUMN image, DROP COLUMN uploaded_at;
