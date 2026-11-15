DELETE FROM gift_contributions WHERE participant_id IS NULL;
ALTER TABLE gift_contributions ALTER COLUMN participant_id SET NOT NULL;
