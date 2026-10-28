CREATE TABLE feedback (
 id BIGSERIAL PRIMARY KEY,
 user_id BIGINT NOT NULL REFERENCES users(telegram_id),
 source_message_id BIGINT,
 text TEXT NOT NULL CHECK (char_length(text) <= 4000),
 status TEXT NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'reviewed')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK (source_message_id IS NULL OR source_message_id > 0)
);
CREATE UNIQUE INDEX feedback_message_idx ON feedback(user_id,source_message_id) WHERE source_message_id IS NOT NULL;
CREATE INDEX feedback_created_idx ON feedback(created_at DESC, id DESC);
CREATE INDEX feedback_status_idx ON feedback(status, created_at DESC, id DESC);
CREATE INDEX feedback_user_created_idx ON feedback(user_id, created_at DESC);
CREATE TABLE feedback_attachments (
 id BIGSERIAL PRIMARY KEY,
 feedback_id BIGINT NOT NULL REFERENCES feedback(id) ON DELETE CASCADE,
 content_type TEXT NOT NULL CHECK (content_type IN ('image/jpeg','image/png')),
 data BYTEA NOT NULL CHECK (octet_length(data) BETWEEN 1 AND 1048576)
);
CREATE INDEX feedback_attachments_feedback_idx ON feedback_attachments(feedback_id,id);

CREATE TABLE feedback_intake (
 user_id BIGINT PRIMARY KEY REFERENCES users(telegram_id),
 active BOOLEAN NOT NULL,
 boundary_message_id BIGINT NOT NULL DEFAULT 0 CHECK (boundary_message_id >= 0),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
