CREATE TABLE incomes (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(telegram_id),
  amount BIGINT NOT NULL CHECK (amount > 0),
  category TEXT NOT NULL CHECK (category IN ('зарплата','фриланс','премия','инвестиции','подарок','возврат','крипта','вклады','другое')),
  received_at DATE NOT NULL,
  comment TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX incomes_user_received_idx ON incomes (user_id, received_at DESC);
CREATE INDEX incomes_received_idx ON incomes (received_at DESC);
