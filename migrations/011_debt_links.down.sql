ALTER TABLE debt_payments DROP COLUMN confirmed;

ALTER TABLE debts
  DROP CONSTRAINT debts_state_check,
  DROP COLUMN invite_expires_at,
  DROP COLUMN invite_hash,
  DROP COLUMN invitee_id,
  DROP COLUMN status,
  DROP COLUMN currency;
