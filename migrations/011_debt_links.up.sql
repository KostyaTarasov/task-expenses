ALTER TABLE debts
  ADD COLUMN currency TEXT NOT NULL DEFAULT 'RUB' CHECK (currency ~ '^[A-Z]{3}$'),
  ADD COLUMN status TEXT NOT NULL DEFAULT 'personal' CHECK (status IN ('personal','pending','confirmed')),
  ADD COLUMN invitee_id BIGINT,
  ADD COLUMN invite_hash TEXT UNIQUE,
  ADD COLUMN invite_expires_at TIMESTAMPTZ,
  ADD CONSTRAINT debts_state_check CHECK (
    (status = 'confirmed') = (creditor_id IS NOT NULL AND debtor_id IS NOT NULL)
    AND (status = 'pending') = (invitee_id IS NOT NULL)
    AND invitee_id IS DISTINCT FROM created_by
    AND (invite_hash IS NULL) = (invite_expires_at IS NULL)
  );

CREATE INDEX debts_invitee_idx ON debts (invitee_id) WHERE invitee_id IS NOT NULL;

ALTER TABLE debt_payments ADD COLUMN confirmed BOOLEAN NOT NULL DEFAULT true;
