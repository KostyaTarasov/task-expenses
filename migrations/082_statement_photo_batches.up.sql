CREATE TABLE statement_photo_batches (
 id text PRIMARY KEY CHECK (id ~ '^[0-9a-f]{32}$'),
 user_id bigint NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
 photo_count smallint NOT NULL CHECK (photo_count BETWEEN 1 AND 10),
 uploaded_at timestamptz NOT NULL,
 claimed_at timestamptz,
 expires_at timestamptz NOT NULL,
 outcome text NOT NULL DEFAULT '' CHECK (outcome IN ('', 'ready', 'partial', 'failed'))
);
CREATE TABLE statement_photo_batch_images (
 batch_id text NOT NULL REFERENCES statement_photo_batches(id) ON DELETE CASCADE,
 position smallint NOT NULL CHECK (position BETWEEN 1 AND 10),
 mime text NOT NULL CHECK (mime IN ('image/jpeg', 'image/png')),
 image bytea NOT NULL,
 PRIMARY KEY (batch_id, position)
);
CREATE INDEX statement_photo_batches_queue_idx ON statement_photo_batches (uploaded_at) WHERE outcome = '';
