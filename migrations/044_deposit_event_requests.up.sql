ALTER TABLE deposit_events ADD COLUMN request_key text CHECK (request_key IS NULL OR length(request_key) BETWEEN 1 AND 80);
CREATE UNIQUE INDEX deposit_events_request_key_idx ON deposit_events (deposit_id, request_key) WHERE request_key IS NOT NULL;
