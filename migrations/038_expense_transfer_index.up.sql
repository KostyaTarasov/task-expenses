CREATE INDEX expenses_transfer_idx ON expenses (transfer_id) WHERE transfer_id IS NOT NULL;
