ALTER TABLE debt_invite_events ADD COLUMN debt_id BIGINT;
ALTER TABLE debt_invite_events DROP CONSTRAINT debt_invite_events_event_check;
ALTER TABLE debt_invite_events ADD CONSTRAINT debt_invite_events_event_check CHECK (event IN ('sent','rejected','reminded'));
CREATE INDEX debt_invite_events_debt_idx ON debt_invite_events (debt_id, created_at) WHERE debt_id IS NOT NULL;
