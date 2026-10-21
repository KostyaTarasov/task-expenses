CREATE TABLE debts (
  id BIGSERIAL PRIMARY KEY,
  created_by BIGINT NOT NULL REFERENCES users(telegram_id),
  creditor_id BIGINT REFERENCES users(telegram_id),
  debtor_id BIGINT REFERENCES users(telegram_id),
  counterparty TEXT NOT NULL CHECK (counterparty <> ''),
  amount BIGINT NOT NULL CHECK (amount > 0),
  lent_at DATE NOT NULL,
  due_at DATE,
  comment TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (creditor_id IS DISTINCT FROM debtor_id),
  CHECK (created_by IS NOT DISTINCT FROM creditor_id OR created_by IS NOT DISTINCT FROM debtor_id)
);

CREATE INDEX debts_creditor_idx ON debts (creditor_id, lent_at);
CREATE INDEX debts_debtor_idx ON debts (debtor_id, lent_at);

CREATE TABLE debt_payments (
  id BIGSERIAL PRIMARY KEY,
  debt_id BIGINT NOT NULL REFERENCES debts(id) ON DELETE CASCADE,
  created_by BIGINT NOT NULL REFERENCES users(telegram_id),
  amount BIGINT NOT NULL CHECK (amount > 0),
  paid_at DATE NOT NULL,
  comment TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX debt_payments_debt_idx ON debt_payments (debt_id, paid_at);
