CREATE TABLE receipt_photo_requests (
 id text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{32}$'),
 user_id bigint NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
 file_id text NOT NULL,
 mime text NOT NULL,
 expires_at timestamptz NOT NULL,
 requested_at timestamptz,
 claimed_at timestamptz,
 outcome text NOT NULL DEFAULT '' CHECK (outcome IN ('', 'ready', 'manual', 'failed'))
);
