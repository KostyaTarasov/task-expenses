ALTER TABLE receipt_drafts ADD COLUMN collaboration JSONB CHECK (collaboration IS NULL OR octet_length(collaboration::text) <= 32768);
CREATE UNIQUE INDEX receipt_contact_request_idx ON receipt_drafts(user_id, (collaboration->>'request_id')) WHERE collaboration IS NOT NULL;
CREATE INDEX receipt_active_members_idx ON receipt_drafts USING GIN (collaboration jsonb_path_ops) WHERE collaboration IS NOT NULL AND status='draft';
