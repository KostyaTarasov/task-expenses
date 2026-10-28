CREATE TABLE telegram_inbox (
    bot_id bigint NOT NULL,
    update_id bigint NOT NULL,
    user_id bigint NOT NULL,
    priority smallint NOT NULL CHECK (priority BETWEEN 0 AND 2),
    payload jsonb NOT NULL,
    rejected boolean NOT NULL DEFAULT false,
    state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','running','done')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (bot_id, update_id)
);
CREATE INDEX telegram_inbox_pending ON telegram_inbox(bot_id,priority,update_id) WHERE state <> 'done';
CREATE INDEX telegram_inbox_user_pending ON telegram_inbox(bot_id,user_id,priority,update_id) WHERE state <> 'done';
CREATE INDEX telegram_inbox_rejections ON telegram_inbox(bot_id,user_id,created_at) WHERE rejected;
CREATE TABLE telegram_poll_state (
    bot_id bigint PRIMARY KEY,
    next_offset bigint NOT NULL,
    touched_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE assistant_effects (
    user_id bigint NOT NULL REFERENCES users(telegram_id) ON DELETE CASCADE,
    update_key text NOT NULL,
    slot integer NOT NULL CHECK (slot BETWEEN 0 AND 64),
    fingerprint text NOT NULL,
    result text,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, update_key, slot)
);

DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname='agent_rw') THEN
        REVOKE ALL ON telegram_inbox,telegram_poll_state,assistant_effects,transfer_requests FROM agent_rw;
    END IF;
END
$$;
