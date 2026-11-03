DELETE FROM debt_invite_events WHERE event = 'reminded';
DROP INDEX debt_invite_events_debt_idx;
ALTER TABLE debt_invite_events DROP CONSTRAINT debt_invite_events_event_check;
ALTER TABLE debt_invite_events ADD CONSTRAINT debt_invite_events_event_check CHECK (event IN ('sent','rejected'));
ALTER TABLE debt_invite_events DROP COLUMN debt_id;
