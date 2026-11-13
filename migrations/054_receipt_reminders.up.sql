CREATE TABLE receipt_reminder_claims (
    receipt_id TEXT NOT NULL REFERENCES receipt_drafts(id) ON DELETE CASCADE,
    generation BIGINT NOT NULL,
    user_id BIGINT NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
    invited_at TIMESTAMPTZ,
    attempted BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (receipt_id, generation, user_id)
);
