DELETE FROM deposit_events WHERE kind IN ('capitalize','pay_out');
ALTER TABLE deposit_events DROP CONSTRAINT deposit_events_kind_check;
ALTER TABLE deposit_events ADD CONSTRAINT deposit_events_kind_check CHECK (kind IN ('topup','withdrawal','rate','correction'));
