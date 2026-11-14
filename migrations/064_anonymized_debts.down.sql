UPDATE debts SET status = 'personal'
WHERE status = 'confirmed' AND (creditor_id IS NULL OR debtor_id IS NULL);

ALTER TABLE debts
  DROP COLUMN anonymized_settlement,
  DROP CONSTRAINT debts_state_check,
  ADD CONSTRAINT debts_state_check CHECK (
    (status = 'confirmed') = (creditor_id IS NOT NULL AND debtor_id IS NOT NULL)
    AND (status = 'pending') = (invitee_id IS NOT NULL)
    AND invitee_id IS DISTINCT FROM created_by
    AND (invite_hash IS NULL) = (invite_expires_at IS NULL)
  );

ALTER TABLE debt_payments DROP COLUMN anonymized_settlement;
