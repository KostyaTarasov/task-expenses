CREATE TABLE ai_usage_events (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('text', 'voice', 'photo', 'receipt_ocr')),
  calls INT NOT NULL DEFAULT 0 CHECK (calls >= 0),
  attempts INT NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  failed_attempts INT NOT NULL DEFAULT 0 CHECK (failed_attempts >= 0),
  prompt_tokens INT NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
  cached_tokens INT NOT NULL DEFAULT 0 CHECK (cached_tokens >= 0),
  completion_tokens INT NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
  request_bytes BIGINT NOT NULL DEFAULT 0 CHECK (request_bytes >= 0),
  succeeded BOOLEAN NOT NULL DEFAULT TRUE,
  occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX ai_usage_events_occurred_idx ON ai_usage_events(occurred_at);
CREATE INDEX ai_usage_events_user_kind_idx ON ai_usage_events(user_id, kind, occurred_at);
