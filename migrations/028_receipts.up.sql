CREATE TABLE receipt_drafts (
 id TEXT PRIMARY KEY CHECK (id ~ '^[0-9a-f]{32}$'),
 user_id BIGINT NOT NULL REFERENCES users(telegram_id),
 input JSONB NOT NULL CHECK (octet_length(input::text) <= 65536),
 revision BIGINT NOT NULL DEFAULT 1 CHECK (revision > 0),
 status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','committed')),
 expires_at TIMESTAMPTZ NOT NULL,
 result JSONB,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK ((status='committed')=(result IS NOT NULL))
);
CREATE INDEX receipt_drafts_user_idx ON receipt_drafts(user_id,created_at DESC);
CREATE INDEX receipt_drafts_expiry_idx ON receipt_drafts(expires_at) WHERE status='draft';
