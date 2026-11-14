CREATE TABLE subscription_reminders (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users (telegram_id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    name_key TEXT NOT NULL,
    due_on DATE NOT NULL,
    zone TEXT NOT NULL,
    notify_at TIMESTAMPTZ NOT NULL,
    notify_until TIMESTAMPTZ NOT NULL,
    version BIGINT NOT NULL DEFAULT 1,
    last_attempt_on DATE,
    UNIQUE (user_id, name_key)
);

CREATE INDEX subscription_reminders_pending_idx
    ON subscription_reminders (notify_until) WHERE last_attempt_on IS DISTINCT FROM due_on;
