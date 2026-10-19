-- Покупки крипты и акций (лоты). Количество и цены — целые числа с масштабом 1e-8, без float.
CREATE TABLE holdings (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(telegram_id),
  asset_type TEXT NOT NULL CHECK (asset_type IN ('crypto','stock')),
  ticker TEXT NOT NULL CHECK (ticker ~ '^[A-Z0-9]{1,15}$'),
  quantity BIGINT NOT NULL CHECK (quantity > 0),
  cost BIGINT NOT NULL CHECK (cost > 0),
  cost_currency TEXT NOT NULL CHECK (cost_currency IN ('RUB','USD')),
  bought_at DATE NOT NULL,
  comment TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX holdings_user_idx ON holdings (user_id, asset_type, ticker);
CREATE INDEX holdings_asset_idx ON holdings (asset_type, ticker);

-- Общий кэш котировок: одна строка на актив и валюту для всех пользователей.
CREATE TABLE asset_prices (
  asset_type TEXT NOT NULL,
  ticker TEXT NOT NULL,
  currency TEXT NOT NULL CHECK (currency IN ('RUB','USD')),
  price BIGINT NOT NULL CHECK (price >= 0),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (asset_type, ticker, currency)
);

-- Вклады. Доходность не хранится, а считается на лету из ставки и периода выплат.
CREATE TABLE deposits (
  id BIGSERIAL PRIMARY KEY,
  user_id BIGINT NOT NULL REFERENCES users(telegram_id),
  bank TEXT NOT NULL DEFAULT '',
  principal BIGINT NOT NULL CHECK (principal > 0),
  rate_bp INT NOT NULL CHECK (rate_bp > 0 AND rate_bp <= 100000),
  opened_at DATE NOT NULL,
  term_months INT CHECK (term_months IS NULL OR term_months BETWEEN 1 AND 120),
  payout TEXT NOT NULL CHECK (payout IN ('monthly','quarterly','yearly','end')),
  capitalization BOOLEAN NOT NULL DEFAULT false,
  comment TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (payout <> 'end' OR term_months IS NOT NULL)
);

CREATE INDEX deposits_user_idx ON deposits (user_id);
