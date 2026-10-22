CREATE TABLE debt_settlement_requests (
  id BIGSERIAL PRIMARY KEY,
  creator_id BIGINT NOT NULL REFERENCES users(telegram_id),
  counterparty_id BIGINT NOT NULL REFERENCES users(telegram_id),
  creator_name TEXT NOT NULL,
  counterparty_name TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT 'net' CHECK (kind IN ('net','increase','balance')),
  net_rub BIGINT NOT NULL,
  additional_amount BIGINT NOT NULL DEFAULT 0 CHECK (additional_amount >= 0),
  additional_direction TEXT NOT NULL DEFAULT '',
  currency TEXT NOT NULL DEFAULT '',
  residual_amount BIGINT NOT NULL DEFAULT 0 CHECK (residual_amount >= 0),
  residual_currency TEXT NOT NULL DEFAULT '',
  residual_direction TEXT NOT NULL DEFAULT '',
  target_debt_id BIGINT REFERENCES debts(id),
  debt_amount_snapshot BIGINT NOT NULL DEFAULT 0 CHECK (debt_amount_snapshot >= 0),
  rate_date DATE NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','accepted','rejected','stale')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (creator_id <> counterparty_id),
  CHECK (
    (kind = 'net' AND target_debt_id IS NULL AND additional_amount = 0)
    OR (kind = 'increase' AND target_debt_id IS NOT NULL AND additional_amount > 0 AND currency <> '')
    OR (kind = 'balance' AND target_debt_id IS NULL AND additional_amount > 0 AND currency <> ''
      AND additional_direction IN ('owed_to_me','i_owe')
      AND residual_currency <> '' AND residual_direction IN ('owed_to_me','i_owe'))
  )
);

CREATE UNIQUE INDEX debt_settlement_pending_pair_idx
  ON debt_settlement_requests (LEAST(creator_id, counterparty_id), GREATEST(creator_id, counterparty_id))
  WHERE status = 'pending';

CREATE INDEX debt_settlement_parties_idx
  ON debt_settlement_requests (creator_id, counterparty_id, created_at DESC);

CREATE TABLE debt_settlement_items (
  settlement_id BIGINT NOT NULL REFERENCES debt_settlement_requests(id) ON DELETE CASCADE,
  debt_id BIGINT NOT NULL REFERENCES debts(id) ON DELETE CASCADE,
  remaining_snapshot BIGINT NOT NULL CHECK (remaining_snapshot > 0),
  offset_amount BIGINT NOT NULL CHECK (offset_amount = remaining_snapshot),
  PRIMARY KEY (settlement_id, debt_id)
);

ALTER TABLE debt_payments ADD COLUMN settlement_id BIGINT REFERENCES debt_settlement_requests(id);
ALTER TABLE debts ADD COLUMN settlement_id BIGINT REFERENCES debt_settlement_requests(id);
CREATE UNIQUE INDEX debt_payment_settlement_debt_idx ON debt_payments (settlement_id, debt_id) WHERE settlement_id IS NOT NULL;
