CREATE TABLE debt_invite_events (
  id BIGSERIAL PRIMARY KEY,
  creator_id BIGINT NOT NULL REFERENCES users(telegram_id),
  invitee_id BIGINT NOT NULL,
  event TEXT NOT NULL CHECK (event IN ('sent','rejected')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX debt_invite_events_creator_idx ON debt_invite_events (creator_id, event, created_at);
