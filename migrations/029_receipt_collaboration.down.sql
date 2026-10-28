DROP INDEX receipt_active_members_idx;
DROP INDEX receipt_contact_request_idx;
ALTER TABLE receipt_drafts DROP COLUMN collaboration;
