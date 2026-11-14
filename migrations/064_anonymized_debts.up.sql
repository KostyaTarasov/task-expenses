ALTER TABLE debts
  ADD COLUMN anonymized_settlement BOOLEAN NOT NULL DEFAULT false,
  DROP CONSTRAINT debts_state_check,
  ADD CONSTRAINT debts_state_check CHECK (
    (status = 'confirmed' AND (creditor_id IS NOT NULL AND debtor_id IS NOT NULL
      OR (creditor_id IS NULL) <> (debtor_id IS NULL) AND COALESCE(creditor_id, debtor_id) = created_by)
     OR status <> 'confirmed' AND (creditor_id IS NULL OR debtor_id IS NULL))
    AND (status = 'pending') = (invitee_id IS NOT NULL)
    AND invitee_id IS DISTINCT FROM created_by
    AND (invite_hash IS NULL) = (invite_expires_at IS NULL)
    AND (status <> 'confirmed' OR (invite_hash IS NULL AND invitee_id IS NULL))
  );

ALTER TABLE debt_payments ADD COLUMN anonymized_settlement BOOLEAN NOT NULL DEFAULT false;
