-- Операции по вкладу: пополнение и снятие (amount > 0), смена ставки с даты (rate_bp) и корректировка
-- остатка под банк (amount со знаком). Проценты считаются с их учётом и не пересчитываются задним числом.
CREATE TABLE deposit_events (
  id BIGSERIAL PRIMARY KEY,
  deposit_id BIGINT NOT NULL REFERENCES deposits(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('topup','withdrawal','rate','correction')),
  amount BIGINT NOT NULL DEFAULT 0,
  rate_bp INT NOT NULL DEFAULT 0,
  happened_at DATE NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (kind <> 'rate' OR rate_bp > 0 AND rate_bp <= 100000),
  CHECK (kind NOT IN ('topup','withdrawal') OR amount > 0),
  CHECK (kind <> 'correction' OR amount <> 0)
);

CREATE INDEX deposit_events_deposit_idx ON deposit_events (deposit_id, happened_at);
